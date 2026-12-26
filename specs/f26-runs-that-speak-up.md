---
type: spec
project_id: orch
phase: 26
version: 0.1
depends_on:
  - docs/CONFIG.md
  - docs/DASHBOARD-PROFILES.md
  - docs/MCP.md
  - desktop/README.md
  - specs/f25-desktop-keeps-your-work.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-25
title: Runs that speak up — why a run waits, ends or needs a person
---

# F26 — Runs that speak up

A run can go on for a long time with no news, and the person ends up asking an
agent to write a cron job that watches it. The causes, all confirmed in the
code of `develop` at 36fbc5ee:

1. **A finished run can stay open.** `Runner.Run` (`internal/engine/runner.go`)
   calls `sleepWhileCapped` and `continue`s before `permanentlyStuck`,
   `workIsDone` and `checkStall`. With no work left and every provider at its
   cap, the run sleeps instead of ending.
2. **A run does not say how it ended.** Only an emptied queue leaves an event
   (`sprint_done`). A stop, a stuck run, an error and a killed process all look
   the same.
3. **A wait floods the log.** `recordBudgetPause` writes one event per sleep
   chunk (30 s, or 1 s once the reset time is past), and `/api/events` cuts the
   project's last N events before it filters by task, so a long wait hides a
   task's history.
4. **Nobody is told about a stuck agent.** `internal/engine/watch.go` records
   `agent_stalled` and `agent_looping` and sends nothing, and the dashboard
   ignores the second one.
5. **Attention has four definitions**: `desktop/frontend/src/attention.ts`,
   `desktop/frontend/src/home.ts`, `internal/dashboard/nowroutes.go` and
   `desktop/watch.go`. The desktop's "Run finished" can fire between two tasks,
   and nothing is raised when a run dies.
6. **The run panel reads fields the engine does not write**, and adds up only
   the cost of successful attempts.
7. **Looking at a run can stop another from starting.** `project.RunLockHeld`
   takes a shared flock for an instant, and `AcquireRunLock`
   (`internal/engine/runlock.go`) tries its exclusive one once: a screen or the
   desktop's keep-awake check that looks at that moment makes the run refuse.

Decisions (taken by the architect; a task does not reopen them):

- **D1.** A run with no work left ends even if every provider is capped. The
  budget wait stays for when there is work.
- **D2.** A run records why it ended: finished, stopped, stuck or failed. A run
  whose process is gone without that record died. Liveness is read from the
  pid, never by polling `project.RunLockHeld`: its shared flock can make a
  starting run fail (see `waitLocked` in `internal/workspace/local/runs.go`).
- **D3.** One attention function, pure, in `internal/project`. CLI, MCP,
  dashboard and desktop share it.
- **D4.** The dashboard serves its answer in `/api/now` and in each
  `/api/portfolio` row, and the desktop uses it instead of its own rules. An
  older server without the field keeps working.
- **D5.** A stalled or looping agent sends one message per episode through the
  notification channels. Nothing is stopped: the watch only informs.
- **D6.** The desktop raises one notice per new attention item, grouped when
  several arrive together, in the person's language, and a click opens it.
- **D7.** `budget_pause` is recorded when a wait begins, and its end is
  recorded once. `/api/events` filters by task before it limits.
- **D8.** `escalate_model` leaves the documentation. Files that carry it still
  load, and `orch doctor` warns.
- **D9.** One table says which fields each event type carries, checked against
  the engine and against the desktop.

Out of scope: pausing a route, cutting an agent, handing a task to another
model, an `orch wait` command, hooks.

**Contract: new event types** (F26.1.T1 declares them, F26.1.T2 writes them).
Both are Go only and belong to the run, not to a task.

- `run_ended`: task id empty, backend empty, fields `reason` (`finished`,
  `stopped`, `stuck` or `failed`) and `detail` (one line; empty for `finished`).
  Exactly one per run, the last event the run writes.
- `budget_resumed`: task id `-`, backend `all`, field `waited_s` (whole
  seconds). One per wait. It is a type of its own because the log's
  de-duplication hash does not cover the extra fields.

`sprint_done` and `budget_pause` keep their names and fields. One migration is
needed, 018: an index on `events(project_id, task_id)`. Without it
`LastEventByTask` reads every event of the project, whatever tasks it is asked
about, and from F26.3.T1 on that runs for every project with open tasks every
few seconds. The rest needs none: the end of a run is an event, and its process
goes in the existing column `runs.parent_pid`, which Go has always written as 0.

**Contract: event fields** (D9). What the Go code writes at 36fbc5ee; square
brackets mark a field that is not always there.

- `dispatch`: pid, cli_model, attempt, [effort, service_tier].
- `success`: attempt, cost_usd, duration_s. `fail` and `timeout`: attempt,
  reason, exit_code, [failure_class]. All three: [permission_denials, quota,
  effective_model, effective_effort, effective_service_tier, recovered]. A
  failed attempt carries no cost.
- `operator_stop`: hold, [stopped, exit_code, pid, requested_by], and, when it
  is an outcome, attempt and an outcome's optional fields.
- `retry`: attempt, reason, cli_model, failure_class. `escalate`: attempt,
  from_route, to_route, from_cli_model, to_cli_model, failure_class, reason.
- `block`, `provider_skip`, `id_spoof_detected`: reason. `budget_skip`:
  reset_at, reason, [fix]; its backend is the provider.
- `ci_success`, `pr_auto_merged`, `ci_no_checks`, `ci_redispatch`,
  `queue_enqueued`, `queue_merged`, `pr_created`: pr_url. `pr_merged`: pr_url,
  [accepted_by, pid]. `queue_ejected`: pr_url, reason. `pr_auto_merge_failed`:
  pr_url, attempts, error. `ci_blocked`: pr_url, attempts, reason.
  `ci_failure_retry`: pr_url, attempt. `ci_conflict_retry`: agent, attempt,
  files, reason, [pr_url, local, caused_by, verify_failed, queue].
- `merged_locally`: base, commit, [accepted_by, pid]. `issue_closed`:
  issue_url, commit; `issue_close_failed`: the same and reason.
- `verify_started`: attempt, agent_exited_at, agent_duration_s.
  `verify_passed`: attempt, commands, reviewer, review_model, [findings,
  base_moved, review_unavailable, review_duration_s, evidence].
  `verify_failed`: attempt, reason, sent_back and the same optional ones.
  `e2e_report`: attempt, passed, failed, flaky, skipped, report.
- `agent_stalled`: attempt, reason, silent_s. `agent_looping`: attempt, reason,
  call, repeats. `agent_resumed`: attempt, silent_s. `agent_waiting`: attempt,
  reason, silent_s, activity, files_bytes, read_bytes, cpu_s, window_s.
- `files_overlap`: with, files, mode, reason. `branch_conflict`: with, pr_url,
  files, reason. `semantic_collision`: rule, key, file, with, mode, reason, at,
  blocked, [with_file, pr_url].
- `model_mismatch`: attempt, fields, declared, effective, detail.
  `spec_ref_warning`: spec_ref, file, problem. `knowledge_used`: lessons.
  `knowledge_edited`: action, lesson, source. `task_added`: source.
  `task_edited`: source, [fields]. `salvage_accepted`: branch, from, commits, base.
- `budget_alert`: level, tokens_used, cap, pct_of_cap. `budget_pause`:
  reset_at, wait_seconds. `reconciled`: pid, reason. `sprint_done`: total, done,
  blocked, todo, backlog, in_progress, dispatched, mode.
- `resume_adopt`, `resume_revert` and `flock_contention` are in the closed set
  for old databases; no Go code writes them.

