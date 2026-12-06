---
type: spec
project_id: orch
phase: 7
version: 0.1
depends_on:
  - docs/prd/002-remote-workspace.md
  - docs/arch/002-remote-workspace.md
  - specs/f6-remote-folders.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-06
title: orch on the server
---

# F7 — orch on the server

Milestone M3 of `docs/prd/002-remote-workspace.md` (FR-35..FR-42; NFR-6,
NFR-11), built as the architecture `docs/arch/002-remote-workspace.md` lays
it out (components C4 portfolio, C5 `FileTail`, C10, C12; decisions D9, D15,
D16; *Work breakdown* F7). A remote folder that is an orch project shows its
tasks, events and CI live through the dashboard the daemon serves over the
SSH connection, `orch run` is started detached on the server and stopped
through its lock, and task worktrees, the task diff and *Initialise orch*
work there.

Rules every task here follows (`.orch/knowledge/`, the arch's *Interfaces*):

- **orch.db only on its own machine (NFR-6).** The Mac never opens, copies
  or mounts a server's database; every read and write of a remote project's
  state goes through the daemon's in-process portfolio handler or an
  `orch run` on the server. No migration of orch.db is added by this plan.
- **Confinement.** A project root reaches the daemon only through `admit`
  (the folder registry); runs and init act only on admitted orch projects.
- **Processes.** Runs are started by argv (`~/.orch/bin/<key>/orch run
  --project-root <root>`), never a shell string, detached (`Setsid`, stdin
  `/dev/null`) with the login environment and `~/.orch/bin/current` first on
  `PATH` (D9, D22); a run is never the daemon's child in any way that ends
  it (D15). Stop is a signal to the pid read from the run lock, after
  checking the lock is held and the process start time matches.
- **Caps and timeouts.** HTTP bodies ≤ 8 MiB; bridge cache 200 entries /
  8 MiB per server; run output view 1 MiB with a gap marker, three logs kept
  per project; remote HTTP deadline 30 s.
- **Coded messages** in en, es and pt (`parts/remote.ts`).
- **Tests.** Test-first (review checklist rule 24). No `time.Sleep`, no
  `setTimeout` waits, no wall-clock asserts. Loopback daemon on a
  `t.TempDir()` `HOME` with `testdata/parity-project` copied in; runs use
  the engine's fake provider (`internal/engine/fake.go`) or a re-exec test
  helper so no agent runs.
- **Frontend.** Pure `src/*.ts` with sibling tests; jsdom per file.
- **Bindings.** Regenerate with `wails3 generate bindings -clean=true -ts -i`
  from `desktop/` and commit `desktop/frontend/bindings/` with any bound
  change; never by hand.

Checks. Root module: `go test -race ./internal/workspace/...
./internal/state/... ./internal/cli/...` and `make lint` (the local verify
runs only the desktop commands; a root-module task runs these itself).
Desktop: `cd desktop && CGO_ENABLED=0 go test -tags purego ./...`, `go vet`
for darwin and linux. Frontend: `cd desktop/frontend && pnpm typecheck &&
pnpm test`.

No browser E2E package (a Wails window, as in F1–F6).

Order: F7.1 is a chain; then F7.2, F7.3, F7.4 and F7.5 run in parallel.

## F7.1 — Package: skeleton

### F7.1.T1 — The Orch seam and the daemon's portfolio

Implements the server half of C10 and C4's *Portfolio* of
docs/arch/002-remote-workspace.md: the `Orch` part of `Host` and
`types_orch.go` (`HTTPRequest`, `HTTPResponse`, `RunState`, `OutChunk`)
exactly as *Interfaces* spells them; `local/orch.go` serves `HTTP` with the
injected portfolio handler, stamping `RemoteAddr = 127.0.0.1:0`, `Host =
localhost`, no `Origin` and no relay headers, so the operator gate
(`internal/dashboard/steerroutes.go:51-70`, `tunnelroutes.go:125-154`)
admits the IDE's writes as it does locally, and answering an ETag (a hash
of the body) and `NotModified` for a matching `IfNoneMatch`; the cli injects
`cli.PortfolioHandler(ctx, folders, warn)` as `daemon.Options.Portfolio`
(no `daemon` → `cli` import), reopened when `folders.sync` changes the
registry; `handlers_orch.go` serves `orch.http` and declares the `orch.init`
stub; `handlers_runs.go` declares the `run.*` stubs (`remote.protocol`
until F7.2). FR-35, FR-41, NFR-2, NFR-6.

