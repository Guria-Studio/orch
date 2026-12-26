---
type: spec
project_id: orch
phase: 29
version: 0.1
depends_on:
  - docs/CONFIG.md
  - docs/CLI.md
  - docs/SPEC-FORMAT.md
  - desktop/README.md
  - specs/f28-small-tasks.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-26
title: Failures and supervision
---

# F29 — Failures and supervision

F28 lets an open-weight model execute small tasks. This phase says what orch does when
that does not work: the model server is off, the agent cannot do the task, it gets
stuck, or nobody is looking. Nine gaps, checked in the code of branch `stage2/spec` at
1a991bf1. Line numbers are of that commit; all paths are under `internal/` unless said.

1. **A server that is off costs attempts.** orch does not know a route's server.
   `providers/classify.go:85` has no marker for a refused connection, so the failure is
   an ordinary one: it spends the attempt and then blocks the task.
2. **Another model arrives only at the third attempt.** `engine/retry.go:122` escalates
   when `next == 3`. A timeout never does (`retry.go:21`, not retried), and work that
   fails the local verify goes back to the same route and then blocks
   (`engine/reaper.go:204`).
3. **The new route is forgotten.** The escalated route lives in the retry queue, in
   memory. The ready set takes `s.Routes[task.Model]` (`engine/scheduler.go:457`), and so
   do a red CI and a conflicting PR (`engine/cipoll.go:612`, `:743`, `:828`). A new
   `orch run` sends the task back to the model that could not do it. A semantic collision
   (`engine/semantic.go:186`) does the same, and the semi-mode gate
   (`engine/scheduler.go:467`) judges premium and critical by the authored route.
4. **pi has no loop detection.** `providers/activity.go:51` reads no pi event, so the
   watch sees no tool call of a pi agent.
5. **The loop rule counts calls that are not in a row.** `engine/watch.go:328` counts one
   call among the last 20, whatever happened between. An agent that runs its tests,
   edits, and runs them again is reported.
6. **A stuck agent is only reported.** `engine/watch.go:92` records and notifies; it
   stops nothing. It holds the local model until the timeout.
7. **`retry.timeout` and `retry.ci_failed` are accepted and not read**
   (`config/config.go:376-381`; `docs/CONFIG.md:443` says so).
8. **A red PR that cannot go back to its agent holds the run open.** When
   `redispatch` returns false (`engine/cipoll.go:574`) the row stays pending and its CI
   attempts stay the same, so every poll tries again and the run never ends.
9. **A supervisor has to poll.** No command waits until something needs attention.

Decisions already taken by the owner:

- D1. Open-weight models only execute. A small task its model cannot do goes directly to
  a Claude Sonnet or Codex route.
- D2. A model server that is down is not a failure of the task: orch pauses that route,
  notifies, and waits, spending no attempt and handing nothing over.
- D3. A stuck agent on a small task is cut; orch says which task, why, how long it had
  and who follows; the task goes to Sonnet or Codex.
- D4. The route field is `task_size: small`. Nothing is tied to one provider: a model
  named here is a recommendation.
- D5. A stage is not done until the IDE shows it.

**What does not change.** A project with no `task_size: small` route and no server
behaves as today, except: the loop rule, `retry.timeout` and `retry.ci_failed` when
written, a red PR that now blocks instead of holding the run, a third-attempt
escalation that is now remembered, and a timed-out attempt that keeps its worktree. A
`pi` route gets a server from `models.json` without any change to the project. No
database migration.

**Out of this phase.** Personal hooks (stage 3). Moving a paused route to another server
(D2 says wait). Sending a badly written task back to the planner, and checking a task
before each dispatch: proposals of the discussion, with no decision. A pause kept in the
database: a new run probes again and finds out. An MCP tool for waiting:
`orch_run_status` exists and an agent can run the command. A hand-over for agents that
ask a question or block themselves: that is a person's turn, not a failure. Making an
older orch respect a hand-over: on the same database it ignores it and dispatches the
small route again.

## Decisions (agreed)

- D6. At the cap the run stops: the task is blocked, nothing else starts, running agents
  finish.
- D7. A stuck agent on a normal Claude or Codex task is only reported.
- D8. A small model gets one retry, with the failure shown, before the hand-over.
  Timeouts and cuts hand over at once.
- D9. Cutting a small task's stuck agent is on by default
  (`supervision.cut_stuck_small: true`), after `watch.stall_after_s` of silence.
- D10. A normal task with `escalation_model` escalates when it does today; the new route
  is now remembered.
- D11. "While you were away" is a card on Home after 10 minutes away.
- D12. The automatic target is only a Claude Sonnet route, else a Codex one. What a
  person writes in `escalation_model` or `handover_to` is respected if that route is not
  small.

## Decisions accepted by the owner (2026-12-26)

- D13. The cap (`supervision.max_handovers`) is 3; 0 is no cap. If nearly every small
  task fails, the plan or the model is wrong.
- D14. With nothing written, the hand-over goes to a Claude Sonnet route, else a Codex
  one; with neither, the task is blocked and orch says what to set.
- D15. A pi route's server address (`baseUrl`) is read from pi's `models.json`, never
  the key: the address is written in one place, and tunnel URLs change.

## Contracts

### Config keys

New block in `config.yaml`, read by Go only. All keys optional.

```yaml
supervision:
  handover_to: []          # route keys, tried in order
  small_attempts: 2        # dispatches of a small route before the hand-over; minimum 1
  max_handovers: 3         # per orch run; 0 means no cap
  cut_stuck_small: true    # needs watch.enabled
```

`retry.timeout` and `retry.ci_failed` are read **only when written**:

| Key | Meaning | Absent |
|---|---|---|
| `retry.timeout.max_attempts` | Dispatches of a task whose attempt timed out, the first included | As today: no retry, except the one longer attempt of an agent still working |
| `retry.timeout.backoff_seconds` | Wait before that retry | `retry.backoff_seconds` |
| `retry.ci_failed.max_attempts` | Dispatches after a red CI; 0 sends nothing back | `vcs.ci_max_retries` |
| `retry.ci_failed.backoff_seconds` | Wait before that dispatch | 0 |

### Route fields

In `model_router.yaml`:

```yaml
pi/qwen-local:
  backend: pi
  cli_model: llamacpp/qwen3-coder
  tier: cheap
  task_size: small
  server: http://127.0.0.1:8080/v1   # optional
```

- `server` is an `http` or `https` URL with no user or password in it, or `none` (never
  probe). Anything else is a load error that names the route. It is the base under which
  `/models` answers.
- Without it, a `pi` route takes `providers.<provider>.baseUrl` from `models.json` in
  `$PI_CODING_AGENT_DIR` (default `~/.pi/agent`), where `<provider>` is `cli_model` up to
  the first `/`. Of that provider only `baseUrl` is taken, and `api` is looked at to know
  whether the address has a `/models`. No server: no file, no such
  provider, no `baseUrl`, a value with `$`, or an `api` that is written and does not start
  with `openai` (those have no `/models` under the base).
- Other backends have a server only when `server` says so.
- **Probe:** `GET <server, without userinfo and trailing slash>/models`, 5 s, no
  redirects followed, no `Authorization` header.

| Answer | Means |
|---|---|
| any answer with the header `Ngrok-Error-Code` | down: ngrok answered, not the server |
| 2xx, 401 or 403 | up: something answered |
| 404, 405 or 501 | up: something answered and has no `/models` |
| anything else (5xx, a redirect), an error, a timeout | down |

A probe cannot tell whether the server accepts the agent's key. A rejected one shows
when the agent runs (F29.2.T3).

Every probe runs off the run loop.