**Contract: the state of a run** (`internal/project/runstate.go`, F26.2.T1).
`RunInfo` has `RunID`, `StartedAt`, `UpdatedAt`, `Mode`, `State`, `EndedAt`,
`Detail` (strings) and `OthersLive` (bool). `State` is one of `live`,
`finished`, `stopped`, `stuck`, `failed`, `died` or `ended`; `ended` means it
is over and nothing says how (a run of an older orch).

**Contract: attention** (`internal/project/attention.go`, F26.2.T2). An item is
`AttentionItem`, JSON `task_id` (empty for the run's own item), `title`,
`reason`, `since` and `detail`. Reasons, in order of urgency: `run_died`,
`question`, `blocked`, `stalled`, `looping`, `ci_failing`, `budget_wait`. The
last one informs and is not urgent. On the wire the list is always
`"needs_attention": {"items": [...], "total": n}`, with at most
`AttentionLimit` (50) items and the full count.

**Contract: a run on the wire** (`/api/now`, `/api/portfolio` rows and
`orch_run_status`). `run` keeps `status`, still only `live` or `ended`, and
gains `end_reason`, `ended_at` and `end_detail`, each absent when unknown.
`/api/now` adds `spent_usd`. The keys `attention`, `waiting_for_budget`,
`blocked` and `blockers` stay as they are.

Rules every task here follows:

- **Pure decisions.** What a run is, what needs a person and which notices go
  out are pure functions; reading and sending are thin code around them.
- **Hydrated tasks only** (review checklist rule 30). `.Status` and `.Comments`
  come from tasks that went through `project.Hydrate`. `cli`, `dashboard` and
  `mcp` never import `internal/state` (`internal/project/arch_test.go`).
- **The text of a question never leaves the task.** Attention, notices and
  messages name the question, never quote it (`questionReason` in
  `internal/project/ask.go` says why).
- **Times** are written with `state.FormatTS` and read with `state.ParseTS`.
- **Words.** Every new text a person reads exists in en, es and pt, in `web/`
  and in the desktop.
- **Exact strings.** `desktop/frontend/src/runFeed.ts` matches the engine's log
  messages letter by letter. A task that keeps a message keeps its text.
- **Docs in the same PR** (review checklist rule 9), in the files each task
  names.
- **Tests.** Test-first (review checklist rule 24): each task's tests are
  written and seen failing before the code, and the PR says so. No
  `time.Sleep` and no wall clock in an assertion: the clock, the process probe
  and the ticker are injected. Component tests start with
  `// @vitest-environment jsdom` and mock the bindings.
- **No new dependency**, in Go or in either page.
- **Never open the app** to check a task: that is the maintainer's *Manual
  check* at the end of this file.

Checks. Go: `make test` for the packages touched, `make lint`, and for
`desktop/` `cd desktop && CGO_ENABLED=0 go test -tags purego ./...`. Web: `cd
web && pnpm lint && pnpm test`. Desktop page: `cd desktop/frontend && pnpm
install --frozen-lockfile && pnpm typecheck && pnpm test` (that package has no
`pnpm lint`). A task marked *main entry* also passes `cd desktop/frontend &&
pnpm build && node scripts/chunk-budget.mjs` and states the delta in its PR.

No browser E2E package (a Wails window, as in F1–F21; the dashboard page is
covered by its component tests).

Order: F26.1.T1 first; F26.1.T5 depends on nothing and can start with it. Then
F26.1.T2, F26.1.T3 and F26.2.T1 in parallel;
F26.1.T4 after F26.1.T3 and F26.2.T2 after F26.2.T1. F26.3.T1 joins both lines.
After it F26.3.T2, F26.4.T1 and F26.4.T2 in parallel, and F26.4.T3 last.

**Other phases on the same files.** F25 (*The desktop keeps your work*) makes
closing hide the window and edits `desktop/main.go`,
`desktop/frontend/src/App.tsx`, the bindings and `desktop/README.md` first.
Only F26.4.T3 touches those files, so only F26.4.T3 waits for F25: it starts
after the last task of F25 and uses the `reveal` that `desktop/window.go` adds
there. F27 (*Fresh files, trusted runs*) shares files with this phase and goes
after it: F27.1.T2 (`internal/state/`, `internal/dashboard/`) and F27.4.T1
(`docs/CLI.md`) wait for F26.3.T1, F27.2.T1 (bindings, `desktop/README.md`)
waits for F26.4.T3, and F27.3.T2 (`internal/workspace/local/runs.go`,
`RunPanel.tsx`, `parts/runfeed.ts`) waits for F26.4.T2 and F26.4.T3.

## F26.1 — Package: the engine says what happens

### F26.1.T1 — The event contract: two new types, a table of fields, the end of a run

The seam the rest of the phase builds on. No behaviour of a run changes here.

**Types.** Add `run_ended` and `budget_resumed` to the closed map `eventTypes`
in `internal/state/types.go`, and to `goOnlyEventTypes` in
`internal/state/eventtypes_test.go` with a comment that says why each exists.

**The table (D9).** New `internal/state/eventfields.go`: `type EventSpec struct
{ Fields []string; Written bool }` and `var EventFields =
map[string]EventSpec{…}`, one entry per type of the closed set, filled from
*Contract: event fields* of this phase's preamble plus the two new types.
`Written` is false for `resume_adopt`, `resume_revert` and `flock_contention`.
Check every line against the code that writes the event before you copy it
(`internal/engine/record.go`, `reaper.go`, `cipoll.go`, `watch.go`,
`steer.go`, `internal/project/steer.go`, `internal/project/review.go`,
`internal/knowledge/edit.go`); where the code disagrees, the code is right and
the PR says so. The table is documentation with a test: `AppendEvent` does not
refuse a field at run time, because an old binary's rows must still load.

**The file the page reads.** Commit
`internal/state/testdata/event-fields.json`: an object from type to
`{"fields": [sorted names], "written": bool}`. A Go test compares it with
`EventFields` and prints the whole expected JSON when they differ, so updating
it is a copy. F26.4.T2 imports this file from a vitest test; there is no build
step and nothing is generated.

**The engine is held to it.** In `internal/engine/reaper_test.go` add
`checkEventFields(eventType string, extra map[string]any) error` over
`state.EventFields`. `fakeBackend.AppendEngineEvent` panics with its message,
naming the type and the field, so every existing engine test guards the names.
Outcomes and dispatches do not go through that method: a new test in
`internal/engine/record_test.go` records a dispatch, a success, a failure and a
timeout with every optional field set, through the real backend, and checks
each stored event with the same function.

**The end of a run, read cheaply.** In `internal/state/events.go` add `type
RunEnd struct { Event *Event; LastTS string }` and `(b *SQLite) RunEnd(ctx
context.Context, runID string) (RunEnd, error)`: `Event` is the run's newest
`run_ended`, else its newest `sprint_done`, else nil; `LastTS` is the time of
the run's newest event by time, then by id, empty when it has none: a run that
takes a dead one's tasks over writes their outcomes under its id later, dated
when each agent exited. A `reconciled` event does not count for it: a later sweep
writes it under the dead run's id, so its time is the clean-up's. It filters by
project and
run (`idx_events_run_ts` serves it) and never loads the whole log. Add it to
`Backend` in `internal/state/backend.go`, and to the test doubles the compiler
then names.

**The process of a run.** `SQLite.StartRun` writes `os.Getpid()` in
`parent_pid` in place of 0. When the row already exists, it updates only
`parent_pid`, so a process that re-attaches to a run is the one the row names.
Change the comment of `StartRun` to say so.

**Labels.** In `internal/dashboard/events.go` give `run_ended`,
`budget_pause` and `budget_resumed` a severity, an icon and a tail
(`eventTail`): the reason and detail; the time the budget comes back; how long
it waited. `run_ended` is a success for `finished`, a warning for `stopped` and
an error for `stuck` and `failed`. Give `escalate` a tail with `from_route` and
`to_route`. Leave the task shown for a run-level event as it is today.

Done when: these tests pass and were seen failing first —
in `internal/state/eventfields_test.go`: every type of the closed set has an
entry and every entry is a type of the set; the JSON file equals the table; an
entry that is not `Written` has no fields;
in `internal/state/events_test.go`: `RunEnd` prefers `run_ended` to a later
`sprint_done`, answers `sprint_done` when it is alone, answers a nil event and
the last time for a run with neither, and does not see another run's or another
project's events;
in `internal/state/backend_test.go`: `StartRun` stores this process's pid, and
a second `StartRun` of the same id changes only the pid;
in `internal/engine/record_test.go`: the four outcomes above match the table;
in `internal/dashboard/runevents_test.go`: the three run-level types and
`escalate` read as described, with the reset time and both routes in the text;
and `TestEventTypesAreAcceptedByTheBackend` still passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Wide but mechanical: a closed set, a table checked against known writers, one indexed query and an existing column.
- **Dependencies**:
- **Files**:
  - `internal/state/types.go`
  - `internal/state/eventtypes_test.go`
  - `internal/state/eventfields.go`
  - `internal/state/eventfields_test.go`
  - `internal/state/testdata/event-fields.json`
  - `internal/state/events.go`
  - `internal/state/events_test.go`
  - `internal/state/backend.go`
  - `internal/state/backend_test.go`
  - `internal/engine/reaper_test.go`
  - `internal/engine/record_test.go`
  - `internal/dashboard/events.go`
  - `internal/dashboard/runevents_test.go`

### F26.1.T2 — A run ends when its work does, and says how it ended

Three changes to the loop in `internal/engine/runner.go` (D1, D2, D7).

**Order (D1).** Move the block that calls `sleepWhileCapped` to after the
`permanentlyStuck` check and the whole `workIsDone` branch, before the
reconcile. `adoptStatuses` and the semi-mode second offer stay inside the
`workIsDone` branch, so they still run before a run gives up. The two checks
that now come first are safe with a capped provider: a task held by the budget
is still in `startableReady`, so `workIsDone` is false for it, and
`permanentlyStuck` returns nothing as soon as one ready task has no
`dispatchBlocker`. Guard the wait with one more condition: something waits for
a provider, which is a queued retry or a task in `startableReady`. When the
only thing left is a PR waiting on CI, no budget is needed: the loop ticks
normally, records no pause, and `checkStall` runs. Keep the `continue` after a
sleep. Update the comments of the block and of `Run`, which describe the old
order.

**One wait, two events (D7).** The runner remembers the wait it is in: when it
began and the reset time it recorded. `budget_pause` is written, and the line
`every provider is capped; waiting for the window to reset` is logged with its
present text and attributes, when the wait begins. Both happen again only when
the recorded reset has passed and every provider is still capped until a later
one; a reset estimate that moves while it is still ahead writes nothing. The
sleep itself stays in chunks of `budgetSleepChunk`, so a signal is still
noticed. When the loop gets past the wait, or the run ends during it, write
`budget_resumed` once with `waited_s`. It may come after the first dispatch of
that tick; that is fine.

**The end (D2).** Rename the body of `Run` to an inner method that also returns
the reason, and make `Run` the wrapper that records `run_ended` once, after the
drain and after any `budget_resumed`. The reasons are `finished` when the
`workIsDone` branch ended it; `stopped` for a signal, a cancelled context or an
operator who quit in semi mode (`DecisionQuit` calls `StartDraining`), with a
detail that says which; `stuck` for `permanentlyStuck`, with its message as the
detail; `failed` for any other error, with the error. The exit codes do not
change. Write it with `context.WithoutCancel`, because the usual stop is a
cancelled context. A failed write is logged and changes nothing else. With no
`Backend` nothing is recorded, as today. `sprint_done` stays where it is.
Add `EventRunEnded` and `EventBudgetResumed` to `internal/engine/record.go`.

**No run for a config error.** In `ProjectRun.Start`
(`internal/engine/fromproject.go`) the refusal of `vcs.auto_pr` without
worktrees comes after `StartRun`, so it leaves a run row that never ends. Move
that check above `StartRun`.

Two tests encode the old order and need work left to wait for:
`TestSleepsUntilTheWindowResets` (its only task finishes and then the run
sleeps) and `TestEarliestResetIsNeverConsultedWithoutAllCapped` (it expects a
finished run to ask). Give them a task held by a `stubBudget` that answers no,
or a retry waiting out its backoff. Do not weaken what they assert.

Update the queue-empty line of `docs/architecture/FACTS.md` with `run_ended`.
No diagram names these events, so none is rendered again.

Done when: these tests pass and were seen failing first —
in `internal/engine/runner_test.go`: a run whose tasks are done ends with every
provider capped, with no sleep over a tick, no `budget_pause`, one
`sprint_done` and `run_ended` with `finished`; with every provider capped, a
status changed in the database is adopted and its dependent is waited for, and
semi mode still offers a deferred task once more before ending; a wait of many
chunks writes one `budget_pause` and one log line, then one `budget_resumed`
with the time waited on the injected clock; a reset that passes with a later
one still ahead writes a second pause; a run left with only a PR on CI and
every provider capped writes no pause and reaches the stall warning; a task
with no route ends the run as `stuck` even when capped; a signal, a cancelled
context and a semi-mode quit each give `stopped`, also in the middle of a wait,
where `budget_resumed` comes before it; a failing refill gives `failed`; in
every case there is exactly one `run_ended` and it is the last event;
in `internal/engine/fromproject_test.go`: the refused `auto_pr` run leaves no
run in the database, and a normal run leaves one `run_ended`;
and the other tests of the loop, among them `TestSignalDrainsAndExits130`,
`TestSemiModeReoffersDeferredTasksOnce`,
`TestCappedWithNoResetDoesNotSleepForever` and
`TestLoopStopsWhenNothingCanEverBeDispatched`, pass unchanged.

- **Model**: claude/opus
- **Estimate**: 5h
- **Reason**: The order of the dispatch loop decides whether runs end or hang; each exit path needs the right reason and the interactions are subtle.
- **Dependencies**: F26.1.T1
- **Files**:
  - `internal/engine/runner.go`
  - `internal/engine/runner_test.go`
  - `internal/engine/record.go`
  - `internal/engine/fromproject.go`
  - `internal/engine/fromproject_test.go`
  - `docs/architecture/FACTS.md`

### F26.1.T3 — A stalled or looping agent sends one message

The watch already decides once per episode (D5): `judgeSilence` sets
`w.stalled` once until the agent shows work again, and `w.looped` is set once
per attempt. Send a message at those two points.

**The message.** In `internal/notify/notify.go` add `type AgentStuck struct {
TaskID, Model, Doing string; For time.Duration; Looping bool }` and
`(n *Notifier) AgentStuck(ctx context.Context, a AgentStuck)`. The texts are
`:hourglass: orch: task <id> (<model>) looks stuck: silent for 10m0s, last
doing: <doing>` and `:repeat: orch: task <id> (<model>) looks stuck: repeating
the same call for 25m0s: <doing>`, with the id in backticks as `Blocked` has
it, and both end with the command that stops the attempt, `orch task stop --id
<id>`, and say that without `--hold` the task is dispatched again at once. The part about what it was doing is left out when it is not known.
`Doing` comes from an agent's log, so it goes through `CleanReason` and
`firstLine` like a block's reason, and the text through the same redaction,
escaping and length rules as every other message. The new method adds no way
around them. A call is cleaned before anything cuts it: the activity parser cuts
at 600 characters, and a token cut in half is one no pattern knows.

**Sending it.** Add `AgentStuck(ctx context.Context, a notify.AgentStuck)` to
the `Notifier` interface in `internal/engine/scheduler.go` and to its double
`recordingNotifier` in `internal/engine/reaper_test.go`. In
`internal/engine/watch.go`, for a stall `For` is the silence and `Doing` the
last tool call in the log tail that was just read; for a loop `For` is the time
since the attempt started (`InFlight.StartedAt`) and `Doing` the repeated call.
Take the last call with the same parsing as `repeatedCall`, sharing the code
that lists the calls. `Model` is the route's CLI model, else the task's model.
The message goes out even when there is no `Backend` to record in, and only
when `s.Notify` is set. `agent_waiting` and `agent_resumed` send nothing: the
agent is working. Every attempt of a task appends to one log, so the watch reads
only what the current attempt wrote: from the size the log had when the attempt
started. A repeated call that writes a file or a list of to-dos (`Edit`,
`Write`, `TodoWrite` and their like) shows the same text for different work, so
it is recorded as before and sends no message. The messages of one look at the
agents go out from one goroutine, in order: a webhook that does not answer must
not hold the loop. Do not change the log line that starts with `the agent may be
stuck: `; the desktop reads it.

**No new key.** `watch.enabled`, `watch.stall_after_s` and a configured webhook
already say everything; `watch.enabled: false` turns the messages off with the
watch. In `docs/CONFIG.md`, add the two messages to the table of announced
things in *notifications*, add them to its sentence that lists which messages
are cleaned, and say in *watch* that `agent_stalled` and `agent_looping` are
also sent, once per episode, and that neither stops the attempt.

Done when: these tests pass and were seen failing first —
in `internal/engine/watch_test.go`: a silent agent sends one message with its
task, model, silence and last call, and no second one while the silence lasts;
after it writes again and stops, one more; a looping agent sends one per
attempt with the repeated call and the time since it started; a silent agent
that shows work sends none; `watch.enabled: false` sends none; a scheduler with
no backend still sends; a new attempt that has written nothing is not announced
for the calls of the one before it, and its own loop is; five edits of one file
send nothing; a token that the 600-character cut would split does not reach the
message; a webhook that never answers does not hold the loop;
in `internal/notify/notify_test.go`: the two texts, with and without what it
was doing; the method is in the tables of `TestAMessageCannotPingTheChannel`
and `TestEveryMessageIsCleaned`, so a token in a tool call is withheld and
`@everyone` shows as text; it is in `TestDisabledNotifierDoesNothing`;
and `TestWatchIsQuietOnRealRuns` also asserts that nothing was sent.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: The episodes already exist; this adds one message to an established channel with its cleaning rules.
- **Dependencies**: F26.1.T1
- **Files**:
  - `internal/notify/notify.go`
  - `internal/notify/notify_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/watch.go`
  - `internal/engine/watch_test.go`
  - `internal/engine/reaper_test.go`
  - `docs/CONFIG.md`

### F26.1.T4 — escalate_model stops promising what it does not do

`retry.<class>.escalate_model` is documented and does nothing (D8):
`RetryRule.Escalate()` in `internal/config/config.go` is called only by tests.
What escalates today is the route's `escalation_model`, on the third attempt.
That stays as it is.

**Config.** Keep the field `EscalateModel` in `RetryRule`, so a file that has
the key still loads, and write in its comment that nothing reads it but
`orch doctor`. Delete `Escalate()` and the lines of
`internal/config/config_test.go` that call it; the test that such a file loads
stays.

**Doctor.** New `internal/doctor/retry.go`: `CheckRetry(cfg config.Config)
Check`, name `config.retry`, following `CheckReviewer` in
`internal/doctor/reviewer.go`. It is a warning when any class of `retry` sets
the key, whatever its value, with the classes named in the order of the struct,
one sentence saying that the key does nothing, and a remediation: delete it,
and give the route an `escalation_model` in `model_router.yaml` to change model
on the third attempt. Otherwise it is ok. Wire it in `internal/cli/doctor.go`
where the loaded config's other checks are. The warning lives in doctor and not
in `orch validate` on purpose: any validate warning exits 1, and validate is
what scripts gate on. Doctor also exits 1 on a warning; say that in the PR.

**Docs.** In `docs/CONFIG.md`, take the key out of the *retry* example and out
of the sentence that lists what each class takes, say there that a model change
comes from the route, and add a row to *Keys that are ignored* naming
`orch doctor` as what reports it. Correct the prose above that table if it says
that every ignored key is warned about on load. Update the `doctor` row of
`docs/CLI.md`.

Done when: these tests pass and were seen failing first —
in `internal/doctor/retry_test.go`: no key is ok; one class and two classes
warn once and name them; `escalate_model: false` warns too; a class with only
`max_attempts` is ok;
in `internal/cli/testdata/script/doctor.txtar`: a project whose config has the
key shows the check as a warning in the JSON, and `orch validate` on the same
project still exits 0;
in `internal/config/config_test.go`: a file with the key loads with no error
and keeps the class's other values.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A small removal, one doctor check on an existing pattern and three documentation edits.
- **Dependencies**: F26.1.T3
- **Files**:
  - `internal/config/config.go`
  - `internal/config/config_test.go`
  - `internal/doctor/retry.go`
  - `internal/doctor/retry_test.go`
  - `internal/cli/doctor.go`
  - `internal/cli/testdata/script/doctor.txtar`
  - `docs/CONFIG.md`
  - `docs/CLI.md`

### F26.1.T5 — A run starts even when a screen is looking at its lock

`AcquireRunLock` in `internal/engine/runlock.go` asks once for the exclusive
flock (`LOCK_EX|LOCK_NB`). `project.RunLockHeld` takes a shared one for an
instant, and the dashboard, the desktop's run panel and its keep-awake check
call it every few seconds. When both meet, the new run says that another run is
going when none is.

Ask again before refusing. A run that really holds the lock keeps it for its
whole life, so waiting a little changes nothing for it; a reader lets go at
once. On `EWOULDBLOCK`, try again every `runLockRetry` (20 ms) until
`runLockWait` (500 ms) has passed, and only then answer `*RunLockHeldError`,
read from the file at that moment as today. Any other error is answered at once.
The wait and the flock call go through two package-level or struct funcs, so a
test injects both and needs no clock. Do not change `RunLockHeld`, the lock's
file, its content, or the text of the error.

Say in the comment of `AcquireRunLock` who the short readers are and why the
wait exists. No documentation changes: a person sees only that a false refusal
is gone.

Done when: these tests pass in `internal/engine/runlock_test.go` and were seen
failing first — a flock refused twice and then granted gives the lock, with this
process's pid in the file; one refused until the wait is over gives
`*RunLockHeldError` with the pid of the holder, after a bounded number of tries;
an error other than `EWOULDBLOCK` is answered after one try; with a real shared
flock held by another file handle and released by the injected wait, the lock is
taken; and the present tests of the file pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: One bounded retry in one function, with its two outside calls injected.
- **Dependencies**:
- **Files**:
  - `internal/engine/runlock.go`
  - `internal/engine/runlock_test.go`

## F26.2 — Package: one answer in internal/project

### F26.2.T1 — What state a run is in, without touching its lock

One pure function says whether a run is live and how it ended (D2), from the
records of F26.1.T1 and the pid of its process.

**Process probes move down.** `internal/workspace/local` already reads the
lock file without a flock and compares process start times. Move
`readLockFile` (from `runs.go`) and `procStartTime`, `linuxStartTime`,
`clockTicks` and `lockSkew` (from `runstop.go`) to `internal/project`, exported
where `local` needs them: `ReadRunLock(stateDir string) (pid int, started
string)`, `ProcStartTime(pid int) (time.Time, bool)` and `RunLockSkew`. `local`
calls them and behaves exactly as before; its tests do not change. A start time
does not depend on the time zone or the language of the reader: the machine can
move while the desktop is open, and a run started in a Spanish terminal is read
by an app opened from Finder. On macOS it comes from the kernel
(`unix.SysctlKinfoProc`), with no `ps` on each read. Do not
rename or change `RunLockHeld`; starting and stopping a run still use it.

**The judgement.** New `internal/project/runstate.go` with `RunInfo` and its
state constants (*Contract: the state of a run*), `RunEvidence { LockPID int;
LockStarted string; Process func(pid int) (alive bool, started time.Time);
Dispatches []Dispatch; Alive func(Dispatch) bool }` and `JudgeRun(run Run, end
RunEnd, ev RunEvidence) RunInfo`. In this order:

1. A `run_ended` event: its `reason` is the state, its `detail` the detail, its
   time `EndedAt`. An unknown reason reads as `ended`.
2. A `sprint_done` event: `finished`, at its time.
3. The run's pid is `run.ParentPID`. When that is 0 (an older orch wrote the
   row) it is the lock file's pid, unless the lock's time is more than a minute
   before the run started or after it by more than `RunLockSkew`: that lock is
   another run's. An older orch always took the lock before it wrote the row.
