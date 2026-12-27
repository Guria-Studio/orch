# `orch mcp` — the MCP server

`orch mcp` serves orch's state to an MCP-capable agent over stdio. It is what
lets a dispatched agent ask questions instead of only reporting answers.

New in the Go port. The Python `orch` has no MCP server.

---

## Why

Until now the only channel from an agent back to orch was a shell-out:

```bash
scripts/task-finish.sh F1.T3 "added the health endpoint" "claude/sonnet"
```

which runs `orch task-status F1.T3 done --author … --note …`. That works, and
it still works — but it is one-way. An agent can write a status and nothing
else. It cannot ask what its dependencies concluded, where its spec ref
actually lives, how much budget is left, or what the run has been doing. Every
one of those answers is already in `orch.db`; the scripts just have no way to
ask for it.

The tools below are that surface. The two that write keep the shape the
scripts already have, so a project can use either:

| script | tool |
|---|---|
| `scripts/task-start.sh ID` | `orch_set_status{task_id, status: "in-progress"}` |
| `scripts/task-finish.sh ID "summary" "author"` | `orch_set_status{task_id, status: "done", note, author}` |
| `scripts/task-block.sh ID "reason" "author"` | `orch_block{task_id, reason, author}` |

Since G6.6 the dispatch prompt names both, MCP first:

```
3. Report back once, through ONE of these two channels.
   If you have orch's MCP tools, use them:
     done:    orch_set_status  task_id "F1.T3", status "done", note "<what you did>", author "claude/sonnet"
     blocked: orch_block       task_id "F1.T3", reason "<why>", author "claude/sonnet"  — then STOP.
     a decision only the operator can make (a product choice, specs that
     disagree), instead of guessing — never a secret: the answer is kept in
     the task's notes; for one, orch_block naming what to set:
              orch_ask         task_id "F1.T3", question "<it>", options ["<a>", "<b>"],
                               author "claude/sonnet"  — commit what you have, then STOP;
                               the answer reaches your next attempt.
   If you do not have those tools, run the project's scripts instead:
     done:    scripts/task-finish.sh F1.T3 "<what you did>" "claude/sonnet"
     blocked: scripts/task-block.sh F1.T3 "<why>" "claude/sonnet"  — then STOP.
```

Both, rather than one chosen from config, because orch cannot know which the
agent got: `.mcp.json` on disk does not mean the agent CLI loaded it, and a
project scaffolded before G6.4 has none. Being wrong costs one tool-not-found
error the agent recovers from by reading the next line; guessing wrong costs a
task that cannot report at all.

---

## Setup

`orch init` writes `.mcp.json` at the project root:

```json
{
  "mcpServers": {
    "orch": {
      "command": "orch",
      "args": ["mcp"]
    }
  }
}
```

A project scaffolded before this existed can paste that block in — `orch
doctor`'s `mcp.config` check is what tells you it is missing. The file is
never overwritten by a later `orch init`, `--force` included: it is shared
with every other MCP server the project uses.

The server resolves the project from its working directory, which is the
directory holding `.mcp.json` for every client that launches a stdio server.
A client that does otherwise should pass the project explicitly:

```json
"args": ["mcp", "--project-root", "/path/to/project"]
```

### Letting claude's agents call them

Claude refuses an agent a tool its settings do not allow, and hides a refused
MCP tool rather than saying so. `orch claude-permissions` adds `mcp__orch` —
and the two task scripts the dispatch prompt names as the other way to report
— to `permissions.allow` in `.claude/settings.json`, after showing them and
asking; `orch init`'s wizard asks the same question.

