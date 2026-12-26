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
   `orch run` sends the task back to the model that could not do it.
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
address behaves as today, except: the loop rule (it warns less), `retry.timeout` and
`retry.ci_failed` when written, a red PR that now blocks instead of holding the run, and
an escalation that is now remembered. No database migration.

**Out of this phase.** Personal hooks (stage 3). Moving a paused route to another server
(D2 says wait). Sending a badly written task back to the planner, and checking a task
before each dispatch: proposals of the discussion, with no decision. A pause kept in the
database: a new run probes again and finds out. An MCP tool for waiting:
`orch_run_status` exists and an agent can run the command. A hand-over for agents that
ask a question or block themselves: that is a person's turn, not a failure.

## Decisions for the owner

The tasks are written on the recommendations.

| # | Question | Recommendation | Why | With the other answer |
|---|---|---|---|---|
| 1 | Cap of hand-overs per run | 3 (`supervision.max_handovers`; 0 is no cap) | If nearly every small task fails, the plan or the model is wrong | Another default: one number in F29.1.T2 |
| 2 | At the cap, stop the run or only that task? | Stop: block the task, start no more, let running agents finish | "Stops and notifies"; the next hand-overs would spend the paid model | Only block: F29.3.T3 loses the run stop |
| 3 | A stuck agent on a normal Claude or Codex task | Only notify, as today | These models do think for a long time; a cut wastes paid work | F29.6.T1 drops the size condition |
| 4 | Where the hand-over goes, and with no Sonnet or Codex route | The route's `escalation_model`, else `supervision.handover_to`, else any normal Claude Sonnet route, then Codex. With none: block and say what to set | Works with no config, ties nobody | Explicit only: F29.3.T2 drops the last step |
| 5 | Tries of a small model before the hand-over | 2 (`supervision.small_attempts`): the first and one with the failure shown. Timeout and cut: at once | One retry is cheap on a local model; a second timeout is hours | 1: no retry |
| 6 | Find a pi route's server from pi's `models.json` | Yes, only `baseUrl` | The address is written in one place; tunnel URLs change | No: every route needs `server:` or gets no pause |
| 7 | Is cutting on by default? | Yes (`supervision.cut_stuck_small: true`), after `watch.stall_after_s` of silence | D3. Risk: one very long answer of a slow remote model looks silent | Off by default: one value |
| 8 | A normal task with `escalation_model` | Same timing as today (third attempt), now remembered | Changing when paid models escalate was not discussed | Also hand over on verify failure: more work in F29.3.T2 |
| 9 | "While you were away" | A card on Home after 10 minutes away, from the events | No server change, works on remote servers | A system notification too: one more task |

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

### Route field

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
  probe). Anything else is a load error that names the route.
- Without it, a `pi` route takes `providers.<provider>.baseUrl` from
  `models.json` in `$PI_CODING_AGENT_DIR` (default `~/.pi/agent`), where `<provider>` is
  `cli_model` up to the first `/`. No other field of that file is read. No file, no such
  provider, no `baseUrl`, or a value with `$`: the route has no server.
- Other backends have a server only when `server` says so.
- **Probe:** `GET <server, without a trailing slash>/models`, 5 s, no credentials. Any
  status below 500 is up (401 and 404 mean something answers). A connection error, a
  timeout or a 5xx is down.
- Wherever orch prints a server, the query string is removed.

### Events

One table, no migration. Three new types, all Go only. An older orch reads them as
unknown rows; it does not write them.

| Type | `task_id` | `extra` |
|---|---|---|
| `route_paused` | the task that found it | `route`, `server`, `reason` |
| `route_resumed` | the same task | `route`, `server`, `waited_s` |
| `handover_capped` | the task not handed over | `from_route`, `route` (the target it would have had, may be empty), `cause`, `count`, `after_s` |

The existing `escalate` is the record of a hand-over. It gains `cause`, `after_s`
(seconds from the dispatch of the attempt), `doing` (the last tool call, bounded, only
for a cut) and `ci_attempts` (only for cause `ci`). `cause` is `verify`, `failed`,
`timeout`, `stalled`, `looping` or `ci`; a row without it is the third-attempt
escalation.

New failure classes of an attempt: `server_down` and `stuck`.