**Printing a server.** `providers.RedactServer(url)` returns `scheme://host[:port]` and
nothing else; every event, reason, defer reason, notification, warning, attention detail
and API field uses it. Text from elsewhere that may hold the URL (Go's `*url.Error`,
pi's error message, the retry note) goes through `providers.ScrubServer(text, url)`
first, which puts the redacted form in place of every `http(s)` URL and removes the
server's userinfo, path and query wherever they appear.

### Events

One table, no migration. Three new types, all Go only. An older orch reads them as
unknown rows; it does not write them.

| Type | `task_id` | `extra` |
|---|---|---|
| `route_paused` | the task that found it | `server` (redacted), `routes` (every router key with that server), `reason` (`down`, `key` or `failing`) |
| `route_resumed` | the same task | `server`, `routes`, `waited_s` |
| `handover_capped` | the task not handed over | `from_route`, `route` (the target it would have had, may be empty), `cause`, `count`, `after_s` |

The existing `escalate` is the record of a hand-over. It keeps the fields it has today
(`attempt`, `from_route`, `to_route`, `from_cli_model`, `to_cli_model`, `failure_class`,
`reason`) and gains `cause`, `after_s` (seconds from the dispatch of the attempt),
`doing` (the last tool call, bounded, only for a cut), and, only for cause `ci`,
`ci_attempts` and `pr_url`. `cause` is `verify`, `failed`, `timeout`, `stalled`,
`looping`, `ci`, or `attempt` for the third-attempt escalation. A row without `cause`
was written before F29 and is never honoured, so an existing project sees nothing new.

New failure classes of an attempt: `server_down` and `stuck`.

### The current route of a task

`project.CurrentHandover(task model.Task, events []project.Event) (Handover, bool)`,
with `Handover{From, To, Cause, PRURL, At string; AfterS, CIAttempts int}`, over the
task's events oldest first: the newest `escalate` that has a `cause` and whose
`from_route` equals the task's `model`, unless a `task_edited` whose `fields` hold
`model` came after it.

A change of model is what cancels a hand-over, and it has to be on record, or `X`, then
`Y`, then `X` again would revive it. Three writers put a `task_edited` with `fields:
["model"]` on the log: `orch task edit` and the dashboard (they already do, also when the
value is the same); `orch atomize --apply`, for each task whose model it changes; and a
run that loads or reloads `tasks.json` and finds a task's model different from the live
hand-over's `From`. A hand edit of `tasks.json` undone before any orch command reads it
leaves no trace and changes nothing.

**Reading.** The engine reads a task's events once, the first time it needs the route,
and keeps the answer in memory (`permanentlyStuck` asks on every tick, five times a
second). It updates it when it writes a hand-over, and forgets it when the event cursor
of `takeStopRequests` (`engine/steer.go`) sees an `escalate` or `task_edited` of that
task, which covers a second process. The method is on an optional interface, as
`TaskPRReader` is (`engine/scheduler.go:353`):

```go
type TaskEventReader interface {
	TaskEvents(ctx context.Context, taskID string) ([]project.Event, error)
}
```

`StateRecorder` implements it with `Backend.Events(ctx, taskID, 0)`. Of the test
doubles of `RecordBackend` only `fakeBackend` (`engine/reaper_test.go`) needs it; one
without it has no hand-overs. A read that fails skips the dispatch until the next tick:
it must not fall back to the small route.

**Who uses it** (every place that picks or judges a route for a dispatch): the ready set
and the gate (`scheduler.go:457`, `:467`), the CI poller (`cipoll.go:612`, `:743`,
`:828`), the semantic collision (`semantic.go:186`), the resumed verify (`resume.go:320`)
and `dispatchBlocker` (`runner.go:718`). Previews that show or sum the authored model
(`cli/project.go:254`, `cli/permissions.go:33`, `cli/start.go:302`,
`doctor/backends.go:37`) keep it.

**The gate.** In semi mode `IsCritical` and the prompt get a copy of the task whose
`model` is the current route key, so a hand-over to a premium route is asked about. A
hand-over waiting in the retry queue is asked once, before its first dispatch: *defer*
takes it out of the queue (the ready set offers it again, with the current route), *skip*
blocks it, *quit* keeps it queued.

A `To` that is no longer in the router is chosen again as a new hand-over target; with
none, the task is blocked, never sent back to the small route.

### The worktree of a failed attempt

Today it is kept only for a send-back, a failover or a commit that failed
(`engine/reaper.go:233`); anything else is committed and removed (`reaper.go:236`), and
the next dispatch starts from the base. After a **hand-over**, a **cut**, a **timeout**
or a **`server_down`**: commit first (`commitWork`), keep the worktree and set
`s.retryWorktree[id]`, as `failover.go:88` does, so the next agent works on top. If the
commit fails, block the task with that reason: nothing is ever created over uncommitted
work. This lasts for the run; a new run salvages the branch as today.

### Notifications

Slack and Discord messages are English, like all of `notify`.

| Method | Text |
|---|---|
| `ServerDown(server, routes, reason)` | `:electric_plug: orch: model server <server> <problem>; tasks of <routes> wait for it` |
| `ServerBack(server, waited)` | `:white_check_mark: orch: model server <server> answers again after <waited>` |
| `HandedOver(task, from, to, cause, after)` | `:arrow_right: orch: task <task> goes from <from> to <to>: <why> after <after>` |
| `HandoverCapped(task, count)` | `:octagonal_sign: orch: hand-over cap reached (<count> in this run): task <task> is blocked and the run starts no more tasks` |

Names are in backticks, as in the other messages. `<server>` is redacted. `<problem>`
by reason: `is not answering`, `rejects the key`, `keeps failing`. `<why>` by cause: `its checks kept
failing`, `it kept failing`, `it ran out of time`, `it went silent`, `it was repeating
the same call`, `its CI kept failing`.

### Attention

New reason `server_down`, one item per server, not per task: a `route_paused` of a
server with no later `route_resumed` of it, written since the run started, while the run
is live. `task_id` and `title` are the task of that event, `since` its time, and `detail`
is `<server> (<reason>): <routes>`. Order: `run_died`, `question`, `server_down`,
`blocked`, then as today. An older client shows its generic "needs attention".

### Dashboard API

A task in the task payloads and in `working[]` of `/api/now` gains an optional object,
absent when the task has no hand-over. `model` stays the one in `tasks.json`.

```json
"handover": {"from": "pi/qwen-local", "to": "claude/sonnet", "cause": "stalled",
             "at": "2026-12-26T14:02:11Z", "after_s": 612}
```

### `orch wait`

```text
orch wait [--timeout <duration>] [--since <RFC3339>] [--interval <duration>] [--grace <duration>] [--json]
```

Waits until something needs attention or the run ends, then prints and exits. It writes
nothing to the project.

| Flag | Default | |
|---|---|---|
| `--timeout` | 0 (none) | give up after this long |
| `--since` | none | only attention items whose `since` is later; an item with an empty `since` is then ignored |
| `--interval` | 10s | how often it reads |
| `--grace` | 15s | with no live run at start, how long to wait for one (for `orch run &` followed by `orch wait`) |

| Exit | When |
|---|---|
| 0 | the run is `finished` and nothing needs attention |
| 3 | something needs attention (every reason but `budget_wait`), now or already at start |
| 4 | the run ended otherwise: `stopped`, `stuck`, `failed`, `died`, `ended` |
| 5 | `--timeout` passed |
| 1 | error, or the project never had a run |
| 2 | invalid project layout |

Attention is checked before the run's end. An agent that loops on it passes `--since`:
without it an old blocked task answers at once, every time. Tasks are read through
`project.Open`. `--json` prints one object, where
`reason` is `attention`, `run_ended` or `timeout`, `run` is the run as `/api/now` words
it, and `at` is the time of the reading, to pass as the next `--since`:

```json
{"reason": "attention", "at": "2026-12-26T14:02:20Z", "run": {}, "needs_attention": {"items": [], "total": 0}}
```

Without `--json`: one line per item, `<task or "run">  <reason>  <detail>`, or
`run <status> <end reason>`, or `timeout`.

### Rules every task here follows

- A project with no small route and no server is unchanged; a test says so where the
  task touches the engine.
- Tests first, seen failing (checklist rule 24). No `time.Sleep` and no wall clock in
  tests: use the scheduler's `now` and a fake probe.
- Words on screen in `en`, `es` and `pt`.
- In a fresh worktree the tests of `internal/dashboard`, `internal/publish` and
  `desktop` need `make web` once: they embed the built bundles.
- IDE tasks that touch the main entry run `pnpm build && node scripts/chunk-budget.mjs`
  in `desktop/frontend` and state the delta.
- No new dependency. Never open the app: see the *Manual check*.

**Order.** The engine tasks share `scheduler.go`, `reaper.go`, `cipoll.go` and
`docs/CONFIG.md`, so their dependencies chain them. These can run at once, sharing no
file: first F29.1.T1, F29.1.T2, F29.1.T3, F29.5.T1 and F29.7.T1; then F29.1.T4,
F29.2.T1, F29.8.T1 and F29.8.T5; then, beside the engine chain, the rest of F29.8.

## F29.1 — Package: contracts

### F29.1.T1 — Events, failure classes and their words in the feed

Add the three event types and the five `escalate` fields of *Events* to the closed set
(`state/types.go`), to `state/eventfields.go`, to its copy
`state/testdata/event-fields.json` and to `goOnlyEventTypes`. Add the constants in
`engine/record.go`, the failure classes `FailureServerDown` and `FailureStuck` in
`providers/classify.go`, and severity and icon in `dashboard/events.go` (`route_paused`
warn, `route_resumed` info, `handover_capped` err; icons `ROUTE`, `ROUTE`, `ESC`).

The desktop feed needs an entry for every written type
(`desktop/frontend/src/eventContract.test.ts`), so it goes here. `escalate` picks its
key by `cause`; without one, or with `attempt`, it reads as today.

| Key | en | es | pt |
|---|---|---|---|
| `runfeed.ev.route_paused` (reason `down`, or none) | Model server down, waiting | Servidor del modelo caído, esperando | Servidor do modelo fora do ar, aguardando |
| `runfeed.ev.route_paused_key` | Model server rejects the key, waiting | El servidor del modelo rechaza la clave, esperando | O servidor do modelo recusa a chave, aguardando |
| `runfeed.ev.route_paused_failing` | Model server keeps failing, waiting | El servidor del modelo sigue fallando, esperando | O servidor do modelo continua falhando, aguardando |
| `runfeed.ev.route_resumed` | Going on with the model server | Se retoma el servidor del modelo | Retomando o servidor do modelo |
| `runfeed.ev.handover_capped` | Hand-over cap reached | Tope de traspasos alcanzado | Limite de repasses atingido |
| `runfeed.ev.escalate_verify` | Handed over: checks kept failing | Traspasada: las comprobaciones siguieron fallando | Repassada: as verificações continuaram falhando |
| `runfeed.ev.escalate_failed` | Handed over: the agent kept failing | Traspasada: el agente siguió fallando | Repassada: o agente continuou falhando |
| `runfeed.ev.escalate_timeout` | Handed over: out of time | Traspasada: se acabó el tiempo | Repassada: o tempo acabou |
| `runfeed.ev.escalate_stalled` | Cut: silent agent, handed over | Cortada: agente en silencio, traspasada | Cortada: agente em silêncio, repassada |
| `runfeed.ev.escalate_looping` | Cut: repeating itself, handed over | Cortada: en bucle, traspasada | Cortada: em loop, repassada |
| `runfeed.ev.escalate_ci` | Handed over: CI kept failing | Traspasada: la CI siguió fallando | Repassada: a CI continuou falhando |

Done when: these tests pass and were seen failing first —
in `internal/state/eventtypes_test.go` and `eventfields_test.go`: the three types are in
the set and the copy matches; in `internal/dashboard/runevents_test.go`: their severity and
line; in `desktop/frontend/src/runFeed.test.ts`: an `escalate` with each cause, one
without, and the three new types; `eventContract.test.ts` passes.

Verify: `make web && go test ./internal/state ./internal/providers ./internal/dashboard` and
`cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Closed sets and words, with tests that already say what is missing.
- **Dependencies**:
- **Files**:
  - `internal/state/types.go`
  - `internal/state/eventfields.go`
  - `internal/state/eventtypes_test.go`
  - `internal/state/testdata/event-fields.json`
  - `internal/engine/record.go`
  - `internal/providers/classify.go`
  - `internal/dashboard/events.go`
  - `internal/dashboard/runevents_test.go`
  - `desktop/frontend/src/runFeed.ts`
  - `desktop/frontend/src/runFeed.test.ts`
  - `desktop/frontend/src/i18n/parts/runfeed.ts`

### F29.1.T2 — The `supervision` block and the route's `server`

Add `Config.Supervision` with the keys, defaults and known-key list of *Config keys*; a
`small_attempts` below 1 is 1, a `max_handovers` below 0 is 0. Add `RouteEntry.Server`
with the validation of *Route fields*. The frozen config goldens in
`internal/config/testdata/` must not move: follow what the Go-only `watch` block does.
Document them in `docs/CONFIG.md`, saying that the behaviour arrives with F29, and in one
line: a server behind a public tunnel needs a key, set in the agent's own
configuration; orch never reads it.

Done when: these tests pass and were seen failing first —
in `internal/config/config_test.go`: the defaults with no block, each key read, the two
clamps, no unknown-key warning; in `internal/router/router_test.go`: a URL, `none`, and
errors for `ftp://x`, `http://u:p@x` and `x:8080`.

Verify: `go test ./internal/config ./internal/router ./internal/model`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Two declarations with validation, in code that has many like them.
- **Dependencies**:
- **Files**:
  - `internal/config/config.go`
  - `internal/config/load.go`
  - `internal/config/config_test.go`
  - `internal/model/route.go`
  - `internal/router/router.go`
  - `internal/router/router_test.go`
  - `docs/CONFIG.md`

### F29.1.T3 — Four new notifications

Add the four methods of *Notifications* to `notify.Notifier` and to the engine's
`Notifier` interface (`engine/scheduler.go:303`), and to the fakes that implement it.
Nothing sends them yet. Each
task that does also adds its row to the message table of `docs/CONFIG.md`.

Done when: these tests pass and were seen failing first —
in `internal/notify/notify_test.go`: the text of each, each `<why>` and `<problem>`, and
a task id or server with a line break is cut to one line.

Verify: `go test ./internal/notify ./internal/engine`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Four messages beside five like them.
- **Dependencies**:
- **Files**:
  - `internal/notify/notify.go`
  - `internal/notify/notify_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/reaper_test.go`
  - `internal/engine/watch_test.go`

### F29.1.T4 — `validate` and `doctor` check the written targets

`orch validate` gets an error when a small route's `escalation_model` points to a small
route, and when a key of `supervision.handover_to` is not a route or is small
(`cli/validate.go`). `orch doctor` gets a check `config.handover` that warns, naming the
key, when a written target of a small route is neither `claude` nor `codex`. At run time
such a small or missing target is skipped. Say both in `docs/CONFIG.md`, beside
`supervision`.

Done when: these tests pass and were seen failing first —
in `internal/cli/validate_handover_test.go`: each error, and a project with no small
route is as before; in `internal/doctor/handover_test.go`: the warning, and none for
claude and codex.

Verify: `go test ./internal/cli ./internal/doctor`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Two read-only checks beside others.
- **Dependencies**: F29.1.T2
- **Files**:
  - `internal/cli/validate.go`
  - `internal/cli/validate_handover_test.go`
  - `internal/doctor/handover.go`
  - `internal/doctor/handover_test.go`
  - `internal/doctor/doctor.go`
  - `docs/CONFIG.md`

## F29.2 — Package: pause a route whose server is down

### F29.2.T1 — A route's server, its probe and its redaction

New file `internal/providers/server.go`, as in *Route fields*:
`ServerURL(route model.RouteEntry, piDir string) string` ("" is none);
`Probe(ctx, client, url string) error` (nil is up); `RedactServer(url) string`;
`ScrubServer(text, url) string`. `Probe` returns errors already scrubbed.

Done when: these tests pass and were seen failing first —
in `internal/providers/server_test.go`, with a temporary `models.json` and an
`httptest` server: `server` wins over `models.json`; `none`; pi without file, provider
or `baseUrl`; a `$` value; an `api` of `anthropic-messages`; another backend with no
`server`; every row of the probe table; a redirect is not followed; no `Authorization`
header arrives, also for an address with userinfo; and one URL with a secret in its
userinfo, its path and its query, of which `RedactServer`, `ScrubServer` over a
`*url.Error` and over a message that repeats the parts, and `Probe`'s error show none.

Verify: `go test ./internal/providers`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Four small pure functions with their cases listed.
- **Dependencies**: F29.1.T2
- **Files**:
  - `internal/providers/server.go`
  - `internal/providers/server_test.go`

### F29.2.T2 — Gate and resume

New file `engine/pause.go`, one state per server URL, in memory. The probe and its
goroutine are injectable (as `p.spawn` in `engine/cipoll.go`).

**Before a dispatch**, beside `providerOff` (`engine/scheduler.go:614`): a route with a
server and no good answer in the last 10 s starts a probe off the loop and is not
dispatched on this tick; no attempt, no event, lock released, defer reason
`server-check:<redacted>`. When the answer is not up, the server is paused: defer reason
`server-down:<redacted>`, `route_paused` with every route of that server, and
`ServerDown`.

**While paused** with reason `down`, probe every 15 s (the other two reasons are timed,
F29.2.T3). Two ups in a row resume it: `route_resumed`,
`ServerBack`, and the tasks dispatch on the next refill. Anything else starts the count
again. A server paused again within 10 minutes of resuming writes its event but sends no
`ServerDown`; if that pause is still on 10 minutes later, it sends it then. `ServerBack`
follows only a pause whose `ServerDown` was sent. A semi-mode yes holds only for the task
definition and effective route it was given for. While a task is ready and waits for
something else, its server is asked again once the answer is 5 s old, so that a freed slot
does not go to a task of lower priority. A paused address that no route leads to any more,
because pi's `models.json` changed, ends with `route_resumed` and no message.

A paused route keeps the run open, as a capped provider does; the others go on. The
30-minute warning names the server. Nothing is stored: after a crash or a new run, the
first probe finds out. Two processes (`--task-locks`) each probe and notify.

Done when: these tests pass and were seen failing first —
in `internal/engine/pause_test.go`, with a fake probe and clock: down from the start
dispatches nothing and uses no attempt; a slow probe does not block a tick; two ups
resume; up, down, up does not; every route paused keeps
the run open; a route with no server never probes; no event or log line holds the URL's
path.

Verify: `go test ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: A new gate in the dispatch path, with state and a goroutine.
- **Dependencies**: F29.1.T1, F29.1.T3, F29.1.T4, F29.2.T1
- **Files**:
  - `internal/engine/pause.go`
  - `internal/engine/pause_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/runner.go`
  - `internal/engine/fromproject.go`
  - `docs/CONFIG.md`

### F29.2.T3 — Classify after a failure

For a failed or timed-out attempt of a route with a server, in `supervise`
(`engine/reaper.go:44`, already off the loop). Only the CLI's own structured error is
matched, lower case: never the output, and never an error message that is a line of it
(each adapter says which it is, `providers.Result.ErrorStructured`; agy's never is, so
there only the probe decides). A status code counts where it is a whole number, so
`12,403` holds no 403. The operator's stop wins, and an attempt that exited well
is never reclassified.

| Case | What orch does |
|---|---|
| The message holds a 401 or 403 status, `unauthorized`, `forbidden` or `invalid api key` | `server_down`; pause the server at once, reason `key` |
| The probe is not up | `server_down`; pause the server, reason `down` |
| Up, and the message holds `econnrefused`, `connection refused`, `connection error`, `enotfound`, `fetch failed`, `econnreset` or `socket hang up`, or is `terminated` and no more (the connection cut half way) | `server_down` |
| Up, and the failure is `transient` by a 5xx (`internal server error`, `bad gateway`, `service unavailable`, `gateway timeout`, a 500/502/503/504 status), or the message holds `out of memory` | `server_down` |
| Else | as today |

First row that applies. A pause here writes `route_paused` after the attempt's outcome,
and sends `ServerDown`. A rejected key is the server's problem, not the task's, so it
never ends as `permission` on a route with a server. The attempt's recorded reason is
then `the server rejects the key`, in place of the agent's message, which may repeat part
of a secret; a filesystem `permission denied` does not match the row.

A `server_down` attempt is not a failure of the task: no `handleFailure`, no retry note,
no hand-over, no try counted; it keeps its worktree (*The worktree of a failed attempt*)
and goes back in the retry queue with **the same attempt number** and route, 15 s later.

Three `server_down` in a row on one server with the probe up pause it with reason
`failing`.

**The bound of a task.** A task gets 5 `server_down` attempts in a row with the server
answering without spending a try. From the next one on, such an
attempt is the task's own failure, with the class its message has and the normal
treatment, hand-over included. Other tasks' ends do not touch the count; only an end of
another kind of the same task resets it. An attempt with the probe down never counts, nor
does one with a rejected key: the server is waited for, and the key is a person's to fix. The count is in memory, so a new run starts it over.

**Resuming `key` and `failing`.** A probe cannot resume them, since the server was already
answering: after 10 minutes the server resumes by itself (`route_resumed`) and the tasks
try again. For `failing` the count is left at two, so one more such failure pauses it
again; `key` pauses again at the first. A successful or otherwise-failed attempt on the
server sets the count to zero.

A `route_paused` that only repeats a `key` pause carries `since`, when that pause began,
and the attention item keeps that time, so `orch wait --since` wakes for it once. The
30-minute stall warning does not fire while a key is wrong, each retry counting as
progress: `ServerDown` has already told the person.

No capture of pi against a closed port is needed: the markers above are the test input.

Done when: these tests pass and were seen failing first —
in `internal/engine/pause_classify_test.go`: each row; the same attempt number and the
worktree kept; a commit that fails blocks; a 401 pauses at once with `key`, spends no
attempt, hands nothing over, records none of the message, and ten minutes resume it;
three in a row pause with `failing`, ten
minutes resume it and one more pauses; a success resets the count; the event holds no
part of a URL from the message.

Verify: `go test ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Changes the outcome path of the loop.
- **Dependencies**: F29.2.T2
- **Files**:
  - `internal/engine/pause.go`
  - `internal/engine/pause_classify_test.go`
  - `internal/engine/reaper.go`
  - `docs/CONFIG.md`

## F29.3 — Package: the hand-over

### F29.3.T1 — A task remembers its route

Everything in *The current route of a task*: `project.CurrentHandover`, one engine
function that gives a task's route (the hand-over's `To` without its `EscalationModel`,
with small routes taken out of its `Failover`, else `Routes[task.Model]`; then `routeFor`,
`engine/failover.go:63`), the cache, the users listed there, the gate, and the three
writers of `task_edited`. The third-attempt escalation now writes `cause: attempt`.