Rules: orch.db opened only here, on the server; no TCP listener; bodies
≤ 8 MiB; no sleeps.

Done when: these tests pass in `internal/workspace/local/orch_test.go` (a
daemon-less local host with the portfolio of a copied
`testdata/parity-project`) — `GET /api/portfolio` lists the project; `GET
/p/<id>/api/tasks` answers its tasks; a second GET with the returned ETag
answers `NotModified` with no body; an operator write (a task note) is
admitted with the loopback stamping and refused if `Origin` is forged in;
in `internal/workspace/daemon/folders_test.go` (added case): syncing a new
project folder makes it appear in `/api/portfolio`.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: The security gate of operator writes and orch.db ownership; premium tier.
- **Dependencies**: F6.3.T2, F6.3.T4, F6.6.T1, F6.7.T2, F6.7.T4, F6.8.T2, F6.8.T3, F6.8.T4
- **Files**:
  - `internal/workspace/workspace.go`
  - `internal/workspace/types_orch.go`
  - `internal/workspace/local/host.go`
  - `internal/workspace/local/orch.go`
  - `internal/workspace/local/orch_test.go`
  - `internal/workspace/daemon/handlers.go`
  - `internal/workspace/daemon/handlers_orch.go`
  - `internal/workspace/daemon/handlers_runs.go`
  - `internal/workspace/daemon/folders.go`
  - `internal/workspace/daemon/folders_test.go`
  - `internal/workspace/wire/methods.go`
  - `internal/cli/workspace.go`

### F7.1.T2 — Remote Orch and the HTTP bridge

Implements C10's *HTTP bridge* and decision D16 of
docs/arch/002-remote-workspace.md: `remote/orch.go` over `orch.http` (30 s
deadline); `desktop/bridge.go`, mounted in `assets`
(`desktop/main.go:145-158`), turns `/r/<sid>/…` into `orch.http {method,
path, header, body, ifNoneMatch}` (bodies ≤ 8 MiB), keeps the last body per
GET URL (200 entries, 8 MiB per server) and sends `ifNoneMatch`; while the
server is not connected a GET answers the cached body with `X-Orch-Offline:
<since>` and anything else answers 503 with `remote.offline`. FR-33, FR-35,
FR-41, NFR-2, NFR-11.

Rules: no port opened anywhere; the cache bounded by the named caps; no
sleeps — the link is cut by the test.

Done when: these tests pass in `desktop/bridge_test.go` (pipe dialer, a
daemon on a temp `HOME` with `testdata/parity-project` synced) —
`/r/<sid>/api/portfolio` and `/r/<sid>/p/<id>/api/tasks` answer through the
bridge; a second identical GET is served from a 304 (the wire carried no
body); with the link cut, a GET answers the cached body with
`X-Orch-Offline` and a POST answers 503 `remote.offline`; a 9 MiB body is
refused; the cache evicts past 200 entries.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: A request bridge into the operator gate; premium tier.
- **Dependencies**: F7.1.T1
- **Files**:
  - `internal/workspace/remote/orch.go`
  - `internal/workspace/remote/client.go`
  - `desktop/bridge.go`
  - `desktop/bridge_test.go`
  - `desktop/main.go`

### F7.1.T3 — Run methods declared on Projects

Implements the `desktop/runs.go` bound methods of
docs/arch/002-remote-workspace.md (*Bound methods*): `Projects.StartRun(root)`,
`StopRun(root, now)` and `AttachRunOutput(root, from)` (emitting `run-output`
events), routed by root to the host's `Orch`, and `Projects.InitOrch`
routed by root; the bodies answer the stubs' `remote.protocol` until F7.2
and F7.3. Regenerate and commit the bindings. FR-36..FR-38, FR-42.

Rules: only this skeleton task changes these bound signatures; coded
errors.

Done when: these tests pass in `desktop/runs_test.go` — the three methods
route a qualified root to the server's client and a local root to the local
host; an unknown server id is refused; `pnpm typecheck` passes with the
regenerated bindings.