### The current route of a task

`project.CurrentHandover(task model.Task, events []project.Event) (Handover, bool)`,
with `Handover{From, To, Cause, At string; AfterS, CIAttempts int}`, over the task's
events oldest first: the newest `escalate` whose `from_route` equals the task's `model`,
unless a `task_edited` whose `fields` hold `model` came after it.

So the task goes back to its own route when a person changes or re-sets its model
(`orch task edit --id X --model Y`, or `tasks.json` by hand). Everything that picks a
route for a task uses the current one: the ready set, the CI poller, a resumed verify,
and the check for tasks that can never be dispatched (`engine/runner.go:298`). A
`To` that is no longer in the router is chosen again as a new hand-over target; with
none, the task is blocked, never sent back to the small route.

### Notifications

Slack and Discord messages are English, like all of `notify`.

| Method | Text |
|---|---|
| `ServerDown(server, route)` | `:electric_plug: orch: model server <server> is not answering; tasks of route <route> wait for it` |
| `ServerBack(server, waited)` | `:white_check_mark: orch: model server <server> answers again after <waited>` |
| `HandedOver(task, from, to, cause, after)` | `:arrow_right: orch: task <task> goes from <from> to <to>: <why> after <after>` |
| `HandoverCapped(task, count)` | `:octagonal_sign: orch: hand-over cap reached (<count> in this run): task <task> is blocked and the run starts no more tasks` |

Names are in backticks, as in the other messages. `<why>` by cause: `its checks kept
failing`, `it kept failing`, `it ran out of time`, `it went silent`, `it was repeating
the same call`, `its CI kept failing`.

### Attention

New reason `server_down`: an open task whose newest event is `route_paused`, while the
run is live. `since` is the event's time and `detail` the server. Order: `run_died`,
`question`, `server_down`, `blocked`, then as today. An older client shows its generic
"needs attention".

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

Attention is checked before the run's end. `--json` prints one object, where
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
- IDE tasks that touch the main entry run `pnpm build && node scripts/chunk-budget.mjs`
  in `desktop/frontend` and state the delta.
- No new dependency. Never open the app: see the *Manual check*.

**Order.** F29.1 first. The engine tasks share `scheduler.go`, `reaper.go`,
`cipoll.go` and `docs/CONFIG.md`, so their dependencies chain them. In parallel with
that chain: pi activity (F29.5.T1), `orch wait` (F29.7) and most of F29.8. When the
engine chain is busy, a person can take those.

## F29.1 — Package: contracts

### F29.1.T1 — Events, failure classes and their words in the feed

Add the three event types and the four `escalate` fields of *Events* to the closed set
(`state/types.go`), to `state/eventfields.go`, to its copy
`state/testdata/event-fields.json` and to `goOnlyEventTypes`. Add the constants in
`engine/record.go`, the failure classes `FailureServerDown` and `FailureStuck` in
`providers/classify.go`, and severity and icon in `dashboard/events.go` (`route_paused`
warn, `route_resumed` info, `handover_capped` err; icons `ROUTE`, `ROUTE`, `ESC`).

The desktop feed needs an entry for every written type
(`desktop/frontend/src/eventContract.test.ts`), so it goes here. `escalate` picks its
key by `cause`; without one it reads as today.

| Key | en | es | pt |
|---|---|---|---|
| `runfeed.ev.route_paused` | Model server down, waiting | Servidor del modelo caído, esperando | Servidor do modelo fora do ar, aguardando |
| `runfeed.ev.route_resumed` | Model server is back | El servidor del modelo volvió | O servidor do modelo voltou |
| `runfeed.ev.handover_capped` | Hand-over cap reached | Tope de traspasos alcanzado | Limite de repasses atingido |
| `runfeed.ev.escalate_verify` | Handed over: checks kept failing | Traspasada: las comprobaciones siguieron fallando | Repassada: as verificações continuaram falhando |
| `runfeed.ev.escalate_failed` | Handed over: the agent kept failing | Traspasada: el agente siguió fallando | Repassada: o agente continuou falhando |
| `runfeed.ev.escalate_timeout` | Handed over: out of time | Traspasada: se acabó el tiempo | Repassada: o tempo acabou |
| `runfeed.ev.escalate_stalled` | Cut: silent agent, handed over | Cortada: agente en silencio, traspasada | Cortada: agente em silêncio, repassada |
| `runfeed.ev.escalate_looping` | Cut: repeating itself, handed over | Cortada: en bucle, traspasada | Cortada: em loop, repassada |
| `runfeed.ev.escalate_ci` | Handed over: CI kept failing | Traspasada: el CI siguió fallando | Repassada: o CI continuou falhando |