With this, that escalation is remembered. It is the only change of behaviour of this
task. Say it in `docs/CONFIG.md` where `escalation_model` is, with how to send a task
back.

Done when: these tests pass and were seen failing first —
in `internal/project/handover_test.go`: none, one, two, no `cause`, another
`from_route`, a `task_edited` with and without `model`; in
`internal/engine/route_test.go`: after a restart, a red CI, a conflict, a semantic
collision and a task put back to `todo`, the dispatch is on the new route; model `X`,
`Y`, `X` through an edit, an atomize and a reload does not revive it; semi mode asks for
a premium target in both queues; many ticks read a task's events once; a second writer's
event is seen; a failed read dispatches nothing.

Verify: `go test ./internal/project ./internal/engine ./internal/cli`

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: One rule that many paths of the engine have to share.
- **Dependencies**: F29.2.T3
- **Files**:
  - `internal/project/handover.go`
  - `internal/project/handover_test.go`
  - `internal/engine/route.go`
  - `internal/engine/route_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/cipoll.go`
  - `internal/engine/semantic.go`
  - `internal/engine/resume.go`
  - `internal/engine/runner.go`
  - `internal/engine/steer.go`
  - `internal/engine/record.go`
  - `internal/engine/reaper.go`
  - `internal/engine/reaper_test.go`
  - `internal/cli/atomize.go`
  - `docs/CONFIG.md`