4. With a pid: `live` when the process is alive and did not start after the run
   by more than `RunLockSkew`. When it is alive and its start time cannot be
   read, `live` too: orch does not call a run dead without proof. Otherwise
   `died`, with `EndedAt` the time of the run's last event; except a row whose
   status is `done`, which is `ended`: the Python line wrote its pid and that
   status, and no end event.
5. With no pid: `live` when a dispatch of this run is alive, else `ended`.

`OthersLive` is true when a dispatch of another run is alive: with
`--task-locks` several runs work on one project, and the newest may end first.

**The reading.** `ReadRun(ctx context.Context, r RunInfoReader, stateDir
string) (*RunInfo, error)` gathers the evidence and calls `JudgeRun`; nil when
the project never ran. `RunInfoReader` is `RunReader` plus `RunEnd` and
`InFlightDispatches`. It probes the process only when no event says how the run
ended, and asks for the start time only of a live pid. Its comment names the
limits: a pid means nothing for a run in a container or on another machine that
shares the folder, and on Linux a clock set forward moves the start time of a
process. It never calls `RunLockHeld`: write that and the reason in its
comment. Add the names the front ends need to the aliases in
`internal/project/reads.go`.

Done when: these tests pass and were seen failing first —
in `internal/project/runstate_test.go`: a table over `JudgeRun` with each
reason of `run_ended`, an unknown reason, `sprint_done` alone, a live pid, a
dead pid, a pid reused by a younger process, a live pid with no readable start
time, an old row with a lock file that names a live and a dead process, an old
row with an empty lock file, a lock file older than the run, one of a later
run, a row of the Python line whose process is gone, a run with no pid
and a live dispatch, and another run's live dispatch; `ReadRun` over a real
temporary database with this process's pid is `live` and after `run_ended` is
not; `ReadRun` works while another file handle holds an exclusive flock on the
lock file, and an exclusive flock taken right after it succeeds; a project that
never ran answers nil; an ended run does not probe any process; the start time
of a process is the same instant after `TZ` changes, and a dispatch recorded
under another `LC_ALL` is still alive;
and `go vet ./internal/workspace/local` passes with that package's tests
unchanged.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Table-driven judgement over evidence that already exists; the moved helpers keep their behaviour and their tests.
- **Dependencies**: F26.1.T1
- **Files**:
  - `internal/project/runstate.go`
  - `internal/project/runstate_test.go`
  - `internal/project/procstart.go`
  - `internal/project/reads.go`
  - `internal/workspace/local/runs.go`
  - `internal/workspace/local/runstop.go`