- **Model**: claude/sonnet
- **Estimate**: 1.5h
- **Reason**: Declarations and routing; standard tier.
- **Dependencies**: F7.1.T2
- **Files**:
  - `desktop/runs.go`
  - `desktop/runs_test.go`
  - `desktop/init.go`
  - `desktop/frontend/bindings/`

### F7.1.T4 — Dashboard URLs per host and the merged portfolio

Implements C12's `api.ts` of docs/arch/002-remote-workspace.md:
`projectBase(project)` gives `/p/<id>` or `/r/<sid>/p/<id>`, used by the
nine call sites that build `/p/${id}/…` today (`api.ts:83`, `taskApi.ts:7`,
`testRuns.ts:67`, `shell/TestsView.tsx:45`, `TaskActivity.tsx:27`,
`Home.tsx:42`, `Delivery.tsx:25`, `Usage.tsx:133`, `ProjectPanels.tsx:178`);
`loadAll` merges the local portfolio with each connected server's
(`/r/<sid>/api/portfolio`) with `Promise.allSettled` and a per-server
deadline, tagging rows with their server. FR-32, FR-35, NFR-14.

Rules: one slow server never holds the list; pure logic tested; no
setTimeout waits (the deadline is an injected abort signal).

Done when: these tests pass in `desktop/frontend/src/api.test.ts` —
`projectBase` of a local and a remote project; `loadAll` with one server
answering and one rejecting lists the local and the answering server's
projects, tagged by server; a server past its (injected) deadline is
skipped without delaying the rest; `rg '/p/\$\{' desktop/frontend/src`
finds only `projectBase`.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Many small call-site edits plus a merge; standard tier.
- **Dependencies**: F7.1.T2
- **Files**:
  - `desktop/frontend/src/api.ts`
  - `desktop/frontend/src/api.test.ts`
  - `desktop/frontend/src/taskApi.ts`
  - `desktop/frontend/src/testRuns.ts`
  - `desktop/frontend/src/shell/TestsView.tsx`
  - `desktop/frontend/src/shell/TaskActivity.tsx`
  - `desktop/frontend/src/shell/Home.tsx`
  - `desktop/frontend/src/shell/Delivery.tsx`
  - `desktop/frontend/src/shell/Usage.tsx`
  - `desktop/frontend/src/shell/ProjectPanels.tsx`

### F7.1.T5 — Coded messages of orch on the server in en, es and pt