### F29.3.T2 — A small task its model cannot do is handed over

New file `engine/handover.go`. It applies when the attempt's route is small. A **try** is
a failure that counts against the current route: a failed local verify, or a failed
attempt of the classes in the third row. It is counted in memory per task, not read from
the attempt number (conflict and CI dispatches raise that too), set to zero by a
hand-over, and starts at zero in a new run.

| What happened | Now |
|---|---|
| The local verify failed, tries below `small_attempts` | Sent back to the same route, as today |
| The local verify failed, tries at `small_attempts` | Hand-over, cause `verify`, with the feedback file |
| `transient`, `parser`, `other`, `version_drift` with no fallback model, tries below `small_attempts` | Retried on the same route |
| The same, tries at it | Hand-over, cause `failed` |
| Timeout | Hand-over at once, cause `timeout`, before the longer attempt of `ActiveAtTimeout` |
| `rate_limit` | Never a hand-over. The route's failover if it has one; else retried after the rate-limit backoff up to `retry.rate_limit.max_attempts`, then blocked |
| `permission`, `budget`, id spoof, blocked by the agent or by the guard, stopped by the operator, `server_down` | As today, no hand-over |

`verify.max_attempts` and `retry.<class>.max_attempts` still lower the number when they
are lower. `DecideRetry` ignores `EscalationModel` when `in.Route.SmallTasks()`, so the
attempt-3 case never runs for a small route: that key is then only the hand-over's
target.