Done when: these tests pass and were seen failing first —
in `internal/state/eventtypes_test.go` and `eventfields_test.go`: the three types are in
the set and the copy matches; in `internal/dashboard/runevents_test.go`: their severity and
line; in `desktop/frontend/src/runFeed.test.ts`: an `escalate` with each cause, one
without, and the three new types; `eventContract.test.ts` passes.

Verify: `go test ./internal/state ./internal/providers ./internal/dashboard` and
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
`small_attempts` below 1 is 1, a `max_handovers` below 0 is 0. Add
`RouteEntry.Server` with the validation of *Route field*. The frozen config goldens in
`internal/config/testdata/` must not move: follow what the Go-only `watch` block does.
Document both in `docs/CONFIG.md`, saying that the behaviour arrives with F29.

Done when: these tests pass and were seen failing first —
in `internal/config/config_test.go`: the defaults with no block, each key read, the two
clamps, no unknown-key warning; in `internal/router/router_test.go`: a URL, `none`, and
errors for `ftp://x`, `http://u:p@x` and `x:8080`.

Verify: `go test ./internal/config ./internal/router ./internal/model`

- **Model**: claude/sonnet
- **Estimate**: 3h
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
in `internal/notify/notify_test.go`: the text of each, each `<why>`, and a task id or
server with a line break is cut to one line.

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

## F29.2 — Package: pause a route whose server is down

### F29.2.T1 — A route's server and its probe

New file `internal/providers/server.go`:
`ServerURL(route model.RouteEntry, piDir string) string` ("" is none) and
`Probe(ctx, client, url string) error` (nil is up), as in *Route field*.

Done when: these tests pass and were seen failing first —
in `internal/providers/server_test.go`, with a temporary `models.json` and an
`httptest` server: `server` wins over `models.json`; `none`; pi without file, provider
or `baseUrl`; a `$` value; another backend with no `server`; 200, 401 and 404 are up,
502 and 530 and a closed port are down; no `Authorization` header is sent.

Verify: `go test ./internal/providers`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Two pure functions with their cases listed.
- **Dependencies**: F29.1.T2
- **Files**:
  - `internal/providers/server.go`
  - `internal/providers/server_test.go`

### F29.2.T2 — The run pauses the route and waits

New file `engine/pause.go`, one state per server URL, in memory.

**Before a dispatch**, beside `providerOff` (`engine/scheduler.go:614`): a route with a
server is probed (a good answer is kept 10 s). Down: the task is not dispatched, no
attempt is used, its lock is released, its defer reason is `server-down:<url>`; on the
first such task, `route_paused` and `ServerDown`.

**While paused**, the server is probed every 15 s off the loop (as `startReverify` does,
`engine/cipoll.go`). Two good answers in a row resume it: `route_resumed`, `ServerBack`,
and the tasks dispatch on the next refill. One bad answer starts the count again. A
server that goes down again within 10 minutes of resuming writes its event but sends no
second `ServerDown`.

**After a failed or timed-out attempt** of such a route, `supervise` probes once, off
the loop. It is `server_down` when the probe fails, or when the error message (not the
whole output) holds `econnrefused`, `connection refused`, `connection error`,
`enotfound` or `fetch failed`. Then: no `handleFailure`, no retry note, no hand-over;
the task goes back in the retry queue with **the same attempt number** and the same
route, as `finishStopped` does (`engine/steer.go`). If the probe was good, wait 15 s;
after the third such outcome of one task in one run, treat it as an ordinary failure.
With the probe failing, the route is paused as
above, and `route_paused` is written after the attempt's outcome. An attempt that exited
well is never reclassified, and the operator's stop wins.

A paused route keeps the run open, as a capped provider does; the others go on. The
30-minute warning names the server. Nothing is stored: after a crash or a new run, the
first probe finds out. Two processes (`--task-locks`) each probe and notify.