Implements the copy of the codes F7 introduces
(docs/arch/002-remote-workspace.md *Coded messages*; NFR-16):
`run.already_running {pid, started}`, `run.not_running`, and
`remote.foreign_orch {path, version}` (another orch on the server's login
`PATH` that runs from outside `~/.orch/bin/current` with another version;
what it breaks and that the IDE's copy is the one it starts), in
`desktop/frontend/src/i18n/parts/remote.ts`.

Rules: en, es and pt with the same placeholders.

Done when: `pnpm typecheck` and `desktop/frontend/src/i18n/i18n.test.ts`
pass. Copy only: no other test.

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: Translation copy; standard tier.
- **Dependencies**: F7.1.T1
- **Files**:
  - `desktop/frontend/src/i18n/parts/remote.ts`

## F7.2 — Package: runs on the server

### F7.2.T1 — Start a detached run

Implements C10's *Start* of docs/arch/002-remote-workspace.md and decisions
D9 and D15: `run.start {root}` on an admitted orch project runs
`~/.orch/bin/<key>/orch run --project-root <root>` by argv, detached
(`Setsid`, stdin `/dev/null`, stdout and stderr appended to
`~/.orch/workspace/runs/<project-id>/<started>.log`, three kept per
project), with the login environment and `~/.orch/bin/current` first on
`PATH`; `run.json` beside the log records `{pid, procStart, key, root}`;
a run already holding the lock answers `run.already_running {pid, started}`
from the lock file (`internal/engine/runlock.go:51-63`) and starts nothing.
FR-36, FR-37, FR-43.

Rules: argv only; a run is never the daemon's child in any way that ends it
(the daemon exiting or upgrading leaves it running); confinement through
`admit`; tests with a re-exec helper that takes the run lock and waits on a
file, never sleeps.

Done when: these tests pass in `internal/workspace/local/runs_test.go` —
`RunStart` starts the helper in its own session with `PATH` starting with
`~/.orch/bin/current` and writes `run.json`; the log receives its output; a
second `RunStart` answers `run.already_running` with the first's pid; a
fourth log rotates out the oldest; after the daemon (or the test's host)
is closed, the run's process is still alive; a folder that is not admitted
is refused.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Detached process lifetime and the run lock; premium tier.
- **Dependencies**: F7.1.T3
- **Files**:
  - `internal/workspace/local/runs.go`
  - `internal/workspace/local/runs_test.go`
  - `internal/workspace/daemon/handlers_runs.go`

### F7.2.T2 — Stop a run through its lock

Implements C10's *Stop* of docs/arch/002-remote-workspace.md: `run.stop
{root, now}` reads the pid from the run lock, checks the lock is held
(`internal/project/steer.go:276-293`) and that the process's start time
matches (`internal/project/procstart.go`), then sends `SIGTERM` (the run
drains, `internal/engine/runner.go:782-790`); `now` signals again; no held
lock answers `run.not_running`. Runs started outside the IDE (tmux, a
service) stop the same way. FR-38.

Rules: never signal a pid whose start time does not match (a reused pid);
never signal a process group outside the run; no sleeps — wait on the
helper's exit.

Done when: these tests pass in `internal/workspace/local/runstop_test.go` —
a helper holding the lock receives `SIGTERM` and exits, and the lock is
released; `now` sends a second signal; no lock gives `run.not_running`; a
lock whose recorded start time does not match the live pid is not signalled
and answers `run.not_running`; a helper started outside `RunStart` is
stopped too.

- **Model**: claude/opus
- **Estimate**: 3h
- **Reason**: Signalling processes safely; premium tier.
- **Dependencies**: F7.2.T1
- **Files**:
  - `internal/workspace/local/runstop.go`
  - `internal/workspace/local/runstop_test.go`
  - `internal/workspace/daemon/handlers_runs.go`

### F7.2.T3 — Run output: stream.FileTail and run.attach

Implements C5's `FileTail` and C10's *Output* of
docs/arch/002-remote-workspace.md: `FileTail` reads an append-only file by
offset, starting at most 1 MiB before the end with a gap marker; `run.attach
{root, from}` tails the newest log of that project as `DATA` (bulk queue),
following appends until detached. FR-37, NFR-10.

Rules: caps named; following appends is driven by an injected notifier in
tests (no polling sleeps); events stay in the database, read through the
bridge.

Done when: these tests pass — in `internal/workspace/stream/filetail_test.go`:
a 3 MiB log read from 0 starts with a 2 MiB gap; appends after attach
arrive in order; in `internal/workspace/local/runs_test.go` (added case):
`RunAttach` on a project with two logs tails the newest.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A bounded file tail; standard tier.
- **Dependencies**: F7.2.T2
- **Files**:
  - `internal/workspace/stream/filetail.go`
  - `internal/workspace/stream/filetail_test.go`
  - `internal/workspace/local/runs.go`
  - `internal/workspace/local/runs_test.go`
  - `internal/workspace/daemon/handlers_runs.go`

### F7.2.T4 — Runs through the remote client and the desktop

Implements C6 and the desktop's `runs.go` for runs of
docs/arch/002-remote-workspace.md: `remote/runs.go` over `run.*`;
`Projects.StartRun`, `StopRun` and `AttachRunOutput` (emitting `run-output`
events `{root, offset, gap, data}`) served through the router. FR-36..FR-38.

Rules: coded errors pass through unchanged; the run state shown comes from
the dashboard (`project.RunLockHeld`), not from this call; no sleeps.

Done when: these tests pass in `desktop/runs_test.go` (pipe dialer, the
helper as the run binary) — `StartRun` on a remote project returns running
with a pid; a second answers `run.already_running`; `AttachRunOutput` emits
the helper's output as `run-output` events; `StopRun` stops it and a
following `StopRun` answers `run.not_running`.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Wiring over tested server code; standard tier.
- **Dependencies**: F7.2.T3
- **Files**:
  - `internal/workspace/remote/runs.go`
  - `internal/workspace/remote/client.go`
  - `desktop/runs.go`
  - `desktop/runs_test.go`

### F7.2.T5 — Migrations stay forward-compatible

Implements rule (3) of decision D9 of docs/arch/002-remote-workspace.md:
a test in `internal/state` fails on any migration from 018 on that drops or
renames a table or column, or adds a `NOT NULL` column without a default, so
an older `orch run` keeps working on a database a newer orch migrated; and
a knowledge rule (`kind: rule`, area `internal/state/migrations/**`) that
says why, citing D9. No migration is added. FR-14, NFR-12.

Rules: the test parses the embedded migration files; migrations 001–017 are
exempt (frozen); see the new test fail on fixtures first.

Done when: `internal/state/migrate_compat_test.go` passes on the real
migrations and fails on fixtures under
`internal/state/testdata/compat/` (a `DROP COLUMN`, a `RENAME`, an `ADD
COLUMN x TEXT NOT NULL` without default — each asserted as rejected, and an
`ADD COLUMN … NOT NULL DEFAULT ''` accepted); one new rule file exists
under `.orch/knowledge/`.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A static check and a rule note; standard tier.
- **Dependencies**: F7.1.T1
- **Files**:
  - `internal/state/migrate_compat_test.go`
  - `internal/state/testdata/compat/`
  - `.orch/knowledge/`

### F7.2.T6 — A foreign orch on the server's PATH is reported

Implements the tradeoff of decision D9 of docs/arch/002-remote-workspace.md:
at start the daemon resolves `command -v orch` in the login environment
(without `~/.orch/bin/current` prepended); when it is not under
`~/.orch/bin/` and its `--version` differs from the daemon's, `host.info`
carries the notice `remote.foreign_orch {path, version}` in
`HostInfo.Notices`, shown on the server's entry by F5.8's notices list.
FR-14, FR-43.

Rules: the lookup and the version call run by argv with a timeout, behind a
seam; nothing on the server is changed.

Done when: these tests pass in `internal/workspace/local/foreignorch_test.go`
— a fake `orch` at `/tmp/x/orch` printing another version gives the notice
with its path and version; one printing the same version gives none; none
on `PATH` gives none; a fake that hangs past the injected deadline gives
none; `host.info` carries the notice.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A probe behind a seam; standard tier.
- **Dependencies**: F7.1.T1
- **Files**:
  - `internal/workspace/local/foreignorch.go`
  - `internal/workspace/local/foreignorch_test.go`
  - `internal/workspace/daemon/handlers.go`

## F7.3 — Package: worktrees, task diff and init on the server

### F7.3.T1 — Initialise orch on the server

Implements C10's *Init* of docs/arch/002-remote-workspace.md: move the body
of `desktop/init.go:33-41` into `internal/workspace/local/init.go`, which
runs `Options.OrchBin init` by argv in an admitted folder (on the Mac the
Mac's `orch`, unchanged; in the daemon its own binary); `orch.init {root}`
in `handlers_orch.go` serves it and reopens the portfolio; `Projects.InitOrch`
routes by root. FR-42, NFR-15.

Rules: argv only; confinement through `admit`; the local path behaves as
before (`desktop/init_test.go` passes unchanged).

Done when: these tests pass — in `internal/workspace/local/init_test.go`:
init in an admitted temp folder creates `tasks.json` and `.orchestrator/`
with a test binary; a folder that is not admitted is refused; and a
loopback case in the same file: after `orch.init` through a daemon on a
temp `HOME`, the folder appears in `/api/portfolio`.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A small move plus a handler; standard tier.
- **Dependencies**: F7.1.T3
- **Files**:
  - `internal/workspace/local/init.go`
  - `internal/workspace/local/init_test.go`
  - `internal/workspace/daemon/handlers_orch.go`
  - `desktop/init.go`
  - `desktop/init_test.go`

### F7.3.T2 — Server paths qualified in results

Implements C6's *Qualification* of docs/arch/002-remote-workspace.md: every
absolute server path a result carries — `TaskWorktree.Root`,
`TaskSource.Root`, the portfolio's `root`s, `Saved.Folder` — is rewritten
with `workspace.QualifyRoot` by the remote client before it reaches the
desktop, in one helper (`remote/qualify.go`) applied in `remote/files.go`,
`remote/git.go` and `remote/orch.go` (the portfolio JSON's `root` fields).
FR-39, FR-40, FR-35.

Rules: never qualify a relative path; never double-qualify; pure helper with
table tests.

Done when: these tests pass in `internal/workspace/remote/qualify_test.go` —
a worktree list and a task source come back with `remote://<sid>/…` roots; a
portfolio body's `root` fields are qualified and the rest of the JSON is
byte-identical; an already qualified root is unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A pure rewrite helper; standard tier.
- **Dependencies**: F7.1.T3
- **Files**:
  - `internal/workspace/remote/qualify.go`
  - `internal/workspace/remote/qualify_test.go`
  - `internal/workspace/remote/files.go`
  - `internal/workspace/remote/git.go`
  - `internal/workspace/remote/orch.go`

### F7.3.T3 — Remote project worktrees and task diff, end to end

Implements FR-39 and FR-40's acceptance through the loopback daemon
(docs/arch/002-remote-workspace.md C2 worktrees and task diff on the
server): with a real git project synced on the daemon and a task worktree
`<P>.worktrees/T1` on branch `orch/T1`, through the remote client: the
worktree is listed, opened, read and its Source Control status shown; a
terminal opened in it prints its `pwd` and reattaches after a cut link; the
task diff lists the changed files and serves both sides of one.

Rules: no new production code unless the test exposes a gap (then fix it
in the file the test points at and say so in the PR); git through `runGit`;
isolated `HOME`; no sleeps.

Done when: `internal/workspace/daemon/remote_project_test.go` passes with
those cases, plus a worktree of a project not in the registry refused.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Integration tests over finished parts; standard tier.
- **Dependencies**: F7.3.T1, F7.3.T2
- **Files**:
  - `internal/workspace/daemon/remote_project_test.go`

### F7.3.T4 — Worktrees of a remote project in the shell

Implements the tradeoff of decision D2 for `src/worktrees.ts:13-15` of
docs/arch/002-remote-workspace.md: the worktree path check works on
qualified roots (by suffix, host kept), and the Worktrees list opens a
remote task's worktree with its qualified root and host label. FR-39.

Rules: pure logic in `worktrees.ts` with its test; thin component.

Done when: these tests pass in `desktop/frontend/src/worktrees.test.ts` —
`remote://ab12cd34/srv/app.worktrees/T1` is recognised as task `T1` of
`remote://ab12cd34/srv/app`; a worktree of the same path on another server
is not; the local cases pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A pure path rule; standard tier.
- **Dependencies**: F7.3.T2
- **Files**:
  - `desktop/frontend/src/worktrees.ts`
  - `desktop/frontend/src/worktrees.test.ts`
  - `desktop/frontend/src/shell/Worktrees.tsx`

## F7.4 — Package: orch pages and runs in the shell

### F7.4.T1 — Copy for the run panel and remote projects

Implements the copy of C12's run panel and project labels of
docs/arch/002-remote-workspace.md (NFR-16): *Start run*, *Stop run*, *Stop
now*, running / stopped / finished states, "started outside the IDE", the
output's skipped marker, the offline marking of task lists and pages, in en,
es and pt in `desktop/frontend/src/i18n/parts/remote.ts`.

Rules: en, es and pt with the same placeholders; the only F7.4 task that
edits `parts/remote.ts`.

Done when: `pnpm typecheck` and `desktop/frontend/src/i18n/i18n.test.ts`
pass. Copy only: no other test.

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: Translation copy; standard tier.
- **Dependencies**: F7.1.T5
- **Files**:
  - `desktop/frontend/src/i18n/parts/remote.ts`

### F7.4.T2 — Run panel state

Implements the pure `runs.ts` of C12 of docs/arch/002-remote-workspace.md:
the panel's state from the dashboard's run state (running, also when
started elsewhere) and the `run-output` events (offset, gap marker, a 1 MiB
view), which buttons are offered (*Start run*, *Stop run*, then *Stop now*
after a first stop), and the offline refusal through `canAct`. FR-36..FR-38,
FR-33.

Rules: pure module with its sibling test; no timers.

Done when: these tests pass in `desktop/frontend/src/runs.test.ts` — a
running project offers *Stop run* and, after it, *Stop now*; an idle one
offers *Start run*; a run started outside the IDE shows as running; a gap
event inserts the marker; output past 1 MiB keeps the last 1 MiB; an
offline server refuses with `remote.offline`.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Pure state logic; standard tier.
- **Dependencies**: F7.1.T3, F7.1.T4
- **Files**:
  - `desktop/frontend/src/runs.ts`
  - `desktop/frontend/src/runs.test.ts`

### F7.4.T3 — The run panel

Implements C12's run panel of docs/arch/002-remote-workspace.md over
`runs.ts`: shown for remote projects on the tasks view, calling
`Projects.StartRun`, `StopRun` and `AttachRunOutput`, rendering the output
with its gap marker and coded refusals (`run.already_running`). FR-36..FR-38.

Rules: thin component; jsdom per file; `findBy*`, no setTimeout waits.

Done when: these tests pass in `desktop/frontend/src/shell/RunPanel.test.tsx`
(jsdom, bound calls mocked) — *Start run* calls `StartRun` and shows
running; a `run.already_running` refusal shows its text naming the pid;
`run-output` events render in order with the marker; *Stop run* then *Stop
now* call `StopRun` with `now` false then true.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: UI over a tested state module; standard tier.
- **Dependencies**: F7.4.T1, F7.4.T2
- **Files**:
  - `desktop/frontend/src/shell/RunPanel.tsx`
  - `desktop/frontend/src/shell/RunPanel.test.tsx`
  - `desktop/frontend/src/shell/Tasks.tsx`

### F7.4.T4 — Remote projects labelled, and read-only while offline

Implements C12's project labels and FR-33 for projects of
docs/arch/002-remote-workspace.md: projects in the sidebar and home carry
their host label; while a server is offline its task lists and task pages
show the last data with the offline marker (`X-Orch-Offline` from the
bridge) and operator actions (stop, note, answer, status, accept, config)
are refused with the offline message before any request. FR-31, FR-33,
FR-35, FR-41.

Rules: thin components over `servers.ts`'s guard; jsdom per file.

Done when: these tests pass in
`desktop/frontend/src/shell/TaskPage.offline.test.tsx` (jsdom) — a remote
task page with an offline server shows the marker and refuses *Stop and
hold* with the coded message without a fetch; a remote project in the
sidebar shows its server name; local projects are unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: UI over tested guards; standard tier.
- **Dependencies**: F7.4.T3
- **Files**:
  - `desktop/frontend/src/shell/Tasks.tsx`
  - `desktop/frontend/src/shell/TaskPage.tsx`
  - `desktop/frontend/src/shell/TaskPage.offline.test.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/Home.tsx`

## F7.5 — Package: notifications, tray and idle traffic

### F7.5.T1 — Notifications and the tray for remote projects

Implements C10's *Notifications and tray* of
docs/arch/002-remote-workspace.md and the PRD's *Assumptions* (the same as
local): `desktop/watch.go`'s 15 s loop also reads `/r/<sid>/api/portfolio`
of each connected server through the bridge (a 304 when nothing changed)
and feeds the same `changes` and `trayLabel` (`desktop/watch.go:54-92`), with
rows keyed by server; nothing is raised for an offline server, and its
changes are raised on reconnect. FR-35.

Rules: the loop's clock injected; no sleeps; local behaviour unchanged.

Done when: these tests pass in `desktop/watch_test.go` — a remote task that
becomes blocked raises one notice naming its server; the same task id on two
servers are two rows; an offline server raises nothing and its change is
raised after reconnect; the tray label counts remote and local together;
the existing cases pass.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Extending a tested loop; standard tier.
- **Dependencies**: F7.1.T3
- **Files**:
  - `desktop/watch.go`
  - `desktop/watch_test.go`

### F7.5.T2 — Idle traffic stays under the budget

Implements NFR-11's deterministic proxy of
docs/arch/002-remote-workspace.md: a test counts the bytes on the wire for N
poll cycles (the page's 10 s portfolio and tasks polls and the tray's 15 s
loop) of a 100-task fixture project with nothing changing, plus the 5 s
pings, and asserts the total for 5 minutes' worth of cycles is under 1.5 MB
(5 KB/s), with no clock.

Rules: no wall clock — cycles are driven directly; the fixture is generated
in the test.

Done when: `desktop/idle_test.go` passes and reports the counted bytes per
cycle in its log.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A counting test; standard tier.
- **Dependencies**: F7.5.T1
- **Files**:
  - `desktop/idle_test.go`