### F26.2.T2 — What needs a person, decided once

The one attention function (D3), and its first reader, the MCP server.

**The function.** New `internal/project/attention.go`: `AttentionReason` and its
seven constants, `AttentionItem` (*Contract: attention*), `AttentionInput {
Tasks []model.Task; CI map[string]string; Last map[string]Event; Run *RunInfo;
Now time.Time }` and `Attention(in AttentionInput) []AttentionItem`. `Tasks` are
hydrated, `CI` is each task's `ci_status`, `Last` its newest event. It reads
only each task's newest event, never the log: a portfolio of many projects asks
this every few seconds.

A task gives at most one item, the first that applies:

1. `question`: `OpenQuestion` says it is blocked on one. `since` is the time of
   the question's comment. `detail` is empty.
2. `blocked`: status blocked. `detail` is `BlockReason`, else the newest
   event's `reason`; `since` the time of the comment that gave the reason, else
   the newest event's.
3. `stalled` or `looping`: in progress, and its newest event is
   `agent_stalled` or `agent_looping`. `detail` is that event's `reason`,
   `since` its time. A later event of any kind clears it. So editing a running
   task hides its stall until the agent is stuck again, an accepted limit.
4. `ci_failing`: `ci_status` is `failure` and the task is neither done nor
   blocked. It shows when a task orch blocked for its CI is moved by hand
   straight from blocked to in progress; a move to todo by hand clears
   `ci_status`, and orch's own retry keeps it `pending`.