**Target**, first that applies: the route's `escalation_model`; the keys of
`supervision.handover_to`; then the router's keys, sorted, with backend `claude` and a
`cli_model` holding `sonnet`, then backend `codex`. A small route is never a target, and
the target's failover skips small routes. Among the candidates of a list, take the first
whose provider is neither turned off nor over budget; when all are, take the first and
let the usual gates wait. No candidate: block with `<reason>; no route to hand it to: set
escalation_model on the route or supervision.handover_to`. A target without login fails
as `permission` and blocks, as today.

**Order of writes:** `escalate` first, then the status, then the queue. If the
`escalate` write fails, block the task with `the hand-over could not be recorded: <err>`.
A crash before the event means one more small attempt; after it, the route is kept. Reset
the task's tries, verify send-backs and timeout scale, and give the target its own
attempts: `DecideRetry` counts from the hand-over, while the recorded attempt number goes
on. One hand-over per task: the target's `escalation_model` is not used. Send
`HandedOver`. The worktree is kept, as in *The worktree of a failed attempt*, for this
and for every timeout.

Done when: these tests pass and were seen failing first —
in `internal/engine/handover_test.go`: each row of the table; two conflict dispatches do
not use a try; the order of the target, including a written small one skipped, a
provider turned off and one with no budget; no candidate blocks with the message; a
failed event write blocks; the next agent finds the previous one's file in its worktree
after `verify`, `failed` and `timeout`, and a failed commit blocks; in `retry_test.go`: a
small route never escalates by attempt number.

Verify: `go test ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Decides between retry, send back, hand over and block.
- **Dependencies**: F29.3.T1
- **Files**:
  - `internal/engine/handover.go`
  - `internal/engine/handover_test.go`
  - `internal/engine/reaper.go`
  - `internal/engine/verifygate.go`
  - `internal/engine/retry.go`
  - `internal/engine/retry_test.go`
  - `docs/CONFIG.md`

### F29.3.T3 — The cap stops the run

Count in memory the hand-overs from small routes of this `orch run`; the third-attempt
escalation of a normal route does not count. When the next one would pass
`max_handovers`: write `handover_capped`, send `HandoverCapped`, block the task with
`hand-over cap reached (<n> in this run)`, and set a flag of its own, `capped`.

While `capped`: `Refill` starts nothing, from the ready set or the retry queue; the CI
poller and the semantic collision treat it as draining, so no task is reopened that will
never start (`engine/cipoll.go:555`, `:691`); running agents finish and are recorded. The
walk checks it before any wait (beside the drain check, `engine/runner.go:266`): with
nothing in flight, `CleanupWorktrees`, and the run ends `stuck`, detail `hand-over cap
reached (<n> in this run)`, exit 1, not waiting for CI, budget or a paused server. Tasks
not started stay `todo`. A new `orch run` counts from zero.

Done when: these tests pass and were seen failing first —
in `internal/engine/cap_test.go`: cap 3 lets three through and blocks the fourth;
nothing starts after it; a red CI and a conflict after it reopen nothing; a running agent
finishes; the run ends `stuck` with the detail while a PR is pending and while every
provider is capped; cap 0 never stops.

Verify: `go test ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: A new way for the run loop to end.
- **Dependencies**: F29.3.T2
- **Files**:
  - `internal/engine/handover.go`
  - `internal/engine/cap_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/runner.go`
  - `internal/engine/cipoll.go`
  - `internal/engine/semantic.go`
  - `docs/CONFIG.md`

## F29.4 — Package: retries and red pull requests

### F29.4.T1 — `retry.timeout` is read

As in *Config keys*. `DecideRetry` lets a timeout through only when
`retry.timeout.max_attempts` is written (`engine/retry.go:82`). The one longer attempt of
an agent still working stays and comes first. A small route hands over instead
(F29.3.T2). Replace the `timeout` row of `docs/CONFIG.md`.

Done when: these tests pass and were seen failing first —
in `internal/engine/retry_test.go`: unwritten is as today; 1 gives no retry; 3 gives two,
with the backoff; 0 gives none.

Verify: `go test ./internal/engine`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A small change in a pure function.
- **Dependencies**: F29.3.T3
- **Files**:
  - `internal/engine/retry.go`
  - `internal/engine/retry_test.go`
  - `docs/CONFIG.md`

### F29.4.T2 — `retry.ci_failed` is read, and a red PR never holds the run

The CI limit is `retry.ci_failed.max_attempts` when written, 0 included, else
`maxRetries()` (`engine/cipoll.go:329`), where `vcs.ci_max_retries: 0` keeps meaning 1.
So the poller needs the written value apart from `MaxRetries`, as a `*int`. A task is
blocked when `row.CIAttempts >= limit`. `backoff_seconds` delays the dispatch.

When a task cannot go back to its agent, in `ciFailed` and in the two conflict paths
(`engine/cipoll.go:612`, `:743`, `:828` and `requeueOnPR`): with no route or worktree mode
off, block at once; when rebuilding the worktree or reopening the task fails, try again
on the next polls and block the third time. The reason is
`CI failed and the task could not be sent back: <why>` (for a conflict,
`conflictBlockReason` and `<why>`). Replace the `ci_failed` row of `docs/CONFIG.md`.

Done when: these tests pass and were seen failing first —
in `internal/engine/cipoll_test.go`: each cause blocks, and the run ends; two failures
then a success sends it back; `ci_failed` 0, 2 and unwritten; `ci_max_retries: 0` is
still one; the backoff.

Verify: `go test ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: The poller has several exits and each must end somewhere.
- **Dependencies**: F29.4.T1
- **Files**:
  - `internal/engine/cipoll.go`
  - `internal/engine/cipoll_test.go`
  - `internal/engine/fromproject.go`
  - `docs/CONFIG.md`

### F29.4.T3 — A small task with a red CI is handed over

For a task whose current route is small, when `row.CIAttempts >= limit` and the limit is
above 0: hand over with cause `ci` (F29.3.T2, cap included) and send the CI logs to the
target on the same PR, instead of blocking. With limit 0 nothing is sent back, so it
blocks. The event carries `ci_attempts` (the row's value before the dispatch) and
`pr_url`. From then on the task's cap is `limit + h.CIAttempts` when the hand-over's
cause is `ci` and `row.PRURL == h.PRURL`; else `limit`.

It blocks when `row.CIAttempts >= cap`, so the target gets exactly `limit` dispatches. A
person's reset to `todo` clears the PR and its count (`#255`); the new PR has another
URL, so the old allowance does not add to it. A conflicting PR is not a cause: it keeps
the current route.