Capture what `pi --mode json` prints against a closed port, save it under
`providers/testdata/pi/<version>/server-down.jsonl` with its line in the README, and use
its message in a test. If the agent cannot run pi, say so and write the test with the
markers above.

Done when: these tests pass and were seen failing first —
in `internal/engine/pause_test.go`, with a fake probe and clock: down from the start
dispatches nothing and uses no attempt; two good probes resume; good, bad, good does not;
a failure with the server down queues the same attempt; a marker with the server up
waits and, the third time, counts; every route paused keeps the run open; a route with
no server never probes.

Verify: `go test ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Changes the dispatch gate and the outcome path of the loop.
- **Dependencies**: F29.1.T1, F29.1.T3, F29.2.T1
- **Files**:
  - `internal/engine/pause.go`
  - `internal/engine/pause_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/reaper.go`
  - `internal/engine/runner.go`
  - `internal/engine/fromproject.go`
  - `internal/providers/testdata/README.md`
  - `docs/CONFIG.md`

## F29.3 — Package: the hand-over

### F29.3.T1 — A task remembers its route

Write `project.CurrentHandover` as in *The current route of a task*. In the engine, one
function gives a task's route: the hand-over's `To` without its `EscalationModel`, else
`Routes[task.Model]`; then `routeFor` for failover (`engine/failover.go:63`). Use it in
the four places of gap 3, in `permanentlyStuck` and in the resumed verify. The engine
reads it from the backend at each dispatch (`Events(ctx, taskID, 0)` behind a method of
the record backend), so a second process sees it too. A read that fails skips the
dispatch and retries next tick: it must not fall back to the small model.

With this, today's third-attempt escalation is remembered. That is the only change of
behaviour of this task. Say it in `docs/CONFIG.md` where `escalation_model` is.

Done when: these tests pass and were seen failing first —
in `internal/project/handover_test.go`: none, one, two, another `from_route`, a
`task_edited` with and without `model`; in `internal/engine/route_test.go`: after a
restart, a red CI, a conflict and a task put back to `todo`, the dispatch is on the new
route; after editing the model it is on the edited one; a target gone from the router
never dispatches on the old route.

Verify: `go test ./internal/project ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: One rule that five paths of the engine have to share.
- **Dependencies**: F29.2.T2
- **Files**:
  - `internal/project/handover.go`
  - `internal/project/handover_test.go`
  - `internal/engine/route.go`
  - `internal/engine/route_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/cipoll.go`
  - `internal/engine/resume.go`
  - `internal/engine/runner.go`
  - `internal/engine/record.go`
  - `docs/CONFIG.md`

### F29.3.T2 — A small task its model cannot do is handed over

New file `engine/handover.go`. It applies when the attempt's route is small.

| What happened | Now |
|---|---|
| The local verify failed, attempt number below `small_attempts` | Sent back to the same route, as today |
| The local verify failed, at or past `small_attempts` | Hand-over, cause `verify`, keeping the worktree and the feedback file |
| `transient`, `parser`, `other`, `version_drift` with no fallback model, below `small_attempts` | Retried on the same route |
| The same, at or past it | Hand-over, cause `failed` |
| Timeout | Hand-over at once, cause `timeout`; no longer attempt |
| `rate_limit` | As today (failover) |
| `permission`, `budget`, id spoof, blocked by the agent or by the guard, stopped by the operator, `server_down` | As today, no hand-over |

`verify.max_attempts` and `retry.<class>.max_attempts` still lower the number when they
are lower. `retry.go` gets no new escalation: for a small route the attempt-3 case never
runs.

**Target**, first that applies: the route's `escalation_model`; the keys of
`supervision.handover_to`; then the router's keys, sorted, with backend `claude` and a
`cli_model` holding `sonnet`, then backend `codex`. A small route is never a target.
Among the candidates of a list, take the first whose provider is neither turned off nor
over budget; when all are, take the first and let the usual gates wait. No candidate:
block with `<reason>; no route to hand it to: set escalation_model on the route or
supervision.handover_to`. A target without login fails as `permission` and blocks, as
today.