5. `budget_wait`: status todo and `budget.WaitingOn` says so. `detail` is its
   reason. `internal/project` may import `internal/budget`; there is no cycle.

The run gives one item, `run_died`, with an empty `task_id`, when its state is
`died` and some task is still todo, in progress or blocked. `title` is empty
and the screens word it. It stays until the next run starts.

The list goes by urgency, in the order of the contract; within a reason the
newest `since` first, then the task id, so two equal readings give the same
list. `detail` is one line of at most 200 characters. A `since` that would come
from a missing time is empty. `since` must not move while nothing changes:
the desktop compares it to know what is new, except for `run_died`, which it
compares by the run's id (F26.4.T3).

**On the wire.** `NeedsAttention { Items []AttentionItem; Total int }` with
`CapAttention(items []AttentionItem) NeedsAttention` and the constant
`AttentionLimit = 50`. `Items` is never null in JSON.

**The reading.** `ReadAttention(ctx context.Context, r AttentionReader, tasks
[]model.Task, run *RunInfo, now time.Time) ([]AttentionItem, error)` asks
`Runtime` for the CI states and `LastEventByTask` for the tasks that are not
done, and calls `Attention`.

**MCP.** `orch_run_status` (`internal/mcp/runstatus.go`) answers `status` from
`ReadRun` in place of the row, which says `live` for ever, adds `end_reason`,
`ended_at` and `end_detail` to `run`, and adds `needs_attention`. `status` is
`live` when the state is `live` or `OthersLive` is true. Update its section in
`docs/MCP.md`, with the seven reasons and what each means. No command is added:
`orch wait` is a later stage and will call this function.

Done when: these tests pass and were seen failing first —
in `internal/project/attention_test.go`: one case per reason with its `since`
and `detail`; a blocked task with a question is only a question and the text of
the question is nowhere in the JSON; a blocked task with a failed CI is only
blocked; a stall followed by `agent_resumed` or by a new dispatch gives
nothing; a done task gives nothing whatever its events say; a budget window
that has reset gives nothing; a died run gives an item, and none when every
task is done; the order across and within reasons; two calls on the same input
give the same list; a long reason with several lines is cut to one; 60 items
are capped to 50 with a total of 60; no items is `[]` and 0;
in `internal/mcp/runstatus_test.go`: a run of this process with a blocked task
is `live` and lists it; after `run_ended` with `stuck` it is `ended` with the
reason; a run whose process is gone is `ended` with `died`.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: This definition is what every screen and a later command will share; precedence and a stable `since` must be right the first time.
- **Dependencies**: F26.2.T1
- **Files**:
  - `internal/project/attention.go`
  - `internal/project/attention_test.go`
  - `internal/mcp/runstatus.go`
  - `internal/mcp/runstatus_test.go`
  - `docs/MCP.md`