Done when: these tests pass and were seen failing first —
in `internal/engine/cipoll_test.go`: a small task's last red CI dispatches the target
with the logs; the target gets exactly `limit` dispatches, then blocks; after a restart
the cap is the same; after a reset and a new PR the cap is `limit`; limit 0 blocks; a
normal task blocks as before.

Verify: `go test ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 2h
- **Reason**: Joins the poller and the hand-over.
- **Dependencies**: F29.4.T2
- **Files**:
  - `internal/engine/cipoll.go`
  - `internal/engine/cipoll_test.go`
  - `internal/engine/handover.go`
  - `docs/CONFIG.md`

## F29.5 — Package: loops

### F29.5.T1 — pi's tool calls are read

In `providers/activity.go`, add pi's events, as in
`providers/testdata/pi/0.73.1/success.jsonl`: `session` starts an attempt
(`StepStart`), `tool_execution_start` is a tool step (`toolName`, and the target from
`args`), `tool_execution_end` with `isError` true is an error step. Check that no other
CLI's log has these types.

Done when: these tests pass and were seen failing first —
in `internal/providers/activity_test.go`: the capture gives `read`, `write` and `bash`
with their targets, and the failed read gives an error.

Verify: `go test ./internal/providers`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Three cases beside four CLIs' like them, with a real capture.
- **Dependencies**:
- **Files**:
  - `internal/providers/activity.go`
  - `internal/providers/activity_test.go`

### F29.5.T2 — A loop is the same call with no change in the worktree

For every provider: five equal calls with no change in the attempt's worktree between
them. Two parts.

**The files.** At each watch tick, sample the worktree (`walkFiles`,
`engine/liveness.go:105`: size, count, newest time); when it changed since the last tick,
remember the log's size, and from then on count calls only after that offset (`readTail`
already takes a `from`, `engine/watch.go:347`). Vague calls stay as they are. `loopEnded`
follows the same rule: a change ends a loop. An edit through the shell counts, because
the files are what is looked at. Tests that write caches or reports change the worktree,
so their runs are not a loop: say so in `docs/CONFIG.md`.

**Calls that only look equal.** Two different calls must not share a target, since five
of them now cut an agent. F29.5.T1 gave pi two rules in `providers/activity.go`: a search
reads `pattern in path`, and a read past the start reads `path:offset`. Apply both to
every CLI whose log orch reads and a small route can use: claude, opencode, codex and
muse (today claude's `Grep` takes `path` before `pattern`, and its paged reads of one
file share a target). A CLI that reads and searches only through shell commands needs no
change: say it in the test. Each rule is tested with that CLI's capture under
`providers/testdata/`; where no capture has such a call, use a line in the capture's
shape and write in `testdata/README.md` which capture is missing. No AI CLI is run for
it.

Done when: these tests pass and were seen failing first —
in `internal/providers/activity_test.go`: for each of those CLIs, two searches of one
path with other patterns differ, and so do two pages of one file;
in `internal/engine/watch_test.go`: five equal calls with nothing changed is a loop, with
pi's log too; five pages of a file and five searches are none; `test, edit, test, edit,
...` is none, with the edit made by a tool and by `sed` in a shell command; a change ends
a loop; calls from before the change are not counted.

Verify: `go test ./internal/providers ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: The rule that decides what gets cut.
- **Dependencies**: F29.5.T1, F29.4.T3
- **Files**:
  - `internal/providers/activity.go`
  - `internal/providers/activity_test.go`
  - `internal/providers/testdata/README.md`
  - `internal/engine/watch.go`
  - `internal/engine/watch_test.go`
  - `docs/CONFIG.md`

## F29.6 — Package: cut a stuck agent

### F29.6.T1 — The stuck agent of a small task is cut and handed over

New file `engine/cut.go`. When the watch finds an attempt of a small route stalled (not
waiting: the liveness check stays) or looping (not vague), and `cut_stuck_small` and
`watch.enabled` are on, it leaves a marker for that process (`cutting[pid]`: cause, last
call, time) and ends it (`Spawned.terminate`, `engine/steer.go:173`). No probe here:
`supervise` probes after any failure (F29.2.T3). An exited agent whose work is being
verified is never cut.

`finish` reads the marker. First that applies:

1. The operator asked to stop it: as today.
2. The task reads `done`: the agent finished, and its work takes the usual road.
3. The agent called `orch_block`: the task stays blocked with the agent's reason. Read
   this from the database, since a killed process is not a success.
4. `server_down`: F29.2.T3, no hand-over.
5. Else the attempt failed, class `stuck`, reason `cut by orch: silent for <d>` or `cut
   by orch: repeating <call>`: hand over with cause `stalled` or `looping`, `after_s` and
   `doing`, keeping the worktree. The cap applies. `HandedOver` is sent, not
   `AgentStuck`. With no target, at the cap, or when `escalate` cannot be written, block
   the task and say why.

A normal route is only reported, as today. orch dying between the kill and the event
leaves a task `in-progress` that the next run reconciles, on its small route: one more
cut, then the hand-over. Say in the `watch` section of `docs/CONFIG.md` when an agent is
now stopped.

Done when: these tests pass and were seen failing first —
in `internal/engine/cut_test.go`: silent and looping small agents are cut and handed
over, and the target finds their files; a waiting one, a vague loop, an agent editing
through the shell, a normal route and `cut_stuck_small: false` are not cut; each step of
the order above; no target and a failed event write block.

Verify: `go test ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Ends processes from the loop, with several races.
- **Dependencies**: F29.5.T2
- **Files**:
  - `internal/engine/cut.go`
  - `internal/engine/cut_test.go`
  - `internal/engine/watch.go`
  - `internal/engine/reaper.go`
  - `internal/engine/scheduler.go`
  - `docs/CONFIG.md`

## F29.7 — Package: wait

### F29.7.T1 — `orch wait`

As in *`orch wait`*. The decision is a pure function in `project/wait.go` over
`ReadRun` and `ReadAttention` (`project/runstate.go`, `attention.go`); the command in
`cli/wait.go` reads, sleeps and exits (`withSilentExitCode`, `cli/root.go`). Ctrl-C
exits 130. It reads `tasks.json` again at each turn. Add its row to `docs/CLI.md` and,
in the orch skill (`skills/orch/SKILL.md`), one paragraph on using it to supervise a run.

Done when: these tests pass and were seen failing first —
in `internal/project/wait_test.go`: each exit code; `budget_wait` alone does not wake;
`--since`, and an old blocked task with and without it; attention before the end; the
grace for a run that appears;
in a testscript of `internal/cli`: a finished project exits 0 and a blocked one 3, and
`--json` has the four keys.

Verify: `go test ./internal/project ./internal/cli ./internal/skills`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A read loop over two functions that exist.
- **Dependencies**:
- **Files**:
  - `internal/project/wait.go`
  - `internal/project/wait_test.go`
  - `internal/cli/wait.go`
  - `internal/cli/wait_test.go`
  - `internal/cli/root.go`
  - `internal/skills/orch/SKILL.md`
  - `docs/CLI.md`

## F29.8 — Package: the IDE shows it

### F29.8.T1 — A paused server needs attention: orch and the web dashboard

The reason `server_down` of *Attention*. `AttentionReader` (`project/attention.go:217`)
gains `ServerEvents(ctx) ([]Event, error)`: the project's `route_paused` and
`route_resumed` rows, oldest first. Implement it in `state/sprint.go` and in
`newestEvents` (`dashboard/nowroutes.go:222`).

| Web key | en | es | pt |
|---|---|---|---|
| `now.server_down` | Model server not available: {detail} | Servidor del modelo no disponible: {detail} | Servidor do modelo indisponível: {detail} |

Done when: these tests pass and were seen failing first —
in `internal/project/attention_test.go`: one item for a server with two routes and two
waiting tasks; a later resume, a dead run or a pause from before the run gives none; in
`web/src/pages/NowPage.test.tsx`: the words and the order.

Verify: `make web && go test ./internal/project ./internal/state ./internal/dashboard`,
`cd web && pnpm test && pnpm exec tsc -b`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: One reason, from the query to the web page.
- **Dependencies**: F29.1.T1
- **Files**:
  - `internal/project/attention.go`
  - `internal/project/attention_test.go`
  - `internal/state/sprint.go`
  - `internal/dashboard/nowroutes.go`
  - `web/src/hooks/useNow.ts`
  - `web/src/pages/NowPage.tsx`
  - `web/src/pages/NowPage.test.tsx`
  - `web/src/i18n/en.ts`
  - `web/src/i18n/es.ts`
  - `web/src/i18n/pt.ts`

### F29.8.T2 — A paused server needs attention: the desktop app

*Main entry.* The reason in the app's lists, its system notice and Home. `home.ts` has
its own map of kinds (`AttentionKind` and `REASON`, `home.ts:68`) and `shell/Home.tsx` an
icon and a text per kind (`:350`, `:363`).

| Key | en | es | pt |
|---|---|---|---|
| `agentsPanel.attention.reason.server_down` | Model server not available | Servidor del modelo no disponible | Servidor do modelo indisponível |
| `home.attention.server_down` | model server not available | servidor del modelo no disponible | servidor do modelo indisponível |
| system notice (`desktop/notices.go`) | %s waits: its model server is not available | %s espera: el servidor de su modelo no está disponible | %s está esperando: o servidor do modelo não está disponível |

Done when: these tests pass and were seen failing first —
in `desktop/notices_test.go`, `desktop/frontend/src/attention.test.ts` and
`home.test.ts`: the words, the kind and the order.

Verify: `make web`, `cd desktop && CGO_ENABLED=0 go test -tags purego ./...`,
`cd desktop/frontend && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: The same reason through the lists of the app.
- **Dependencies**: F29.8.T1
- **Files**:
  - `desktop/notices.go`
  - `desktop/notices_test.go`
  - `desktop/frontend/src/api.ts`
  - `desktop/frontend/src/attention.ts`
  - `desktop/frontend/src/attention.test.ts`
  - `desktop/frontend/src/home.ts`
  - `desktop/frontend/src/home.test.ts`
  - `desktop/frontend/src/shell/Home.tsx`
  - `desktop/frontend/src/i18n/parts/home.ts`
  - `desktop/frontend/src/i18n/parts/agentsPanel.ts`