**Order of writes:** `escalate` first, then the status, then the queue. A crash before
the event means one more small attempt; after it, the route is kept. Reset the task's
verify send-backs and timeout scale, and give the target its own attempts: `DecideRetry`
counts from the hand-over, while the recorded attempt number goes on. One hand-over per
task: the target's `escalation_model` is not used. Send `HandedOver`.

Done when: these tests pass and were seen failing first —
in `internal/engine/handover_test.go`: each row of the table; the order of the target,
including a provider turned off and one with no budget; no candidate blocks with the
message; the target gets its retries; a task of a normal route behaves as before.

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
  - `docs/CONFIG.md`

### F29.3.T3 — The cap stops the run

Count in memory the hand-overs from small routes of this `orch run`; the third-attempt
escalation of a normal route does not count. When the next one would pass
`max_handovers`: write `handover_capped`, send `HandoverCapped`, block the task with
`hand-over cap reached (<n> in this run)`, and start nothing more, neither ready tasks
nor queued retries. Running agents finish and are recorded. With nothing in flight the
run ends `stuck`, detail `hand-over cap reached (<n> in this run)`, exit 1, without
waiting for CI. Tasks not started stay `todo`. A new `orch run` counts from zero.

Done when: these tests pass and were seen failing first —
in `internal/engine/handover_test.go`: cap 3 lets three through and blocks the fourth;
nothing starts after it; a running agent finishes; the run ends `stuck` with the detail;
cap 0 never stops.

Verify: `go test ./internal/engine`

- **Model**: claude/opus
- **Estimate**: 2h
- **Reason**: A new way for the run loop to end.
- **Dependencies**: F29.3.T2
- **Files**:
  - `internal/engine/handover.go`
  - `internal/engine/handover_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/runner.go`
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

The CI cap is `retry.ci_failed.max_attempts` when written, else `vcs.ci_max_retries`;
`backoff_seconds` delays the dispatch.

When a task cannot go back to its agent, in `ciFailed` and in the two conflict paths
(`engine/cipoll.go:612`, `:743`, `:828` and `requeueOnPR`): with no route or worktree mode
off, block at once; when rebuilding the worktree or reopening the task fails, try again
on the next polls and block the third time. The reason is
`CI failed and the task could not be sent back: <why>` (for a conflict,
`conflictBlockReason` and `<why>`). Replace the `ci_failed` row of `docs/CONFIG.md`.

Done when: these tests pass and were seen failing first —
in `internal/engine/cipoll_test.go`: each cause blocks, and the run ends; two failures
then a success sends it back; `ci_failed` 0, 2 and unwritten; the backoff.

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

For a task whose current route is small, when the CI cap is reached: hand over with
cause `ci` (F29.3.T2, cap included) and send the CI logs to the target on the same PR,
instead of blocking. The event carries `ci_attempts`, and that task's cap becomes the
configured one plus `ci_attempts`, so the target gets as many tries. A conflicting PR
is not a cause: it keeps the current route.

Done when: these tests pass and were seen failing first —
in `internal/engine/cipoll_test.go`: a small task's last red CI dispatches the target
with the logs; a second exhaustion blocks; after a restart the cap is still right; a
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

### F29.5.T2 — A loop is the same call with no file changed between

In `engine/watch.go`: count a call only since the last call that writes
(`toolCall.writes`, `watch.go:268`) within the last 20. Five or more is a loop. So
`test, edit, test, edit, test` is none, and `test, read, test, read, ...` is one. The
loop is over on a write, or as today. Vague calls stay as they are. A file changed by a
shell command is not seen: say so in `docs/CONFIG.md`.

Done when: these tests pass and were seen failing first —
in `internal/engine/watch_test.go`: the two sequences above, with pi's log too; a write
ends a loop; an attempt that writes between five test runs is not reported.

Verify: `go test ./internal/engine`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A change in two pure functions.
- **Dependencies**: F29.5.T1, F29.4.T3
- **Files**:
  - `internal/engine/watch.go`
  - `internal/engine/watch_test.go`
  - `docs/CONFIG.md`

## F29.6 — Package: cut a stuck agent

### F29.6.T1 — The stuck agent of a small task is cut and handed over

New file `engine/cut.go`. When the watch finds an attempt of a small route stalled (not
waiting: the liveness check stays) or looping (not vague), and `cut_stuck_small` and
`watch.enabled` are on:

- Server paused or its probe failing: end the process group, and the attempt is
  `server_down` (F29.2.T2), with no hand-over.
- Else end it (`Spawned.terminate`, `engine/steer.go`), record the attempt as failed,
  class `stuck`, reason `cut by orch: silent for <d>` or `cut by orch: repeating
  <call>`, and hand over with cause `stalled` or `looping`, `after_s` and `doing`. The
  cap applies. `HandedOver` is sent, not `AgentStuck`.
- With no target or at the cap, it is still cut, and the task blocked.

The operator's stop wins over a cut. A task the agent already marked done stays done.
An exited agent whose work is being verified is never cut. A normal route is only
reported, as today. orch dying between the kill and the event leaves a task
`in-progress` that the next run reconciles, on its small route: one more cut, then the
hand-over.

Say in the `watch` section of `docs/CONFIG.md` when an agent is now stopped.

Done when: these tests pass and were seen failing first —
in `internal/engine/cut_test.go`: silent and looping small agents are cut and handed
over; a waiting one, a vague loop, a normal route and `cut_stuck_small: false` are not;
server down gives `server_down`; the operator's stop wins; no target blocks.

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
`--since`; attention before the end; the grace for a run that appears;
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

### F29.8.T1 — A paused server needs attention

The reason `server_down` of *Attention*, in `project/attention.go`, and its words in the
web dashboard and the desktop app (list, button and system notice).

| Key | en | es | pt |
|---|---|---|---|
| `agentsPanel.attention.reason.server_down` | Model server down | Servidor del modelo caído | Servidor do modelo fora do ar |
| system notice (`desktop/notices.go`) | %s waits: its model server is down | %s espera: el servidor de su modelo está caído | %s está esperando: o servidor do modelo está fora do ar |

Done when: these tests pass and were seen failing first —
in `internal/project/attention_test.go`: a live run with the event gives the item, a
dead run or a later `route_resumed` does not; in `desktop/notices_test.go`,
`desktop/frontend/src/attention.test.ts` and `web/src/pages/NowPage.test.tsx`: the words
and the order.

Verify: `go test ./internal/project`, `cd desktop && go test ./...`,
`cd desktop/frontend && pnpm typecheck && pnpm test`, `cd web && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: One reason through four places that list reasons.
- **Dependencies**: F29.1.T1
- **Files**:
  - `internal/project/attention.go`
  - `internal/project/attention_test.go`
  - `web/src/hooks/useNow.ts`
  - `web/src/pages/NowPage.tsx`
  - `web/src/pages/NowPage.test.tsx`
  - `web/src/i18n/en.ts`
  - `web/src/i18n/es.ts`
  - `web/src/i18n/pt.ts`
  - `desktop/notices.go`
  - `desktop/notices_test.go`
  - `desktop/frontend/src/api.ts`
  - `desktop/frontend/src/attention.ts`
  - `desktop/frontend/src/attention.test.ts`
  - `desktop/frontend/src/i18n/parts/agentsPanel.ts`

### F29.8.T2 — The dashboard says who has the task now

The `handover` object of *Dashboard API*, from `project.CurrentHandover`, in the task
payload (`dashboard/view.go`) and in `working[]` (`dashboard/nowroutes.go:141`, which
today sends only the `model` of `tasks.json`). One read of events for the whole list,
not one per task. Add the type to the desktop's `api.ts`.

Done when: these tests pass and were seen failing first —
in `internal/dashboard/nowroutes_test.go` and `readroutes_test.go`: present after an
`escalate`, absent without one and after the model is edited.

Verify: `go test ./internal/dashboard`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One optional field from a function that exists.
- **Dependencies**: F29.3.T1, F29.8.T1
- **Files**:
  - `internal/dashboard/view.go`
  - `internal/dashboard/readroutes_test.go`
  - `internal/dashboard/nowroutes.go`
  - `internal/dashboard/nowroutes_test.go`
  - `desktop/frontend/src/api.ts`

### F29.8.T3 — The model each task has, on screen

*Main entry.* Where the IDE prints `task.model` (`shell/TaskPage.tsx:359` and `:409`,
`shell/Tasks.tsx:301` and `:383`) and on Home's working agents, show the current route:
`handover.to` when there is one, with a small mark. The task page adds one line. A pure
`src/handover.ts` chooses the text. A server with an older orch sends no `handover` and
the screens are as today.

| Key | en | es | pt |
|---|---|---|---|
| `tasks.handover.mark` | Handed over | Traspasada | Repassada |
| `tasks.handover.line` | From {from}: {why}, after {time} | De {from}: {why}, a los {time} | De {from}: {why}, após {time} |
| `tasks.handover.why.verify` | checks kept failing | las comprobaciones siguieron fallando | as verificações continuaram falhando |
| `tasks.handover.why.failed` | the agent kept failing | el agente siguió fallando | o agente continuou falhando |
| `tasks.handover.why.timeout` | it ran out of time | se le acabó el tiempo | o tempo acabou |
| `tasks.handover.why.stalled` | cut while silent | cortada por silencio | cortada por silêncio |
| `tasks.handover.why.looping` | cut while repeating itself | cortada en bucle | cortada em loop |
| `tasks.handover.why.ci` | CI kept failing | el CI siguió fallando | o CI continuou falhando |
| `tasks.handover.why.other` | it could not do it | no pudo con ella | não conseguiu fazê-la |

Done when: these tests pass and were seen failing first —
in `src/handover.test.ts`: none, each cause, an unknown one; in
`src/shell/TaskPage.handover.test.tsx`: the model and the line.

Verify: `cd desktop/frontend && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One value in five places.
- **Dependencies**: F29.8.T2
- **Files**:
  - `desktop/frontend/src/handover.ts`
  - `desktop/frontend/src/handover.test.ts`
  - `desktop/frontend/src/shell/TaskPage.tsx`
  - `desktop/frontend/src/shell/TaskPage.handover.test.tsx`
  - `desktop/frontend/src/shell/Tasks.tsx`
  - `desktop/frontend/src/shell/Home.tsx`
  - `desktop/frontend/src/home.ts`
  - `desktop/frontend/src/i18n/parts/tasks.ts`