## F26.3 — Package: the dashboard serves it

### F26.3.T1 — Now, the portfolio and the event log answer with it

The dashboard serves F26.2 (D4), the cost of a run and a task's own history
(D7).

**The run.** In `internal/dashboard/nowroutes.go` build `run` from
`project.ReadRun` and delete `runAlive`: the page's polling must not take the
run lock. `status` is `live` when the state is `live` or `OthersLive` is true,
else `ended`. `nowRun` gains `end_reason` (any state but `live` and `ended`),
`ended_at` and `end_detail`, omitted when empty and while `status` is `live`.

**Its cost.** `/api/now` adds `spent_usd` to `run`: the spend rows from the
run's start to its end (to now while it is live), priced with `totalCost` and
the server's pricing table. Failed attempts and local reviews have spend rows,
though no event carries their cost, so this is the true figure. It is the rule
`internal/receipt/receipt.go` uses for a run. Its limit goes in the comment:
runs that overlap with `--task-locks` share rows. A failed read omits the field
and is logged; it does not fail the page.

**Attention.** `/api/now` and each `/api/portfolio` row add `needs_attention`
from `project.ReadAttention` and `project.CapAttention`. The row
(`internal/dashboard/portfolio.go`) also adds `run`, the same object without
`spent_usd`, or null. The row reads no event log for this: it already calls
`LastEventByTask`; ask it once, for every task that is not done, and pass the
answer to `sprintHealth` too, which looks up only the blocked ones. As that
function's rule says, a failed read degrades only its own section: the row then
has no `needs_attention` key at all, which a client reads as an older server,
and an empty list always means that nothing needs a person. The existing keys
do not change.

**Looping.** `agentWatchStates` in `internal/dashboard/view.go` also returns
the tasks whose newest event is `agent_looping`, and `nowDispatch` and the task
payload gain `looping` beside `stalled`, omitted when false in the task
payload.

**A task's events (D7).** In `handleEvents` (`internal/dashboard/readroutes.go`)
a request with `task_id` answers the last `limit` events of that task, through
`Events(ctx, taskID, n)`. Without it nothing changes. The comment there says
that filtering came after the limit to keep the log view and the live stream
on one window. Replace it: the stream (`internal/dashboard/stream.go`) starts
at the newest event id and filters by task, so a task's history followed by the
stream's rows of that task is one sequence, with no row missing and none twice.
Add `Events` and `RunEnd` to `StateReader` in `internal/dashboard/server.go`
and to `fakeState`.

**Existing tests.** `TestNowARunIsLiveOnlyWhileItRuns` holds an empty lock
file; a real run writes its pid there, so the helper writes `pid=` and
`started=` lines as `internal/engine/runlock.go` does.
`TestEventsFormatsAndLimits` asserts the old order of filter and limit; it now
expects both rows of the task. Everything else in those files passes as it is.

**Docs.** The rows of `/api/now` and `/api/portfolio` in `docs/CLI.md`
(`dashboard`, `dashboard --portfolio`) and `docs/DASHBOARD-PROFILES.md`.

Done when: these tests pass and were seen failing first —
in `internal/dashboard/nowroutes_test.go`: each end reason reaches the JSON
with `status` `ended`; a run whose process is gone is `died` and is in
`needs_attention`; an old run with no evidence is `ended` with no reason; a
finished run is `live` while another run's dispatch is alive; reading `/api/now`
while a test holds the exclusive flock neither blocks nor takes it; `spent_usd`
counts a failed attempt's row and leaves out rows before and after the run; a
failing spend read omits it and the page still answers; a looping agent is
flagged in `working` and listed;
in `internal/dashboard/portfolio_test.go`: a row's `needs_attention` and `run`
equal those of `/p/<id>/api/now` for the same project; 60 blocked tasks give 50
items and a total of 60; a failing attention read leaves the key out and the
counters right; no question's text is in the body;
in `internal/dashboard/readroutes_test.go`: with 500 newer events of the run, a
task's two events are both answered; without `task_id` the answer is as before;
a history read followed by the stream gives each event of the task once.

- **Model**: claude/opus
- **Estimate**: 5h
- **Reason**: Several payloads that other clients read, where a wrong default looks like good news; liveness changes under existing tests.
- **Dependencies**: F26.1.T4, F26.2.T2
- **Files**:
  - `internal/dashboard/nowroutes.go`
  - `internal/dashboard/nowroutes_test.go`
  - `internal/dashboard/portfolio.go`
  - `internal/dashboard/portfolio_test.go`
  - `internal/dashboard/readroutes.go`
  - `internal/dashboard/readroutes_test.go`
  - `internal/dashboard/server.go`
  - `internal/dashboard/view.go`
  - `docs/CLI.md`
  - `docs/DASHBOARD-PROFILES.md`

### F26.3.T2 — The Now page shows how the run ended and what needs you

The dashboard's own page uses the answer of F26.3.T1.

**Types.** In `web/src/hooks/useNow.ts` add the new optional fields of `run`,
`looping` of a working row, and `needs_attention`.

**The run.** In `web/src/pages/NowPage.tsx` the pill says how an ended run
ended: finished, stopped by you, stuck, failed, or died (its process is gone).
With no `end_reason` it keeps today's word. `end_detail` is shown under it when
there is one, as text, cut by the page and whole in its `title`.

**Attention.** The section and its count come from `needs_attention` when it is
there. The rows that exist stay and keep their actions: a blocked task with
*Unblock*, a stalled agent with its stop command, a task waiting for a budget
with its reset time, which the page takes from `attention`, `working` and
`waiting_for_budget` by task id. New rows: a question, which links to the task
and does not offer *Unblock*, because unblocking would drop the question; a
looping agent, with the same stop command as a stalled one; a task whose CI
failed; and a run that died, first in the list, saying that starting a run goes
on from where it was. Budget waits do not count in the number: they inform.
When `total` is larger than the list, a last line says how many more there are.
Without `needs_attention` the page keeps its present rules.

**Words** in `web/src/i18n/en.ts`, `es.ts` and `pt.ts` under `now.`.

Done when: these tests pass and were seen failing first —
in `web/src/pages/NowPage.test.tsx`: each end reason has its words, and an
ended run without one reads as today; the seven reasons render in the order the
server sent, with the action each one has; a question has no *Unblock* button;
a died run has no task link; a budget wait is listed and not counted; a total
of 60 with 50 items says 10 more; a payload without `needs_attention` renders
as before, which the existing tests show unchanged; the test that finds English
left on the page runs with the new rows in es and pt.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One page over a fixed payload, with an existing test file that covers each kind of row.
- **Dependencies**: F26.3.T1
- **Files**:
  - `web/src/hooks/useNow.ts`
  - `web/src/pages/NowPage.tsx`
  - `web/src/pages/NowPage.test.tsx`
  - `web/src/i18n/en.ts`
  - `web/src/i18n/es.ts`
  - `web/src/i18n/pt.ts`

## F26.4 — Package: the desktop uses it

### F26.4.T1 — The rail, the home screen and the sidebar share the server's answer

The page stops deciding what needs a person (D4). *Main entry.*