### F29.8.T3 — The dashboard says who has the task now

The `handover` object of *Dashboard API*, from `project.CurrentHandover`, in the task
payload (`dashboard/view.go`) and in `working[]` (`dashboard/nowroutes.go:141`, which
today sends only the `model` of `tasks.json`). One read of events for the whole list,
not one per task. Add the type to the desktop's `api.ts`.

Done when: these tests pass and were seen failing first —
in `internal/dashboard/nowroutes_test.go` and `readroutes_test.go`: present after an
`escalate`, absent without one and after the model is edited.

Verify: `make web && go test ./internal/dashboard`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One optional field from a function that exists.
- **Dependencies**: F29.3.T1, F29.8.T2
- **Files**:
  - `internal/dashboard/view.go`
  - `internal/dashboard/readroutes_test.go`
  - `internal/dashboard/nowroutes.go`
  - `internal/dashboard/nowroutes_test.go`
  - `desktop/frontend/src/api.ts`

### F29.8.T4 — The model each task has, on screen

*Main entry.* Where the IDE prints a task's model (`shell/TaskPage.tsx:359` and `:409`,
`shell/Tasks.tsx:301` and `:383`, `shell/Main.tsx:169`) and on Home's working agents, show the current route:
`handover.to` when there is one, with a small mark. The task page adds one line. A pure
`src/handover.ts` chooses the text. A server with an older orch sends no `handover` and
the screens are as today.

| Key | en | es | pt |
|---|---|---|---|
| `tasks.handover.mark` | Handed over | Traspasada | Repassada |
| `tasks.handover.line` | From {from}: {why}, after {time} | De {from}: {why}, a los {time} | De {from}: {why}, após {time} |
| `tasks.handover.line_untimed` (no usable `after_s`) | From {from}: {why} | De {from}: {why} | De {from}: {why} |
| `tasks.handover.why.verify` | checks kept failing | las comprobaciones siguieron fallando | as verificações continuaram falhando |
| `tasks.handover.why.failed` | the agent kept failing | el agente siguió fallando | o agente continuou falhando |
| `tasks.handover.why.timeout` | it ran out of time | se le acabó el tiempo | o tempo acabou |
| `tasks.handover.why.stalled` | cut while silent | cortada por silencio | cortada por silêncio |
| `tasks.handover.why.looping` | cut while repeating itself | cortada en bucle | cortada em loop |
| `tasks.handover.why.ci` | CI kept failing | la CI siguió fallando | a CI continuou falhando |
| `tasks.handover.why.other` | it could not do it | no pudo con ella | não conseguiu fazê-la |

Done when: these tests pass and were seen failing first —
in `src/handover.test.ts`: none, each cause, an unknown one; in
`src/shell/TaskPage.handover.test.tsx`: the model and the line.

Verify: `cd desktop/frontend && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One value in five places.
- **Dependencies**: F29.8.T3
- **Files**:
  - `desktop/frontend/src/handover.ts`
  - `desktop/frontend/src/handover.test.ts`
  - `desktop/frontend/src/shell/TaskPage.tsx`
  - `desktop/frontend/src/shell/TaskPage.handover.test.tsx`
  - `desktop/frontend/src/shell/Tasks.tsx`
  - `desktop/frontend/src/shell/Main.tsx`
  - `desktop/frontend/src/shell/Home.tsx`
  - `desktop/frontend/src/home.ts`
  - `desktop/frontend/src/i18n/parts/tasks.ts`

### F29.8.T5 — What happened while you were away, the count

A pure `src/away.ts`: `away(events, tasks, since)` over the rows of
`/api/events?limit=1000` and the tasks of `/api/tasks`, only rows after `since`, each
task once:

- Finished: the task's status is `done` now, and after `since` it has one of
  `success`, `ci_success`, `ci_no_checks`, `pr_merged`, `pr_auto_merged`, `queue_merged`,
  `merged_locally` or `salvage_accepted`;
- Handed over: an `escalate` with a `cause` other than `attempt`;
- Blocked: the task's status is `blocked` now and it has any row after `since`;
- Paused and resumed: `route_paused` and `route_resumed`, per server;
- Cap and run end: `handover_capped`, `run_ended`.

It says when the 1000 rows do not reach back to `since`. `src/lastSeen.ts` keeps, per
project base, the last time the window was visible (`localStorage`, written every 30 s),
and gives `since` when the gap is 10 minutes or more, also across a restart of the app. A
project seen for the first time gives nothing.

Done when: these tests pass and were seen failing first —
in `src/away.test.ts` and `src/lastSeen.test.ts`: each kind and each finishing type, a
`success` of a task still waiting on CI, a blocked status, rows before `since`, a
repeated task, a truncated read; 9 and 10 minutes, first time, unreadable storage.

Verify: `cd desktop/frontend && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Two pure modules.
- **Dependencies**: F29.1.T1
- **Files**:
  - `desktop/frontend/src/away.ts`
  - `desktop/frontend/src/away.test.ts`
  - `desktop/frontend/src/lastSeen.ts`
  - `desktop/frontend/src/lastSeen.test.ts`

### F29.8.T6 — The "While you were away" card

*Main entry.* `shell/Away.tsx` reads, once when `lastSeen` says the person was away,
`<base>/api/events?limit=1000` and `<base>/api/tasks` of each project Home lists. At the
top of Home, one card when some project has something to say: per
project, a line per kind with its tasks, each opening the task (`onOpenTask`), up to
five and then "+N". *Dismiss* removes it until the next absence. Not there when nothing
happened. Update `desktop/README.md`: this card, the new mark and the paused server.