### F29.8.T4 — What happened while you were away, the count

A pure `src/away.ts`: `away(events, since)` over the rows of `/api/events?limit=1000`
(the server allows 1000) gives the tasks finished, handed over (with cause), blocked,
the servers paused and whether each resumed, the cap, and how the run ended, only rows
after `since`, each task once. It says when the 1000 rows do not reach back to `since`.
`src/lastSeen.ts` keeps, per project base, the last time the window was visible
(`localStorage`, written every 30 s), and gives `since` when the gap is 10 minutes or
more, also across a restart of the app. A project seen for the first time gives nothing.

Done when: these tests pass and were seen failing first —
in `src/away.test.ts` and `src/lastSeen.test.ts`: each kind, rows before `since`, a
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

### F29.8.T5 — The "While you were away" card

*Main entry.* At the top of Home, one card when some project has something to say: per
project, a line per kind with its tasks, each opening the task (`onOpenTask`), up to
five and then "+N". *Dismiss* removes it until the next absence. Not there when nothing
happened. Update `desktop/README.md`: this card, the new mark and the paused server.

| Key | en | es | pt |
|---|---|---|---|
| `home.away.title` | While you were away | Mientras no estabas | Enquanto você estava fora |
| `home.away.done` | Finished: {count} | Terminadas: {count} | Concluídas: {count} |
| `home.away.handed` | Handed over: | Traspasadas: | Repassadas: |
| `home.away.blocked` | Blocked: | Bloqueadas: | Bloqueadas: |
| `home.away.paused` | Model server down: {server} | Servidor del modelo caído: {server} | Servidor do modelo fora do ar: {server} |
| `home.away.resumed` | Model server was down and came back: {server} | El servidor del modelo cayó y volvió: {server} | O servidor do modelo caiu e voltou: {server} |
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
- **Dependencies**: F29.8.T3, F29.8.T4
- **Files**:
  - `desktop/frontend/src/shell/Away.tsx`
  - `desktop/frontend/src/shell/Away.test.tsx`
  - `desktop/frontend/src/shell/Home.tsx`
  - `desktop/frontend/src/i18n/parts/home.ts`
  - `desktop/README.md`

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