**Types.** In `desktop/frontend/src/api.ts` add `NeedsAttention` and, to
`Project`, the optional `needs_attention` and `run`. A project on an older
server has neither.

**The rail.** `railAttention` in `desktop/frontend/src/attention.ts` takes each
project's `needs_attention.items` in the server's order when it is there, and
leaves out `budget_wait`, which is not urgent. `AttentionReason` has the seven
reasons, and an item gains `detail`. Across projects the order is by urgency,
then newest first. When the field is absent, that project uses the present
rules, kept in one function marked as the fallback for older servers.

**The sidebar.** `needsOperator` takes the project beside the task and answers
`question`, `stalled`, `looping` or null, from the project's items when it has
them, else as today. Its two callers, `agentCounters` in
`desktop/frontend/src/agentsPanel.ts` and `taskGlyph` in
`desktop/frontend/src/sidebarRows.ts`, pass it. `AgentGlyph.attention` in
`desktop/frontend/src/sidebarModel.ts` and the words in
`desktop/frontend/src/shell/AgentGlyphs.tsx` gain `looping`.

**Home.** `needsAttention` in `desktop/frontend/src/home.ts` does the same with
`/api/now`'s field, and keeps listing `budget_wait` last. The kinds it already
has keep their names and words; `question`, `looping` and `run_died` are new.
For a budget wait the provider and the reset time still come from
`waiting_for_budget`. `workingNow` also leaves out a looping agent, as it does a
stalled one.

**An item with no task.** `run_died` has an empty task id. On the home screen it
opens the folder (`onOpenFolder`). In
`desktop/frontend/src/shell/AttentionButton.tsx` its row shows the project
alone and calls a new optional property `onOpenProject(projectBase)`, passed
through `desktop/frontend/src/shell/Rail.tsx`; while that property is absent the
row is plain text, not a button. F26.4.T3 passes it from `App.tsx`; this task
does not edit `App.tsx`.

**Words** in en, es and pt in `desktop/frontend/src/i18n/parts/agentsPanel.ts`,
`home.ts` and `rows.ts`.

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/attention.test.ts`: the server's items are used and
the page's rules are not (a task the page would flag and the server does not is
absent); urgency orders two projects; `budget_wait` is out; an empty list is
empty; a project without the field uses the old rules, which the present tests
show unchanged; `needsOperator` answers `looping`;
in `desktop/frontend/src/home.test.ts`: the seven reasons with their kinds, the
reset time of a budget wait, a died run with no task, and the fallback;
in `desktop/frontend/src/agentsPanel.test.ts` and
`desktop/frontend/src/sidebarRows.test.ts`: a looping agent counts as waiting
and its glyph is marked;
in `desktop/frontend/src/shell/AttentionButton.test.tsx`: each reason has its
words; a died run calls `onOpenProject`, and without that property it is not a
button and the arrow keys skip it;
in `desktop/frontend/src/shell/AgentGlyphs.test.tsx`: the looping glyph has its
accessible name.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Several small modules move to one source with a fallback; the present tests hold the old behaviour in place.
- **Dependencies**: F26.3.T1
- **Files**:
  - `desktop/frontend/src/api.ts`
  - `desktop/frontend/src/attention.ts`
  - `desktop/frontend/src/attention.test.ts`
  - `desktop/frontend/src/home.ts`
  - `desktop/frontend/src/home.test.ts`
  - `desktop/frontend/src/agentsPanel.ts`
  - `desktop/frontend/src/agentsPanel.test.ts`
  - `desktop/frontend/src/sidebarModel.ts`
  - `desktop/frontend/src/sidebarRows.ts`
  - `desktop/frontend/src/sidebarRows.test.ts`
  - `desktop/frontend/src/shell/AttentionButton.tsx`
  - `desktop/frontend/src/shell/AttentionButton.test.tsx`
  - `desktop/frontend/src/shell/AgentGlyphs.tsx`
  - `desktop/frontend/src/shell/AgentGlyphs.test.tsx`
  - `desktop/frontend/src/shell/Rail.tsx`
  - `desktop/frontend/src/shell/Home.tsx`
  - `desktop/frontend/src/i18n/parts/agentsPanel.ts`
  - `desktop/frontend/src/i18n/parts/home.ts`
  - `desktop/frontend/src/i18n/parts/rows.ts`

### F26.4.T2 — The run panel says what the engine wrote, and what the run cost

**The words of an event (D9).** In `desktop/frontend/src/runFeed.ts`, correct
the entries that read fields the engine does not write, or miss the ones it
does:

- `escalate` reads `to` and `model`; it shows `from_route` and `to_route`.
- `ci_failure_retry` reads a reason that is never written; it shows the
  attempt.
- `ci_conflict_retry` always says that the agent got it back. With `agent`
  false orch resolved it alone, which needs its own words; both show `reason`.
- `agent_stalled` shows `reason`, and `reconciled` too.
- `budget_pause` says "all's budget" because its backend is `all`; it says that
  every provider is out of budget and when the first one is back (`reset_at`,
  in the person's time). `budget_skip` names the right provider already; add
  its `reset_at`.
- New entries: `budget_resumed` with the time waited, and `run_ended` with one
  text per reason and its `detail`.
- Types with no entry today, which show as raw names: `id_spoof_detected`,
  `budget_alert`, `spec_ref_warning`, `e2e_report`, `salvage_accepted`,
  `task_added`, `task_edited`, `knowledge_edited` and `knowledge_used`. Give
  each a short text and the field that says the most.

Replace the helper `reason`, which tries `reason`, `error` and `detail` for
every type, with the one field each type has (`error` for
`pr_auto_merge_failed`, `detail` for `model_mismatch`); a type the map does not
know keeps trying the three. Drop `blocked_dep` and `provider`, which nothing
writes. Read `permission_denials` only on an outcome. A task id of `-` or an
empty one is not a task: no chip.

**One row for a wait.** The engine logs `every provider is capped; waiting for
the window to reset` beside the event. Add it to `LOG` with the kind
`budget_pause`, and let `buildFeed` drop a log row that names no task when an
event of the same kind that names no task says it. Rows that name a task keep
the present rule.

**The contract test.** New `desktop/frontend/src/eventContract.test.ts` imports
`../../../internal/state/testdata/event-fields.json` (the project's TypeScript
settings already allow JSON imports, and other modules here import across the
repository). For each type it builds one event whose extra fields are a `Proxy`
that records every name read, runs `buildFeed` and `rowText`, and asserts that
each name read is in the contract. Every type that is `written` has an entry of
its own, `dispatch` included. The import is only in the test, so the bundle
does not grow with it.

**The cost.** `summarize` in `desktop/frontend/src/runSummary.ts` takes
`run.spent_usd` from `/api/now` as what the run spent. Without it, from an
older server, it adds the success events as today. The estimate is that figure
plus what is left.

**The header.** `desktop/frontend/src/shell/RunPanel.tsx` shows a stopped run's
real end from `run.end_reason`: finished, stopped, stuck, failed or died, with
`end_detail` below when there is one. While the panel says the run goes on, or
with no reason, it reads as today.

**Words** in en, es and pt in `desktop/frontend/src/i18n/parts/runfeed.ts`.
Give new kinds an icon in `KIND_ICON` (`desktop/frontend/src/shell/RunFeed.tsx`).

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/eventContract.test.ts`: the two assertions above, and
a control that a made-up field read by an entry is reported;
in `desktop/frontend/src/runFeed.test.ts`: each corrected entry with the fields
the engine writes; a pause has no chip and shows its time; the log line and the
event of one wait give one row, and the log line alone still gives one;
in `desktop/frontend/src/runSummary.test.ts`: a run with a failed attempt shows
the server's figure, and the sum of successes only without it;
in `desktop/frontend/src/shell/RunPanel.test.tsx`: each end reason has its
words in the header, and the present figure test passes with the server's cost.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A list of known corrections in one map, with a test that makes the next drift impossible.
- **Dependencies**: F26.1.T2, F26.3.T1
- **Files**:
  - `desktop/frontend/src/runFeed.ts`
  - `desktop/frontend/src/runFeed.test.ts`
  - `desktop/frontend/src/eventContract.test.ts`
  - `desktop/frontend/src/runSummary.ts`
  - `desktop/frontend/src/runSummary.test.ts`
  - `desktop/frontend/src/shell/RunFeed.tsx`
  - `desktop/frontend/src/shell/RunPanel.tsx`
  - `desktop/frontend/src/shell/RunPanel.test.tsx`
  - `desktop/frontend/src/i18n/parts/runfeed.ts`