Claude ignores a project file's allow rules in a directory nobody accepted its
trust dialog in, and orch's worktrees are new directories beside the project.
So for every claude dispatch the engine also passes the project's
`permissions` through `--settings`, which claude honours either way (#361).

### Codex's agents

Codex reads MCP servers from its own `config.toml`, never from `.mcp.json`, so
every codex dispatch passes orch's server on the command line: `-c
mcp_servers.orch.command="orch"`, `-c mcp_servers.orch.args=["mcp"]` and `-c
mcp_servers.orch.env_vars=["ORCH_PROJECT_ROOT","ORCH_PROJECT_ID"]`. The last
one matters in worktree mode: the worktree sits outside the project, and codex
starts an MCP server with only the variables it is told to pass on. Nothing is
written to the user's `~/.codex/config.toml`; a server named `orch` there is
overridden for orch's dispatches only.

### OpenCode's agents

OpenCode also reads MCP servers from its own config, not `.mcp.json`. Every
opencode dispatch sets `OPENCODE_CONFIG_CONTENT` to
`{"mcp":{"orch":{"type":"local","command":["orch","mcp"],"enabled":true}}}` and
runs `opencode run --standalone`: opencode 2.x's background service would not
read a variable set for one run, a private server does. The server inherits
the agent's environment, `ORCH_PROJECT_ROOT` included. `orch ci review`'s
read-only opencode gets the same server with `"enabled":false`, which also
turns off an `orch` server in the user's `opencode.json`. An
`OPENCODE_CONFIG_CONTENT` already in the operator's environment is kept —
permissions, other MCP servers — and only `mcp.orch` is set; one orch cannot
read as a JSON object fails the dispatch with a message saying so. On a route
with `task_size: small` orch also adds a last rule to its `permissions`, which
turns skills off, and there a `permissions` that is not a list fails too: see
`task_size` in [`CONFIG.md`](CONFIG.md#model_routeryaml--the-routes).

`orch mcp` speaks JSON-RPC on stdin and stdout and writes nothing else to
stdout — anything it printed there would be framed as a protocol message.
Run it from a client, not from a terminal.

---

## The tools

### `orch_list_tasks`

Every task with its live status. Filters: `status` (a list), `ids` (a list),
`milestone` (a phase: `2`, `F2` or `Phase 2` — orch's milestones are its
phases; anything else is an error rather than an empty list), `limit`, and
`ready` — the tasks that could be dispatched right
now, which is `todo` with every dependency `done`, the same question the
dispatch loop asks. A `backlog` task is not ready until it is promoted.

Returns `tasks[]` plus `count` (rows returned) and `total` (rows matched), so
a truncated page is distinguishable from a complete one.

### `orch_get_task`

One task in full: description, `files[]`, `spec_ref`, `estimate_hours`,
dependencies, attempts, PR URL and CI status, the comment trail, and
`legal_transitions` — every status it may move to next.

### `orch_set_status`

`{task_id, status, note?, author?}`. An agent passes its model name, exactly as
the scripts do.

**`author` matters more than it looks.** It defaults to `agent`, deliberately
*not* to `orch` the way `orch task-status --author` does. `orch` is the author
on every note the engine writes — the dispatch marker, the reaper's `dispatch
succeeded`, the poller's `CI passed` — and that field is how orch tells a
report from its own bookkeeping when it renders a downstream task's
`Completed dependencies (context):` block. A note attributed to `orch` is read
as bookkeeping and never shown to the next agent.

**`note` is the next task's context**, not a log line: it is what every task
depending on this one gets rendered in its own prompt. "done" tells the next
agent nothing.

A move the transition table forbids is **not** a protocol error. It comes back
as a tool error whose structured payload names where the task is and where it
may go:

```json
{
  "ok": false,
  "task_id": "F0.T1",
  "from": "done",
  "to": "in-progress",
  "error": {
    "code": "illegal_transition",
    "message": "F0.T1 cannot move from done to in-progress",
    "from": "done",
    "valid_transitions": ["todo", "done"]
  }
}
```

Codes: `illegal_transition`, `unknown_task`, `invalid_status`,
`missing_required_argument`. The list is there because the caller is a model
that can retry, and a refusal without it is a dead end.

### `orch_block`

`{task_id, reason, author?}` — `orch_set_status` with the status fixed to
`blocked`. `reason` is required: a block nobody explained is a task nobody can
pick up.

### `orch_ask`

`{task_id, question, options?, author?}` — asks the operator a decision only
they can make (a product choice, which of two specs wins), instead of guessing
or blocking with no way back. In one write the task moves to `blocked` with a
generic reason (`waiting for the operator's answer to its agent's question
(orch task answer --id ID shows it)`) — that is what the block notifications
carry — and the question becomes the task's last comment, `kind`
`agent_question`, with `options` as a JSON list. The operator answers with
`orch task answer` or the task page's Steer box (an option, or their own
words); in one write, only while the question is still open, the task goes back
to `todo` and its next attempt's prompt carries `You asked: … — the operator
answered: …` under **Operator notes**. The agent should commit what it has and
stop. Returns `{ok, task_id, message}`; an empty question, an unknown task, a
status that cannot block, or a question holding a known secret format is
refused with `isError`.

**Never a secret.** The question and the answer are kept in the task's notes
and sent to the models of the task's next attempts. A question or an answer
holding a known token format (the pre-PR guard's list) is refused; for a
secret, the agent uses `orch_block` naming the variable or file to set. The
question stays in the operator's views: a client session (stakeholder profile,
`both` under `/stakeholder/`, the portal) gets neither the `question` field nor
its comment, nor — once answered — the answer, an operator note of `kind`
`operator_answer` that quotes it (the next attempt's prompt renders it under
**Operator notes**); the client page shows its generic blocked sentence, and a
run's summary names `orch task answer` without the question's text.

### `orch_budget`

The rolling-window guardrail per provider: `tokens_used`, `token_budget`,
`usage_pct`, `threshold_pct`, `window_hours`, `capped`, `reset_at`. Same shape
the dashboard renders. `enabled: false` with an empty `providers` object when
the project has no `budgets.yaml` — see [`CONFIG.md`](CONFIG.md).

### `orch_run_status`

`{}` — the latest run: `run_id`, `status`, `mode`, `started_at`, `updated_at`,
and `working`, the dispatches of that run still being worked on: `task_id`,
`title`, `backend`, `attempt`, `started_at`. In a live run those are the tasks
whose agent runs and the ones whose agent finished and orch is verifying; once
the run is over, only the tasks whose agent outlived it. `counts` is every task
by status, zeroes included, with `total`. `run` is `null` before any run was
recorded. Read-only: it is how a chat shows what the run is doing right now
without a terminal.

`run.status` is `live` or `ended`. It is `live` while the run's process is
alive, and also while an agent of another run of the project works (with
`--task-locks` the newest run may end first). Three more fields say how the
latest run ended. All three are absent while `status` is `live`, and each is
absent when nothing says it:

- `end_reason`: `finished` (its work is done), `stopped` (somebody stopped it),
  `stuck` (there is work left and none of it can move), `failed` (an error ended
  it) or `died` (its process is gone and it never said why). A run of an older
  orch may be `ended` with no `end_reason`.
- `ended_at`: when it ended; for a run that died, the time of its last event.
- `end_detail`: one line with more about it.

`needs_attention` is what needs a person, the most urgent first:
`{"items": [...], "total": n}`, with at most 50 items and the full count in
`total`. Each item has `task_id`, `title`, `reason`, `since` and `detail`. A
task has at most one item, the first reason of this table that applies,
`server_down` apart:

| `reason` | What it means | `since` | `detail` |
|---|---|---|---|
| `run_died` | The run's process is gone, it never said how it ended, and a task is still todo, in progress or blocked. It is about the run, so `task_id` and `title` are empty. It stays until the next run starts. | the run's last event; the clean-up of another run can still correct it, so tell a new one by `run.run_id` | empty |
| `question` | The task is blocked on a question of its agent. `orch task answer --id <task>` shows it and answers it. | when it was asked | empty: the text of a question never goes in this answer |
| `server_down` | A model server a live run paused: the tasks of its routes wait for it. One item per server, not per task: `task_id` and `title` are the task that found it, which may have an item of its own. Gone once the server answers again or the run that paused it ends. | when it was paused | `<server> (<reason>): <routes>`, the server as scheme, host and port; the reason is `down` (not answering), `key` (rejects the key) or `failing` (keeps failing) |
| `blocked` | The task is blocked for another reason. | when it was blocked | why |
| `stalled` | The task's agent is running and shows no sign of life. | when orch noticed | what it saw |
| `looping` | The task's agent is running and keeps making the same call. | when orch noticed | the call, and how often |
| `ci_failing` | The CI of the task's pull request failed, and the task is neither done nor blocked. | the task's last change of status | empty |
| `budget_wait` | The task waits for its provider's budget window to reset. Nobody has to do anything. | when it was held | the guardrail's reason |

Within a reason the newest goes first, then by task id. `detail` is one line of
at most 200 characters. `since` is empty when nothing says when, and does not
move while nothing changes, so a client can compare it to know what is new.

### `orch_events`

`{task_id?, limit?}` — the run's event log, oldest first. `limit` defaults to
20 (matching `orch events --tail`) and `0` means every event. Without
`task_id`, events across every task.

### `orch_context`

`{task_id?}`. Without a task: the project's `id`, `root`, `spec_root`, and
task counts per status (every status is a key, zeroes included).

With a task, it also returns what that task's dispatch prompt carries —
`description`, `files`, `spec_ref_path` (already joined to `spec_root`), its
finished `dependencies` **with the last thing each one reported**,
`pending_dependencies`, the ids that are not done yet, and `operator_notes`:
the operator's notes for the task and their answers to its questions, oldest
first, as the prompt renders them under **Operator notes** (every one, not the
prompt's newest five). `review_comments` are the line comments still waiting
for the task's agent (`path`, `line`, `side`, `code`, `text`).

`last_comment` is chosen exactly as the prompt chooses it
(`prompt.AgentComment` — one implementation, two callers), so a tool call and a
prompt never disagree about what a dependency said. Untruncated here, where the
prompt caps it at 500 characters: a prompt is a fixed budget, a tool result is
fetched on demand.

### `orch_report_finding`

`{type, title, summary, evidence?, repro?, suggested_fix?, confidence?, confirm_new?}`
— **queues** a bug, an improvement or a feature request **about orch itself**
for the operator (#536). Nothing is public until they send it with
`orch findings send` or the dashboard's Findings page, which files it on
`Guria-Studio/orch` labelled `auto-reported` (which `orch sync issues` refuses
to ingest, so a report never loops back as a task). `type` is `bug`,
`improvement` or `feature`.

- **On in new projects.** Off unless `.orchestrator/config.yaml` has
  `report_findings.enabled: true`, which `orch init` writes (a config without
  the key is off); the tool is listed either way and, when
  off, answers with an error telling the agent to tell the operator. Its
  search runs the operator's own `gh`, from the MCP server process; it files
  and comments nothing.
- **Deduplicated.** It first reads the reports waiting in this project's queue
  (`finding_queue`) and the issues it already filed (`filed_findings`), and
  searches `auto-reported` issues (open and closed) by the title's key words.
  A closed one with the same title (ignoring case and punctuation) returns
  `duplicate`. A likely duplicate among the queued, the remembered and the
  open ones — half the key words shared, or two plus the same quoted command
  or error string — returns `duplicate` (and the issue's `url`) (#441). Other
  matches return `similar` and queue nothing unless the call sets
  `confirm_new: true`. See [`DOGFOODING.md`](DOGFOODING.md).
- **Redacted before anyone sees it.** The project root becomes `<project>`,
  the home directory `~`, and token shapes (GitHub, GitLab, OpenAI, Anthropic,
  AWS, Slack, Google keys, JWTs, bearer and basic authorization, private key
  blocks, passwords and tokens in a URL or `curl -u`, cookies, and the value
  after a name such as `password=`, `api_key:`, `DB_PASS=` or `--token`, in YAML
  blocks, lists and Kubernetes `name:`/`value:` pairs too) `[redacted]`. A
  queued report is cleaned again, with the rules of the orch that shows and
  sends it. The operator's preview is the rest of the gate: client names or
  code can only be caught there.
- **Asked for.** With the opt-in on, every dispatch prompt ends with an
  optional "Feedback about orch itself" block, after the report-back step,
  inviting the agent to report what orch should do better or does not do.
  Without it the prompt is unchanged.
- Returns `{queued, queue_id?, url?, duplicate?, similar?, message}`.

### `orch_learn`

`{title, lesson, area?, tags?, kind?, task_id?}` — records one lesson for the tasks
after this one (#451): a convention, a trap, what fixed a failure, in a few
lines (more than 20 is refused). It is written as a markdown file under
`.orch/knowledge/` (`source: agent`, `task` from `task_id` or
`ORCH_TASK_ID`) **in the task's worktree** when it has one — next to the
project, `<project>.worktrees/<task>/` — and in the project root otherwise, so
it is committed with the task's work and reaches the base through its PR.
Later tasks whose files or spec fall under `area` get it first in their
prompt's `Project knowledge` block. Needs `knowledge.enabled: true` (what
`orch init` writes; absent is off): when off the tool is listed and answers
with an error saying so. `kind: rule` is refused: a rule (#505) is the
operator's to write. Returns `{id, path, message}`. See
[`CONFIG.md`](CONFIG.md#knowledge--new-451).

### `orch_knowledge_search`

`{query, task_id?, limit?}` — searches the lessons in the task's worktree (or
the project root) by BM25 over title, body, tags and area, best first,
`limit` 5 by default. The prompt already carries the most relevant ones; this
is for what they do not cover, and the agent rephrases as it likes. Returns
`{lessons: [{id, title, area, tags, source, task, created, body, path}],
message?}`; same opt-in as `orch_learn`.

### `orch_task_note`

`{task_id, note}` — leaves a note for the task's agent on the operator's
behalf; the prompt of the task's next attempt renders it under **Operator
notes**. The same write as `orch task note` (see [`CLI.md`](CLI.md)). Returns
`{task_id, message}`.

### `orch_task_stop`

`{task_id, hold?, note?}` — stops the task's running attempt on the
operator's behalf: with an `orch run` on the project it writes the request
that run acts on within a tick; with none it is a plain status change.
`hold` blocks the task afterwards (`held by the operator`); without it the
task is dispatched again at once, with `note` in its prompt, and the stopped
attempt does not count against `max_attempts`. Returns `{task_id, requested,
hold, from?, to?, message}` without waiting for the run. The same request as
`orch task stop`. For the agent the operator is chatting with — Claude Code
steering a run without leaving the chat — not for a dispatched agent.

### `orch_show`

Draws a component in the operator's desktop chat instead of writing it out
as text. **Listed only to the agent of a desktop chat conversation** (on the
Mac or on a server): the chat session opens a socket for its conversation
and puts `ORCH_SHOW_SOCKET` and `ORCH_SHOW_TOKEN` on the `orch` MCP server it
hands its agent, and `orch mcp` registers the tool only when both are set and
the socket answers. `.mcp.json` never carries them and `orch run` strips them
from every dispatched agent's environment, so a run's agents, and any other
MCP client, have no `orch_show` — its calls would have no window to reach.

The input is one object whose `component` picks what to draw; anything not
listed below is refused before the tool runs, and a field of one component
on another is refused too:

| component | input | drawn as |
|---|---|---|
| `tasks` | `filter?: {status?: [..], ids?: [..], milestone?: "F2", ready?: bool}`, `limit?: 1..200` | a sortable table of the tasks, each row opening its task |
| `options` | `question: string (1..500)`, `choices: [string (1..200)]` (2 to 8) | the question with one button per choice, plus *None of these* |
| `estimate` | `only?: glob (1..200)`, `max_tasks?: int ≥ 0` — as `orch run --only` / `--max-tasks` | the next run's tasks, cost and wall time, the cost per provider, the confidence and past attempts, the backlog it skips, with **Run** and **Adjust** |
| `permissions` | `task?: string (1..100)` | what claude agents are missing or were refused, read by the window from orch; only the operator's click allows it |
| `spend` | `days?: 1..90` (default 14) | a stacked bar chart of the cost per provider per UTC day, each provider's total written, with *Show as table* |
| `chart` | `kind: "bar" \| "line"`, `title?: string (≤500)`, `labels: [string (≤500)]` (1 to 366), `series: [{name: string (1..500), values: [number]}]` (1 to 8, each with exactly one value per label) | the agent's figures as bars or lines, one colour per series from the app's palette, a legend naming each series, with *Show as table*; under the *Data from the agent* mark |
| `table` | `title?: string (≤500)`, `columns: [string (≤500)]` (1 to 12), `rows: [[string (≤500)]]` (at most 200, each with exactly one cell per column) | the agent's rows as a table sortable by any column, every cell text, rows opening nothing; under the *Data from the agent* mark |

- **Numbers come from orch.** `tasks` takes a filter, never rows: `orch mcp`
  selects the tasks exactly as `orch_list_tasks` does (same filter, same
  live statuses) and keeps at most 200 rows. The agent cannot supply a
  task, a status or a count. `estimate` and `spend` take a selector the
  same way: a cost, a day or a provider in the input is refused.
- **`estimate` is `orch estimate`.** Its figures are what `orch estimate
  --json` prints for the same `--only` and `--max-tasks` at the same moment
  (both call one function): point figures — cost and wall time — with the
  confidence (`none` with no history, then `low`, `medium`, `high`) and the
  number of past attempts they rest on. No low–high range.
- **Run never starts a run by itself.** The component's **Run** opens the
  project's tasks tab, whose run panel asks *Start the run?*; only its
  **Start** starts it, the same run the panel's own Start starts, and
  **Cancel** starts nothing. Run is off, and says why, while a run already
  holds the project or the conversation's server is offline. **Adjust**
  puts `Adjust the run: ` in the composer for the operator to finish and
  send; it sends nothing.
- **`spend` reads the project's spend records** (the database's `spend`
  table, every provider): the cost per provider per UTC day over the last
  `days` days, today included, every day listed even when nothing was
  spent, rounded to cents, with each provider's total for the period.
- **`chart` and `table` are the agent's own data**, for figures orch does
  not hold: test results, benchmark timings, a comparison the agent
  computed. For the project's tasks, estimate or spend use `tasks`,
  `estimate` and `spend`, whose figures orch reads itself. Every chart or
  table carries a visible *Data from the agent* mark (a word and an icon,
  above it), so the operator never takes it for orch's own figures; its
  `title` is the component's heading, else *Chart* or *Table*. The agent
  chooses no colour, style, font or URL: the input has no field for one,
  and any extra field is refused. Numbers must be JSON numbers (a string,
  `null`, `NaN`, `Infinity` or a value beyond a float64 is refused), and a
  series whose `values` count differs from `labels`, or a row whose cell
  count differs from `columns`, fails the call naming the series or row;
  nothing reaches the window. Saved conversations keep the component as
  drawn, stamped with the time of the call.
- **The text result is the same data.** For `tasks`: one line per row,
  `<id> — <title> (<status>)`, then `and N more` when the cap left some
  out, or `No tasks match <filter>` when nothing matched. For `estimate`:
  the task count, cost and wall time, `Cost by provider: claude $2.25,
  codex $1.25`, the task ids, the confidence with the past attempts, the
  backlog note and, when a run holds the project, `A run is already going`.
  For `spend`: the period and its total, `By provider: …`, then one line
  per day (`2026-12-17: claude $1.00, codex $0.20`, or `nothing`); with
  nothing recorded, `No spend recorded in the last N days`. For `chart`
  and `table` it starts `Data from the agent:` and restates what was sent:
  the kind, title and sizes, then `Labels: …` and one `<series>: v1, v2, …`
  line per series, or the columns and one `cell | cell | …` line per row.
- **`options` waits for the click**, up to 10 minutes. The result's first
  line is the outcome — `chosen: <label>`, `dismissed` (*None of these*:
  ask the operator in words), `cancelled` (the turn or the conversation
  ended first) or `timed_out` — and a sentence after it says what to do.
  While it waits the server sends a progress notification every 15 s when
  the call carries a progress token, so a client that times out idle calls
  keeps waiting. If the agent abandons the call anyway, the component shows
  it as cancelled and the tool answers `the operator was not asked: the
  call was abandoned`. On a server, a waiting question survives the window
  detaching and is shown again on the next attach.
- **The agent's text is shown as text**: no Markdown, no HTML, no links.
- **Input caps**: 64 KiB per call; the per-field limits are in the table.

**Permission.** An agent may ask before calling `orch_show`, as before any
MCP tool: the chat shows its usual permission card. *Allow always* covers the
rest of the conversation, and [`orch claude-permissions`](#letting-claudes-agents-call-them)
already allows `mcp__orch` — this tool included — for a claude project. ACP
offers no way for a client to pre-allow a single tool, so orch adds none.

---

## What it does not do

- **No dispatching.** Nothing here starts a subprocess or spends money. The
  engine is driven by `orch run`, and an agent that could dispatch other
  agents is a different product.
- **No writes outside the status**, except the operator's notes and stop
  requests (`orch_task_note`, `orch_task_stop`) and a lesson file in the
  task's worktree (`orch_learn`). `orch_show` writes nothing: it draws in
  the desktop chat. Titles, descriptions,
  dependencies and estimates live in `tasks.json`, which a human or `orch
  atomize` owns.
- **No second view of the state.** The server shares one `state.Backend` with
  the engine, so an agent asking "am I still in-progress?" gets the run loop's
  answer and not a stale copy.

---

## Related

- [`CLI.md`](CLI.md) — every implemented subcommand, this one included
- [`CONFIG.md`](CONFIG.md) — `budgets.yaml`, `spec_root` and the rest
- [`PREFLIGHT.md`](PREFLIGHT.md) — what `orch doctor` checks, `mcp.config` included