| Key | en | es | pt |
|---|---|---|---|
| `home.away.title` | While you were away | Mientras no estabas | Enquanto você estava fora |
| `home.away.done` | Finished: {count} | Terminadas: {count} | Concluídas: {count} |
| `home.away.handed` | Handed over: | Traspasadas: | Repassadas: |
| `home.away.blocked` | Blocked: | Bloqueadas: | Bloqueadas: |
| `home.away.paused` | Model server not available: {server} | Servidor del modelo no disponible: {server} | Servidor do modelo indisponível: {server} |
| `home.away.resumed` | Model server was not available for a while: {server} | El servidor del modelo estuvo un rato no disponible: {server} | O servidor do modelo ficou um tempo indisponível: {server} |
| `home.away.capped` | The run stopped at the hand-over cap | La ejecución paró en el tope de traspasos | A execução parou no limite de repasses |
| `home.away.run` | The run ended: {reason} | La ejecución terminó: {reason} | A execução terminou: {reason} |
| `home.away.partial` | Older events are not counted | Los eventos anteriores no se cuentan | Os eventos anteriores não são contados |
| `home.away.dismiss` | Dismiss | Descartar | Dispensar |

Done when: these tests pass and were seen failing first —
in `src/shell/Away.test.tsx`: two projects, a press opens the task, "+2" with seven,
dismiss, nothing when empty.

Verify: `cd desktop/frontend && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One card over two modules.
- **Dependencies**: F29.8.T4, F29.8.T5
- **Files**:
  - `desktop/frontend/src/shell/Away.tsx`
  - `desktop/frontend/src/shell/Away.test.tsx`
  - `desktop/frontend/src/shell/Home.tsx`
  - `desktop/frontend/src/i18n/parts/home.ts`
  - `desktop/README.md`

### F29.8.T7 — The words of a hand-over and a stopped server where a task is told

The web page of a task, the receipt and the published page have no words for what F29
adds. Add them; no event and no field changes.

In `web/src/pages/TaskPage.tsx`, an `escalate`, a `route_paused`, a `route_resumed` and a
`handover_capped` of the task have their own words in its history. An `escalate` with no
`cause`, with `attempt` or with an unknown one reads `task.ev.escalate`; the others read
`task.ev.escalate_<cause>`. The line under the words: `from_route → route` for `escalate`
and `handover_capped`, the `server` for the two of a route. A raw `reason` code (`down`,
`key`, `failing`) is never shown.

| Web key | en | es | pt |
|---|---|---|---|
| `task.ev.escalate` | moved the task to another model | pasó la tarea a otro modelo | passou a tarefa para outro modelo |
| `task.ev.escalate_verify` | handed the task over: its checks kept failing | traspasó la tarea: sus controles siguieron fallando | repassou a tarefa: as verificações continuaram falhando |
| `task.ev.escalate_failed` | handed the task over: it kept failing | traspasó la tarea: siguió fallando | repassou a tarefa: continuou falhando |
| `task.ev.escalate_timeout` | handed the task over: it ran out of time | traspasó la tarea: se quedó sin tiempo | repassou a tarefa: o tempo acabou |
| `task.ev.escalate_stalled` | handed the task over: its agent went silent | traspasó la tarea: su agente dejó de responder | repassou a tarefa: o agente parou de responder |
| `task.ev.escalate_looping` | handed the task over: its agent repeated the same call | traspasó la tarea: su agente repetía la misma llamada | repassou a tarefa: o agente repetia a mesma chamada |
| `task.ev.escalate_ci` | handed the task over: CI kept failing | traspasó la tarea: la CI siguió fallando | repassou a tarefa: a CI continuou falhando |
| `task.ev.route_paused` | says the model server is not available; its tasks wait | avisa que el servidor del modelo no está disponible; sus tareas esperan | avisa que o servidor do modelo não está disponível; as tarefas esperam |
| `task.ev.route_resumed` | resumed the tasks of the model server | retomó las tareas del servidor del modelo | retomou as tarefas do servidor do modelo |
| `task.ev.handover_capped` | reached the cap of hand-overs; blocked the task | llegó al tope de traspasos; bloqueó la tarea | chegou ao limite de repasses; bloqueou a tarefa |

In `internal/receipt/summary.go` and in `internal/publish/snapshot/translate.go`, the
classes `server_down` and `stuck`. The published page is read by a client: it names no
server, no route and no model.

| Where | en | es | pt |
|---|---|---|---|
| receipt, `class.server_down` | its model server was not available | el servidor de su modelo no estaba disponible | o servidor do modelo não estava disponível |
| receipt, `class.stuck` | its agent was stuck and was stopped | su agente quedó trabado y se lo detuvo | o agente travou e foi interrompido |
| snapshot, `FailureServerDown` | The AI model was not available. | El modelo de IA no estaba disponible. | O modelo de IA não estava disponível. |
| snapshot, `FailureStuck` | The agent stopped making progress and was stopped. | El agente dejó de avanzar y se lo detuvo. | O agente parou de avançar e foi interrompido. |

Done when: these tests pass and were seen failing first —
in `web/src/pages/TaskPage.test.tsx`: each cause, an `escalate` written before F29, an
unknown cause, a paused route that shows its server and not `down`; in
`internal/receipt/summary_test.go` and `internal/publish/snapshot/translate_test.go`:
both classes in the three languages, and that every failure class of `providers` has
words in both tables.

Verify: `go test ./internal/receipt ./internal/publish/...`,
`cd web && pnpm test && pnpm exec tsc -b`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Words in three places that already have a table each.
- **Dependencies**: F29.1.T1, F29.8.T1
- **Files**:
  - `web/src/pages/TaskPage.tsx`
  - `web/src/pages/TaskPage.test.tsx`
  - `web/src/i18n/en.ts`
  - `web/src/i18n/es.ts`
  - `web/src/i18n/pt.ts`
  - `internal/receipt/summary.go`
  - `internal/receipt/summary_test.go`
  - `internal/publish/snapshot/translate.go`
  - `internal/publish/snapshot/translate_test.go`

## F29.9 — Package: the manuals

### F29.9.T1 — The three manuals explain failures and supervision

In `docs/MANUAL.en.md`, `docs/MANUAL.es.md` and `docs/MANUAL.pt.md`, the same content
after the paragraph on small tasks: the paused server, the hand-over and its cap, the
cut, how to send a task back to its route, and `orch wait`. The source is
`docs/CONFIG.md` and `docs/CLI.md`; add no fact that is not there.

There is nothing to test: it is text. Done when the three files have the same section.

Verify: `rg -c "orch wait" docs/MANUAL.en.md docs/MANUAL.es.md docs/MANUAL.pt.md` names
the three files.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One section in three languages from text that exists.
- **Dependencies**: F29.6.T1, F29.7.T1
- **Files**:
  - `docs/MANUAL.en.md`
  - `docs/MANUAL.es.md`
  - `docs/MANUAL.pt.md`

## Manual check

For the maintainer, on a Mac, in a packaged build, with a small `pi` route on a local
server. Agents do not open the app. Steps 2 to 5 spend the model's time, and 3 to 5 also
paid tokens.

1. A project with no small route: a run and every screen are as before.
2. Stop the model server and start a run. No task is dispatched on that route, none
   fails, and one notification arrives. The IDE says the server is down; `orch wait`
   exits 3. Start the server: within 30 s the tasks dispatch with attempt 1.
3. Give a small task a check it cannot pass. After the second try it goes to the other
   route; the task page shows the model it has and why. Stop the run, start it again,
   and see that it stays there. `orch task edit --id <id> --model <small route>` sends
   it back.
4. With `watch.stall_after_s: 60`, ask a small task to run `sleep 600`. It is cut and
   handed over, and the message says after how long.
5. With `supervision.max_handovers: 1`, repeat step 3 with two tasks. The second is
   blocked and the run ends `stuck`.
6. Leave the app closed for 15 minutes during a run. Home says what happened. Read it in
   Spanish and in Portuguese.
7. Open a project on a server with an older orch: tasks show their model as before.