### F26.4.T3 — A notice for each thing that needs you, and a click that opens it

System notices from the server's answer (D6). *Main entry.* This task starts
after the last task of F25, which edits `desktop/main.go` and `App.tsx` first;
read both as F25 left them.

**What is new.** Move `Notice` and `changes` from `desktop/watch.go` to a new
`desktop/notices.go`. `portfolioRow` gains `needs_attention` and `run` as
pointers, so an absent field is told from an empty one. `changes(prev, cur
[]portfolioRow, lang string) []Notice` compares two readings of one source, and
a `Notice` gains its target: server id, project id and task id. For each
project that was in the previous reading:

1. An item is new when its task, reason and `since` were not in the previous
   reading. `run_died` is compared by the run's id instead: one run dies once,
   and another run's clean-up can still correct the time of its death.
   `budget_wait` never raises a notice. One new item gives one notice
   with the project, the reason in words, the task and its title, and opens
   the task; for `run_died` it opens the project. Two or more in one reading
   give a single notice with their number and the first two titles, and it
   opens the project.
2. A run that ended gives one notice with its real reason and the number of
   tasks done: the same run was `live` and is `ended`, or a run that was not
   there is already `ended`. For `died` it is raised only when the list has no
   `run_died` item, which is a project with nothing left to do. With no reason
   it says that the run ended.
3. Without `needs_attention` in the new reading, an older server, the rule is
   the present one for blocked tasks. The rule that guessed "Run finished" from
   the counters goes away: it fired between two tasks.
4. A row that had the field and has lost it, a read that failed on the server,
   is not a reading: it keeps the project's last one and raises nothing.

The first reading of a source raises nothing, and a server that comes back is
compared with its last reading, both as today. A notice from a server names it.
`trayLabel` does not change. Notices turned off on the Settings page raise
none; the readings go on, so turning them on again does not raise old ones.

**Language.** The texts are a table in `desktop/notices.go` for en, es and pt.
The page knows the language it resolved, so it tells the Go side through a new
bound method `Projects.SetNoticeLanguage(lang string)`, kept in memory only; a
value that is not one of the three is ignored. Until the page has said it, the
saved preference is used, and English when that is `system`.

**The click.** `watch` sends each notice with its target in the `Data` of
`NotificationOptions`. Register `OnNotificationResponse` once: it ignores a
result with an error, reads the target back with a function that accepts only
strings and tolerates missing ones, shows the window with F25's `reveal` from a
new goroutine, and emits `open-target` with `server`, `project` and `task`. The
wiring in `desktop/main.go` is only that; the logic is in `desktop/notices.go`
behind functions passed in. A click after the app was quit only starts the app:
say so in the README.

**The page.** New `desktop/frontend/src/shell/useNotices.ts`: it calls
`SetNoticeLanguage` at start and when the language changes, listens to
`open-target`, finds the project among the loaded ones by server and id, and
opens its task tab, or its tasks view when there is no task. A project that is
no longer in the window opens nothing. In `desktop/frontend/src/App.tsx` mount
the hook and pass `onOpenProject` to the rail (F26.4.T1), which opens the same
tasks view. Regenerate and commit the bindings with the command CI checks with
(`.github/workflows/desktop.yml`).

Update the sentence of `desktop/README.md` about system notifications: what
raises one, the languages, the click, and that macOS shows them only for the
packaged app.

Done when: these tests pass and were seen failing first —
in `desktop/notices_test.go`: one new item gives its notice in each language
with its target; the same item in the next reading gives none; a new `since`
gives one; a second reason on the same task gives one; three at once give one
grouped notice; a budget wait gives none; each end reason gives its text; going
from two tasks in progress to none with the run still live gives none; a died
run gives one notice, not two; a `run_died` item of the same run with another
`since` gives none, and one of another run gives its own;
a run that began and ended between two readings
gives one; a missing field after a present one raises nothing and the next good
reading compares with the last good one; a target survives the trip through
`Data` and a malformed one gives none; the click reveals, then emits, and a
result with an error does neither;
in `desktop/watch_test.go`: the first reading raises nothing; a remote notice
names its server; an old server's row still raises the blocked notice; a server
that was offline raises what changed meanwhile once;
`TestWatchTrayCountsRemoteAndLocal` passes unchanged;
in `desktop/settings_test.go`: the notice language follows the page, then the
preference, then English, and ignores an unknown value;
in `desktop/frontend/src/shell/useNotices.test.ts`: the language is sent at
start and on change; an event opens the right task on this machine and on a
server with the same project id; one with no task opens the tasks view; an
unknown project opens nothing; unmounting stops listening;
and `desktop/frontend/src/bindingNames.test.ts` passes.

- **Model**: claude/opus
- **Estimate**: 5h
- **Reason**: Go, native notifications, the window's lifecycle and the page meet here, and a wrong rule either spams the person or stays silent.
- **Dependencies**: F26.4.T1, F25.4.T2
- **Files**:
  - `desktop/notices.go`
  - `desktop/notices_test.go`
  - `desktop/watch.go`
  - `desktop/watch_test.go`
  - `desktop/settings.go`
  - `desktop/settings_test.go`
  - `desktop/main.go`
  - `desktop/README.md`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/shell/useNotices.ts`
  - `desktop/frontend/src/shell/useNotices.test.ts`

## Manual check

For the maintainer, on a Mac, in a packaged and signed build: macOS shows no
notification from an unbundled one. Agents do not open the app. Use a scratch
project with cheap tasks.

1. Start a run with two short tasks, one after the other. No notice comes
   between them; one comes at the end and says that the run finished. The
   panel, Now and `orch events` give the same reason.
2. Start a run and stop it from the panel. The notice and the panel say that it
   was stopped.
3. Start a run and kill it with `kill -9` on its pid. Within 15 seconds one
   notice says that the run died. The rail and Now show it until you start the
   next run.
4. Let a task ask a question with `orch_ask`. The notice names the task and
   does not show the question. Click it with the window closed: the window comes
   back on that task.
5. Block three tasks within 15 seconds (`orch task set --id ID --status
   blocked`): one grouped notice, and its click opens the project's tasks.
6. Set the app to Spanish and then to Portuguese and repeat step 5: the notice
   is in that language. Turn notifications off and repeat: nothing. Turn them
   on: nothing old arrives.
7. With a small budget in `budgets.yaml`, run until every provider is capped
   with work left. The panel shows one pause with the time the budget is back,
   and later one line saying that it is. With no work left the run ends at
   once.
8. With a webhook set and `watch.stall_after_s: 60`, run a task whose agent
   waits without writing. One message arrives with the task, the model, for how
   long and what it was doing. The run goes on.
9. Compare the panel's cost, for a run with a failed attempt, with that run's
   receipt.
10. Connect to a server with an older orch: its projects still show their
    blocked tasks, and a new one raises the notice of before.
