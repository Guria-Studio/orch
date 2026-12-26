---
type: spec
project_id: orch
phase: 27
version: 0.1
depends_on:
  - desktop/README.md
  - docs/SPEC-FORMAT.md
  - docs/arch/002-remote-workspace.md
  - specs/f25-desktop-keeps-your-work.md
  - specs/f26-runs-that-speak-up.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-25
title: Fresh files, trusted runs
---

# F27 — Fresh files, trusted runs

Four gaps, all confirmed in the code of `develop` at 36fbc5ee:

1. **Every file call reads the whole portfolio.** `Projects.portfolioRoots`
   (`desktop/files.go`) asks the `/api/portfolio` handler only to learn folder
   names, and `Admit` (`internal/workspace/local/admit.go`) asks for them on
   each file, git, search and run call. Each portfolio row reads the project's
   whole event log twice: once in `loadView` (`internal/dashboard/view.go`),
   which the row does not need, and once in `AllEvents(ctx, 1)`.
2. **An open file goes stale.** `TextView` (`shell/Files.tsx`) reads a file once
   per root and path, and the tree lists a folder once. While an agent edits,
   the window shows the past. Saving is already safe: `Files.Write` refuses when
   the file changed.
3. **A run executes a repository's commands without a question.** `StartRun`
   (`desktop/runs.go`) starts `orch run` at once, and the project's config can
   name shell commands. Chats do ask (`desktop/agenttrust.go`).
4. **A spec header with `:` is swallowed.** The parser
   (`internal/atomize/parse.go`) accepts only dashes, so the header
   `F1.1.T2: Title` is not a task and its fields overwrite the task above it,
   with no warning.

Decisions (taken by the architect; a task does not reopen them):

- **D1. Admitted folders live in memory**, one list per installed portfolio
  handler. A folder the person did not add is still refused, and a removed one
  is refused at once. The daemon keeps its own registry unchanged.
- **D2. The last event is a bounded read**, newest by time among the last rows
  by id, with its limit written down.
- **D3. Watching is polling what is on screen**, through the workspace seam.
- **D4. A clean tab reloads in place; a tab with unsaved text gets a banner**
  with *Compare*, *Reload* and *Keep mine*. A deleted file says so. Nothing
  runs while the window is hidden or the tab is not shown.
- **D5. The first run of a project shows its commands and asks.** The answer is
  kept per folder with a hash of those commands. The check is in Go. Runs
  started from a terminal are not affected.
- **D6. A header the parser cannot read is reported**, never merged into the
  task above it, and `:` is accepted as a separator.

**Why polling and not file events (D3).** No file-watching library is in any
`go.mod` of the repository. On macOS a kqueue watcher holds one open descriptor
per directory and per file, which grows with the tree and not with what is
shown; FSEvents needs cgo or a purego binding of our own, and the desktop builds
without cgo in CI. A watcher would also need its own process side on a server
and a subscription over the wire. What the window must keep fresh is small: the
file tabs that are shown (one per pane) and the folders that are expanded. One
call every 2 seconds that stats those files and lists those folders costs
little, needs no dependency, works for a server's folder through the same seam,
and stops when nothing is shown. The answer of that call is the batched, capped
"files changed" message, with relative paths; nothing is emitted from Go. If a
later phase needs whole-tree events, it can fill the same contract from a
watcher.

**Contract of the fresh call** (F27.2.T1 writes it, F27.2.T2 and F27.2.T3 use
it). A method of `workspace.Files`, `Fresh(ctx, root string, req FreshRequest)
(FreshResult, error)`, with the types in `internal/workspace/types_files.go`:

    FreshRequest { Files []FreshFile `files`; Dirs []FreshDir `dirs` }
    FreshFile    { Path string `path`; Version string `version`; Stamp string `stamp` }
    FreshDir     { Path string `path`; Stamp string `stamp` }   // "" is the folder itself
    FreshResult  { Files []FreshFileChange `files`; Dirs []FreshDirChange `dirs`; Truncated bool `truncated` }
    FreshFileChange { Path, Stamp, Version string; Gone bool }  // json: path, stamp, version, gone
    FreshDirChange  { Path, Stamp string; Gone bool }           // json: path, stamp, gone

- The answer holds only the items whose stamp differs from the one sent. A
  caller with no stamp yet sends "" and always gets an answer for that item.
- The page keeps and sends back a stamp without reading it, except for a
  trailing `~`. A file's is its modification time in nanoseconds and its size.
  When the file was modified less than `freshSettle` (2 s) before the clock of
  the side that holds it, the stamp ends in `~`: two edits of the same
  size can share a modification time, so an unsettled stamp never equals the
  settled one and the bytes are compared once more.
- When a file's stamp differs, `Version` is `local.FileVersion` of its bytes if
  it is at most `MaxRead`, else "". So a `touch` answers with the same version.
- A folder's stamp is a hash of its listing: names and the folder flag, `.git`
  left out, as `List` does. A folder with more than `maxFreshEntries` (5000)
  entries is stamped by its modification time instead, with the same `~` rule.
- One bad item never fails the call: a missing file or folder is `Gone`; a path
  that leaves the folder, or one that cannot be read, is left out.
- Caps: `MaxFreshFiles` (32) and `MaxFreshDirs` (256) per call, `freshTimeout`
  (5 s) in all. Items past a cap or past the time are not looked at, and
  `Truncated` says so. A server's call is also bounded by `fileDeadline`.

**Contract of the run question** (F27.3.T1 and F27.3.T2). `RunCommand { Key,
Command string }` (json `key`, `command`). The hash is the hex sha256 of the
JSON of the ordered list. It travels in the context, as the agent command does:
`workspace.WithTrustedRun(ctx, hash)` and `workspace.TrustedRun(ctx) string`.
The refusal is `run.untrusted_commands {folder, hash, commands}`, where
`commands` is the JSON of the list. A list that cannot be read, or whose JSON
is over `maxRunCommandBytes` (64 KiB), is `run.commands_unknown {folder,
detail}`: orch does not run what it cannot show.

**What a project's own files make a run execute.** The complete list (every
`exec.Command` of the repository was checked). All of it comes from
`.orchestrator/config.yaml`, or from a `dashboard.yaml` at the project root,
which `config.Load` merges:

- `verify.commands[]`, `verify.e2e[]`, `verify.app.start`, `verify.app.stop`,
  and `verify.app.url`, which a shell expands (`internal/verify/verify.go`);
- with `verify.enabled` and no `verify.commands`, the checks `ci.Detect` finds
  (`internal/ci/detect.go`): install, lint, typecheck, test and build of each
  package. It looks in each task's worktree, a checkout of the whole repository
  at `dispatch.base_branch` or at a freshly fetched `origin/<base>`, and not in
  the project folder: what it will find cannot be known before the run;
- `dispatch.worktree_setup` (`internal/worktree/lifecycle.go`);
- `semantic_checks[].run` of a rule of kind `command` whose mode is not `off`
  (`internal/collide/uniquekey.go`);
- `acp.agents.<id>`, for a route with `backend: acp` (`internal/cli/acp.go`).

`github.test_command` is only written into a CI file and is not in the list.
Neither is an ACP agent of orch's own registry that a route names without an
`acp.agents` entry: its command is orch's, with a fixed version. F27.3.T2 writes
that limit down.

Rules every task here follows:

- **Seam first.** A bound method goes through `Files.router.folder` or
  `Projects.runOrch` and `local.Admit`; a new seam method is also in
  `internal/workspace/remote`, `internal/workspace/wire/methods.go` and
  `internal/workspace/daemon`, and `remote/unfilled.go` implements it.
- **Coded errors and words.** Every new text a person reads in the window
  exists in en, es and pt in `desktop/frontend/src/i18n/parts/`. A
  `workspace.NewCoded("x.y")` needs `code.x.y` there in the same PR
  (`TestSeamCodesAreTranslated`, `internal/workspace/codes_test.go`).
- **Bindings.** After a change to a bound method or type, run in `desktop/` the
  command CI checks with (`.github/workflows/desktop.yml`): `CGO_ENABLED=0
  wails3 generate bindings -f '-tags purego -buildvcs=false
  -gcflags=all="-l"' -clean=true -ts -i`, and commit
  `desktop/frontend/bindings/`. Never edit it by hand.
- **Budget.** The main entry stays within
  `desktop/frontend/scripts/chunk-budget.mjs`. A task that goes over moves code
  to a lazy chunk first; the limit is raised only in a PR that says why.
- **Tests.** Test-first (review checklist rule 24): each task's tests are
  written and seen failing before the code, and the PR says so. No
  `time.Sleep` and no wall clock in an assertion: inject the clock
  (`local.Options.Clock`), the scheduler (`Scheduler`, `src/toasts.ts`) or a
  channel. Frontend logic is in pure `src/*.ts` modules with sibling tests;
  component tests start with `// @vitest-environment jsdom` and mock the
  bindings.
- **No new dependency**, in Go or in the page.
- **Never open the app** to check a task: that is the maintainer's *Manual
  check* at the end of this file.

Checks. Go: `go test ./internal/... -race` for the packages touched, `make
lint`, and for `desktop/` `cd desktop && CGO_ENABLED=0 go test -tags purego
./...`. Frontend: `cd desktop/frontend && pnpm install --frozen-lockfile &&
pnpm typecheck && pnpm test` (there is no `pnpm lint` in that package). A task
marked *main entry* also passes `cd desktop/frontend && pnpm build && node
scripts/chunk-budget.mjs` and states the delta in its PR.

No browser E2E package (a Wails window, as in F1–F20).

Order: F27.1.T1, F27.2.T1, F27.2.T2, F27.2.T3, F27.2.T4 are a chain.
F27.1.T2, F27.3.T1 and F27.4.T1 depend on nothing in this phase; F27.3.T1 can
start at once. F27.3.T2 comes last: it needs F27.3.T1 and shares `desktop/README.md` with
F27.2.T4.

**Other phases on the same files.** F25 (*The desktop keeps your work*) edits
`desktop/projects.go`, `desktop/frontend/src/editor.ts`, `shell/Files.tsx`,
`shell/FileEditor.tsx`, `i18n/parts/files.ts` and the bindings, and makes drafts
survive a restart. F27.1.T1 and, through it, F27.2.T1 to F27.2.T4 and F27.3.T2
start after the last task of F25; read those files as F25 left them. F26
(*Runs that speak up*) goes first where both edit a file: F27.1.T2
(`internal/state/`, `internal/dashboard/`) and F27.4.T1 (`docs/CLI.md`) wait for
F26.3.T1, F27.2.T1 (bindings, `desktop/README.md`) waits for F26.4.T3, and
F27.3.T2 (`internal/workspace/local/runs.go`, `RunPanel.tsx`,
`parts/runfeed.ts`) waits for F26.4.T2.

## F27.1 — Package: cheap admission

### F27.1.T1 — The admitted folders are kept in memory, one list per portfolio handler

`Projects.portfolioRoots` (`desktop/files.go`) sends a GET to the portfolio
handler on every call, only to read folder names (D1). Keep the answer.

Why one list per handler is enough, confirmed in the code: `NewPortfolio`
(`internal/dashboard/portfolioserver.go`) fixes which roots are projects and
which are unavailable when it is built, and `handlePortfolio` always lists
exactly those. A project whose database cannot be read is still a row of
`projects`. So the two lists change only when the handler does, and every such
change (start, `Add`, `Remove`, `InitOrch`, and `Clone` and `CreateNew` through
`Add`) goes through `Projects.install` in `desktop/projects.go`.

Add a small type in `desktop/files.go`, say `servedRoots`, that holds the
handler, a mutex, and the two lists once they are known. `install` creates a new
one for the handler it installs and swaps both under the same `p.mu` lock, so no
call can see the new handler with the old list. `portfolioRoots` takes the
current one and asks its handler at most once; callers that arrive while the
first request runs wait for it and share its answer. It returns copies
(`slices.Clone`), because `folders()` appends to the first list.

A failed answer (a status other than 200, or a body that does not decode) gives
no folders, as today, and is not kept: the next call asks again. With no handler
there are no folders. Do not add a timer or an expiry. Do not change
`internal/workspace/local/admit.go` or the daemon's registry: `Admit` still
opens the folder on each call, so one that vanished from the disk still fails.
Correct the comment of `portfolioRoots`. Nothing a person sees changes, so there
is no README text.

Done when: these tests pass and were seen failing first —
in `desktop/files_test.go`, with a counting fake handler given to `install`:
fifty calls of `p.roots` and `p.folders` make one request; twenty concurrent
first calls make one request and all get the same lists (under `-race`);
appending to a returned list does not change the next answer; a handler whose
first answer is a 500 gives no folders and is asked again on the next call;
in `desktop/files_test.go`, with real folders: after `Remove`, the next
`Files.List` of that folder is refused with `files.not_added`; after `Add`, the
new folder is listed at once; a folder nobody added is refused; after a second
`install`, a root only the first handler served is refused.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A small cache with one invalidation point already in place; the care is in the lock and the failed answer.
- **Dependencies**: F25.4.T2
- **Files**:
  - `desktop/files.go`
  - `desktop/files_test.go`
  - `desktop/projects.go`

### F27.1.T2 — A portfolio row reads its last event without the event log

One portfolio row reads the whole event log twice (D2): `portfolioRow`
(`internal/dashboard/portfolio.go`) calls `loadView`, which reads
`AllEvents(ctx, 0)`, and then `AllEvents(ctx, 1)`, which reads and sorts every
event to return one. Remove both reads.

**The query.** In `internal/state/events.go` add `(b *SQLite) LastEvent(ctx
context.Context) (Event, bool, error)`: the newest event of the project, false
when it has none. It reads the last `lastEventTail` (200) rows by id and picks
the newest by `ParseTS`, the higher id winning a tie, as the stable sort of
`AllEvents` does. `ts` must not be compared as text in SQL: the comment of
`AllEvents` says why. Write the limit in the doc comment: an event whose time is
the newest but whose id is more than 200 rows back (a JSONL import in a strange
order, a clock that jumped) is not found, and the newest of the tail is
answered instead. `AllEvents` stays as it is for its other callers.

Watch the query plan. With `WHERE project_id = ? ORDER BY id DESC LIMIT ?`
SQLite picks `idx_events_project_ts`, reads every row of the project and sorts
them in a temporary b-tree, so the limit saves nothing. `FROM events NOT
INDEXED` walks the primary key backwards and stops at the limit. A project's
database holds one project, so the filter on `project_id` does not make that
walk long.

Add `LastEvent` to `Backend` (`internal/state/backend.go`) and to `StateReader`
(`internal/dashboard/server.go`), and to the test fakes the compiler then names
(`fakeState` in `internal/dashboard/readroutes_test.go` is one; its `LastEvent`
answers the last of its events and has its own error field).

**The view.** Split `loadView` (`internal/dashboard/view.go`). A new
`loadTasks(ctx) (projectView, error)` fills what does not come from events:
`ProjectName`, `Phases`, `Tasks` (from `project.Definitions` and
`project.Hydrate`) and `Summary`. `loadView` starts from it and adds the rest,
with the same results and the same error texts as today. `portfolioRow` calls
`loadTasks`; it uses only the name, the tasks and the summary. Then it calls
`LastEvent` for `LastEvent` of the row. A failed read there is logged and leaves
that section empty, as the function's own rule says; an unreadable event log no
longer makes the whole row unavailable, which that rule already asked for. The
row's JSON does not change.

F26.3.T1 added `needs_attention` and `run` to this row before you: keep both,
and take what they need from `LastEventByTask`, which the row already calls, and
from `loadTasks`, not from `loadView`.

Done when: these tests pass and were seen failing first —
in `internal/state/events_test.go`: `LastEvent` equals the one event of
`AllEvents(ctx, 1)` on a log with mixed timestamp spellings (`Z`, `+00:00` and
`+02:00`; the raw inserts of `internal/state/timestamps_test.go` are the model),
on events inserted out of time order within the tail, and on two events with the
same time (the higher id); an empty project answers false; another project's
events in the same file are not seen; a newest time more than `lastEventTail`
ids back is not found, which the test names as the stated limit; the plan of the
query (`EXPLAIN QUERY PLAN`) has no `TEMP B-TREE`;
in `internal/dashboard/portfolio_test.go`: a portfolio request makes no
`AllEvents` call; the row's last event is the one `LastEvent` answers; a failing
`LastEvent` leaves `last_event` empty and the counters right; a failing
`AllEvents` does not make the row unavailable;
and `TestPortfolioRowUsesTheSameNumbersAsTheProject` and
`TestPartialReadKeepsTheCounters` still pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One query with a known trap and a mechanical split of a loader; the tests against the old answer keep it honest.
- **Dependencies**: F26.3.T1
- **Files**:
  - `internal/state/events.go`
  - `internal/state/events_test.go`
  - `internal/state/backend.go`
  - `internal/dashboard/server.go`
  - `internal/dashboard/view.go`
  - `internal/dashboard/portfolio.go`
  - `internal/dashboard/portfolio_test.go`
  - `internal/dashboard/readroutes_test.go`

## F27.2 — Package: fresh files

### F27.2.T1 — One call says which of the shown files and folders changed

Build the *Contract of the fresh call* of this phase's preamble, end to end, on
both sides of the seam (D3). Nothing in the page uses it yet.

- Types in `internal/workspace/types_files.go` and the method in the `Files`
  interface of `internal/workspace/workspace.go`, with doc comments that state
  the caps.
- The local side in a new file, `internal/workspace/local/fresh.go`: `(f Files)
  Fresh`. It calls `f.Admit` once and works on the `os.Root` it returns, so a
  symlink or a `..` cannot leave the folder. Clean each path with `CleanRel`
  (the root is allowed for a folder and not for a file). Read a folder with
  `ReadDir(maxFreshEntries+1)` to learn that it is too large without reading it
  all. Read a file with a limit of `MaxRead`+1 bytes, since it can grow between
  the stat and the read. A path that names a folder in `Files`, or a file in
  `Dirs`, is `Gone`. Take the time from `Options.Clock` when it is set. Check
  the context between items, and stop at `freshTimeout`.
- The server's side: `MethodFilesFresh = "files.Fresh"` in
  `internal/workspace/wire/methods.go`, its handler in
  `internal/workspace/daemon/handlers_files.go` with `filesCall` and a params
  struct `{root, req}` like `filesTransferParams`, the client's method in
  `internal/workspace/remote/files.go` with `fileCall`, and the refusal in
  `internal/workspace/remote/unfilled.go`.
- The bound method `Files.Fresh(root string, req workspace.FreshRequest)
  (workspace.FreshResult, error)` in `desktop/files.go`, written like
  `Files.Read` beside it. Regenerate the bindings. The page imports the types
  from `src/models.ts`, which already re-exports the workspace's models.

`Files` and `Dirs` of the result are never null: an empty list is `[]`. A folder
that was not added is refused for the whole call with `files.not_added`, as
every other file method does.

Done when: these tests pass and were seen failing first —
in `internal/workspace/local/fresh_test.go` (temp folders, an injected clock,
modification times set with `os.Chtimes`): a file sent without a stamp is
answered with its version and stamp; sent back with that stamp it is not
answered; a changed file is answered with the version `Read` gives; a `touch`
answers a new stamp and the same version; two edits of the same size and the
same modification time are both reported, because the first stamp was unsettled;
a file over `MaxRead` has version "" and a stamp that changes with it; a deleted
file is `Gone`; a folder's stamp changes when an entry is added, removed or
renamed and not when a file inside changes; `.git` does not count; a folder over
`maxFreshEntries` is stamped by its time; `../x`, an absolute path and a symlink
out of the folder are left out and the rest is answered; 33 files answer 32 and
`Truncated`; a context that is already done answers `Truncated` with no items;
a folder nobody added is refused;
in `internal/workspace/daemon/files_remote_test.go`: the client's `Fresh` on a
synced folder reports a file changed on the server, and refuses a folder that is
not synced;
in `desktop/files_test.go`: the bound method answers for a local folder.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: A contract three later tasks depend on, with confinement, clock resolution and caps to get right on both sides of the wire.
- **Dependencies**: F27.1.T1, F26.4.T3
- **Files**:
  - `internal/workspace/workspace.go`
  - `internal/workspace/types_files.go`
  - `internal/workspace/local/fresh.go`
  - `internal/workspace/local/fresh_test.go`
  - `internal/workspace/wire/methods.go`
  - `internal/workspace/daemon/handlers_files.go`
  - `internal/workspace/daemon/files_remote_test.go`
  - `internal/workspace/remote/files.go`
  - `internal/workspace/remote/unfilled.go`
  - `desktop/files.go`
  - `desktop/files_test.go`
  - `desktop/frontend/bindings/`

### F27.2.T2 — The window asks every two seconds, and expanded folders follow the disk

Write the page's one poller over `Files.Fresh` (the *Contract of the fresh call*
in the preamble) and use it for the file tree (D3, D4). Main entry: marked.

**`src/fileWatch.ts`** (new, pure). `createFileWatch({ fresh, scheduler,
visibility })`, where `fresh(root, req)` is the bound call, `scheduler` is the
`Scheduler` of `src/toasts.ts` and `visibility` is `{ visible(): boolean;
onChange(fn): () => void }` over `document.visibilityState` and
`visibilitychange`; plus the window's one instance, `fileWatch`. It has two
methods, and each returns how to stop:

- `watchDir(root, path, onChanged)`;
- `watchFile(root, path, held, on)`, where `held()` is the version the tab shows
  now and `on` gets `"changed"` or `"gone"`. F27.2.T3 uses it; build and test it
  here.

Rules:

- One timer for the window: a tick every `FRESH_POLL_MS` (2 000). A tick makes
  one call per root with something registered, and never a second one for a root
  whose call has not answered.
- With nothing registered, or with the window hidden, there is no timer. When
  the window becomes visible, or the first item is registered, it asks at once.
  A second registration for the same path shares the item.
- At most `FRESH_FILES` (32) files and `FRESH_DIRS` (256) folders per call, the
  same numbers as in Go. Past them, each tick takes the next ones in turn, so
  every item is asked about.
- A failed call, or a `fresh` that throws, is no change and no toast: that root
  is asked again after `FRESH_RETRY_MS` (10 000).
- A folder's stamp is kept as soon as it is answered, and `onChanged` is called.
  The first answer for a folder (it had no stamp) also calls it, so a change
  between its listing and the first poll is not lost. `gone` for a folder calls
  nothing: its parent's change removes the row.
- For a file, the answer is `"changed"` when its version differs from `held()`.
  Its stamp is kept only once `held()` equals the answered version, so a read
  that failed is tried again at the next tick. When `held()` is "" (an image, a
  file over 1 MB) the first stamp is the starting point and a different one is
  `"changed"`; a trailing `~` is ignored in that comparison.
- `"gone"` is said once, after two answers in a row, because many tools save by
  writing a new file and renaming it. A file that comes back is `"changed"`.
- An answer for an item that was unregistered meanwhile is dropped.

**The tree** (`shell/Files.tsx`). Each mounted `Level` registers its folder
while `online` is true and stops when it unmounts; so a folded folder, search
results and another right-panel tab cost nothing, and an offline server is not
asked. When its folder changed, that `Level` alone calls `Files.List` again: no
spinner, no call to `reading` (the Refresh button does not move), and an equal
listing keeps the old array so nothing renders again. A poll's listing that
fails keeps the last listing on screen. What is open, selected and focused, and
a name being typed, stay. Do not add an element with `role="status"`: a test of
the drag and drop asserts there is none.

README, *Use* item 5: the expanded folders follow the disk within about two
seconds while the window is visible.

Done when: these tests pass and were seen failing first —
in `src/fileWatch.test.ts` (fake scheduler, visibility and `fresh`): registering
a folder asks at once and then every 2 000 ms; two roots make two calls per tick
and two folders of one root make one; a call that has not answered is not
doubled; hiding the window stops the timer and showing it asks at once; removing
the last item stops the timer; a rejected call waits 10 000 ms and shows
nothing; a `fresh` that is not a function is a failed call; 300 folders are all
asked about within two ticks; the second answer carries the stamp of the first;
a file whose answered version equals `held()` says nothing; a different version
says `"changed"`, again at the next tick while `held()` has not moved, and no
more once it has; one `gone` answer says nothing, two say `"gone"` once; with
`held()` "" the stamps `5:10~` and `5:10` are the same file and `6:10` is a
change; an answer after unregistering calls nothing;
in `src/shell/Files.fresh.test.tsx` (the mocks of `Files.refresh.test.tsx` plus
`Fresh`, fake timers): a file created in an expanded folder appears with no
click and only that folder is listed again; a folded folder is not in the
request; the Refresh button does not spin; the selection and an open rename
field with its text survive; a failed listing keeps the rows; an offline
server's folder is not asked;
and `Files.refresh`, `Files.dnd`, `Files.keys`, `Files.select` and
`Files.offline` tests still pass.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A pure module with every rule written here and a table of tests, plus one small change in an existing component.
- **Dependencies**: F27.2.T1
- **Files**:
  - `desktop/frontend/src/fileWatch.ts`
  - `desktop/frontend/src/fileWatch.test.ts`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/Files.fresh.test.tsx`
  - `desktop/README.md`

### F27.2.T3 — An open file follows the disk and never loses unsaved text

Make the shown file tab fresh with `fileWatch.watchFile` of F27.2.T2 (D4). Only
each pane's active tab is mounted (`viewFor` in `src/App.tsx`), so a tab that is
not shown is not watched, and one that is shown again reads its file again as
today. `App.tsx` does not change. Main entry: marked.

**`TextView`** (`shell/Files.tsx`) registers its file once it is read, while the
root can be reached (`bufferLocked` of `src/editor.ts` is false, or there is no
`servers`). A tab that shows only its saved draft, because its file could not be
read (a server offline at start, F25), is read again as soon as its root can be
reached, and then registered; until that read answers it keeps the text and the
reason above it. `held()` is the version of the `file` it holds. On `"changed"` it
calls `Files.Read` and gives the answer to `setFile`, with no spinner and
without remounting the editor. It drops the answer when the held version changed
while it was reading (a save landed). A read that fails changes nothing; the
poller asks again. On `"gone"` it keeps the text and sets a `gone` flag, cleared
by the next good read. The markdown reader and the read-only view of a large
file show the new text and keep their scroll position; when the file is gone
they show the line `files.editor.gone` above it. A file that is now binary or
too large follows the rule F25 gave the same case at opening: with unsaved text
the editor stays, with the reason above it; without, the read-only view.

**`src/editor.ts`** gets the decision, pure: `diskEvent(doc: Doc, disk: {
version: string; gone: boolean }, dirty: boolean): "none" | "reload" |
"changed" | "gone"`. While a save is running, or its conflict is on screen, it
is `"none"`; the save's own answer decides. A gone file is `"gone"`. The version
the document already has, or an unknown one (""), is `"none"`. Else it is
`"changed"` when dirty and `"reload"` when not.

**`FileEditor`** (`shell/FileEditor.tsx`) takes `file` and a new `gone` prop and
acts when either changes, when a save ends, and once when it mounts, so a draft
kept from before (F25 restores them after a restart) whose `base` is not the
version on disk shows the banner at once. Dirty is read from the model at that
moment (`savedAlt`), not from state. After a save, `onDisk` gives `TextView` the
new version in the same step; that must not count as a change.

- `"reload"`: save the view state, set the model's text to `file.text`, restore
  the view state, and set the document's version. Cursor, selection, scroll and
  folds stay. `check` must not run while the text is being set: it would write a
  draft (to disk, after F25) and flash the unsaved dot. Use the same helper in
  the existing `reload`. The undo history of a clean tab starts again; say so in
  a comment.
- `"changed"`: a banner, `files.editor.changed` (en "This file changed on disk.
  Your unsaved changes are still here."), with *Reload*, which is the existing
  `reload`, and *Keep mine*. *Keep mine* makes the version on disk the one the
  document and its draft are based on: the text stays, still unsaved, and the
  next ⌘S replaces exactly that version. If the file changes again, the banner
  comes back, and `Files.Write` still refuses a version nobody saw.
- `"gone"`: a banner, `files.editor.gone` (en "This file was deleted or moved on
  disk. Its text is still here."), with *Save it again*, which saves with the
  expected version "". When the file comes back with the version the document
  has, the banner goes away; with another version it is one of the cases above.

One banner at a time: the save conflict wins over these. *Compare* comes in
F27.2.T4. Nothing here ever changes the text of a tab with unsaved changes
except the *Reload* button.

**`ImageView`** loads the image again on `"changed"`, keeps the old one on
screen until the new one is in, and keeps the zoom. A PDF is not watched: the
webview's viewer would lose the page. The README says to open it again.

New words in en, es and pt in `i18n/parts/files.ts`: `files.editor.changed`,
`files.editor.gone`, `files.editor.keep_mine`; *Reload* and *Save it again*
reuse `files.editor.reload` and `files.editor.recreate`. README, *Use* item 5:
what happens to an open file that changes, and the limit about PDFs.

Done when: these tests pass and were seen failing first —
in `src/editor.test.ts`: a table of `diskEvent` over saving, conflict, gone,
same version, unknown version, clean and dirty;
in `src/shell/FileEditor.fresh.test.tsx` (the fake Monaco of
`FileEditor.reveal.test.tsx`, with a model whose text and version id change): a
new `file` on a clean tab sets the text once, restores the view state, keeps no
draft and never shows the dot; on a dirty tab the text is untouched and the
banner has *Reload* and *Keep mine*; *Keep mine* then ⌘S calls `Files.Write`
with the new version; a second change brings the banner back; *Reload* takes the
disk's text and drops the draft; `gone` shows its banner and *Save it again*
writes with ""; a draft with an older base shows the banner at mount; a change
that arrives while saving is not shown until the save ends; after a save the new
version is no change; a save conflict hides the other banners;
in `src/shell/Files.fresh.test.tsx`: a changed text file is read again without
the spinner and the editor is not remounted; an answer that arrives after a save
is dropped; the markdown reader shows the new text; a deleted file keeps its
text and says so; an image keeps the old picture until the new one loads; a PDF
is not registered; an offline server's file is not registered; a tab that shows a
saved draft of an offline server's file reads it once the server connects, keeps
the text and loses the offline reason; unmounting the view unregisters it.

- **Model**: claude/opus
- **Estimate**: 5h
- **Reason**: The order between a poll, a read, a save and a keystroke decides whether text is lost.
- **Dependencies**: F27.2.T2
- **Files**:
  - `desktop/frontend/src/editor.ts`
  - `desktop/frontend/src/editor.test.ts`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/Files.fresh.test.tsx`
  - `desktop/frontend/src/shell/FileEditor.tsx`
  - `desktop/frontend/src/shell/FileEditor.fresh.test.tsx`
  - `desktop/frontend/src/i18n/parts/files.ts`
  - `desktop/README.md`

### F27.2.T4 — Compare my text with the file on disk

Add *Compare* to the two banners of `shell/FileEditor.tsx` that have a file on
disk to compare with (D4): the "changed on disk" one of F27.2.T3 and the
existing save conflict. It is not on the "deleted" banner.

*Compare* reads the file again (`Files.Read`) and shows a read-only diff over
the editor: the disk on the left, my text on the right, with a line above it
that names both sides and a *Close* button. The read's text and version also go
to `onDisk`, so what *Keep mine* or *Overwrite* accepts is the version that was
shown. For the conflict banner this means the conflict's `disk` version becomes
the one just read. A file that can no longer be edited here (`editable` is
false) is the existing toast `files.editor.not_editable`; a read that fails is a
toast, like a failed reload.

The editor stays mounted under the diff, so the text, the cursor and the undo
history are untouched. The banner stays above the diff with its other buttons;
pressing one of them closes the diff. Escape closes it too, and focus goes to
*Close* when it opens and back to the editor when it closes. The diff shows the
text of the moment *Compare* was pressed.

Reuse `shell/TaskDiffEditor.tsx`, loaded lazily as `shell/TaskDiffTab.tsx` does
(`onceLoader` and `lazy()`), so the editor's chunk does not grow. Its models are
named only by side and path, so a task diff of the same path that is open in
another pane would lose its models: add an optional `scope` prop that goes into
the model's URI, and pass the tab's key. Without `scope` the URIs are the ones
of today. Build the `TaskDiffSides` value from the two texts, with `missing`,
`binary` and `tooLarge` false.

New words in en, es and pt in `i18n/parts/files.ts`: `files.editor.compare`,
`files.editor.compare_disk`, `files.editor.compare_mine`,
`files.editor.compare_close`. README, *Use* item 5: one sentence about
*Compare*.

Done when: these tests pass and were seen failing first —
in `src/shell/FileEditor.compare.test.tsx` (fake Monaco as in F27.2.T3, a mocked
`./TaskDiffEditor` that records its props): *Compare* on the changed banner
shows the disk's text on the left and the unsaved text on the right; it reads
the disk when pressed, not the older text the banner came from; *Close* and
Escape bring the editor back with the same model and no `setValue`; *Keep mine*
after *Compare* saves with the version that was compared; *Overwrite* after
*Compare* on a conflict does too; a file that is now binary shows the toast and
no diff; the deleted banner has no *Compare*; the two sides and the button have
accessible names;
in `src/shell/TaskDiffEditor.test.tsx`: two editors with the same path and
different scopes do not dispose each other's models; without a scope the URIs
are unchanged.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: An existing diff component behind one more button; the rules about versions and focus are written here.
- **Dependencies**: F27.2.T3
- **Files**:
  - `desktop/frontend/src/shell/FileEditor.tsx`
  - `desktop/frontend/src/shell/FileEditor.compare.test.tsx`
  - `desktop/frontend/src/shell/TaskDiffEditor.tsx`
  - `desktop/frontend/src/shell/TaskDiffEditor.test.tsx`
  - `desktop/frontend/src/i18n/parts/files.ts`
  - `desktop/README.md`

## F27.3 — Package: trusted runs

### F27.3.T1 — The commands a run of this project would execute, as a list and a hash

Groundwork for D5, with no change a person sees: `Runs.Start` does not refuse
anything yet. F27.3.T2 adds the refusal and the question together, so `develop`
never has a refusal that nobody can answer.

**The list.** New file `internal/workspace/local/runcommands.go`:
`RunCommands(root string) ([]workspace.RunCommand, error)`. It resolves the
project with `config.ResolvePaths`, loads it with `config.Load` and answers, in
this order, what the preamble's *What a project's own files make a run execute*
names, each with its config key:

- `dispatch.worktree_setup`, when `dispatch.worktree_mode` is on and it is set;
- when `verify.enabled` and `dispatch.worktree_mode` are both on (the engine
  runs no verify without worktrees, `internal/engine/fromproject.go`):
  `verify.commands[i]`; or, when there are none, always one entry with key
  `verify.detected` and an empty command, which means "whatever orch detects in
  each task's worktree", so the list is never empty while verify can run
  something; after it, as a detail of what is known now, one
  `verify.detected[i]` entry per command of each package `ci.Detect(root)` finds
  in the project folder, in the order install, lint, typecheck, test, build,
  with `cd <dir> && ` before it when the package is not at the root, as
  `Verifier.commands` in `internal/verify/verify.go` runs it;
  then `verify.app.start`, `verify.app.url` and `verify.app.stop` when
  `verify.app.start` is set, and `verify.e2e[i]`;
- `semantic_checks[<name>].run` for a rule of kind `collide.KindCommand` whose
  mode is not `collide.ModeOff`, when `dispatch.worktree_mode` is on;
- `acp.agents.<id>`, sorted by id, with the argument list as JSON, so
  `["a b"]` and `["a","b"]` do not read the same. Every entry is listed: whether
  a route uses it can change from one task to the next.

Empty strings are left out, except the `verify.detected` entry. A project with no config, or with none of these, has
an empty list. A config that does not load is an error, and so is a failed
detection: the caller must not take "I could not read it" for "there is
nothing". `config.Load` reads a file it cannot open as an empty one, so open
`config.yaml` first and fail when it exists and does not open, as
`acpConfiguredAgents` in `internal/cli/acp.go` does. The function runs nothing and does not look at PATH.
`UnresolvedCommands` (`internal/doctor/commands.go`) uses the same key names and
is the model for them. If the code you read shows a source of commands that is
not in this list, add it and say so in the PR.

**The hash.** In `internal/workspace/trust.go`, beside the agent command: the
type `RunCommand`, `RunCommandsHash([]RunCommand) string` ("" for an empty
list), `WithTrustedRun(ctx, hash)` and `TrustedRun(ctx)`, as the preamble's
*Contract of the run question* gives them.

**The wire.** `run.start` carries the hash as `trusted`: `runCallParams` in
`internal/workspace/remote/runs.go`, filled from `TrustedRun(ctx)`, and
`runParams` in `internal/workspace/daemon/handlers_runs.go`, put back into the
context before `RunStart`, as `agents.open` does with its own `trusted` in
`internal/workspace/daemon/handlers_chat.go`. The seam's `RunStart` keeps its
signature. Leave `internal/workspace/wire/methods.go` alone: F27.2.T1 may be
editing it at the same time, and F27.3.T2 updates the comment there. A daemon of another build serves only the control methods
(`internal/workspace/remote/upgrade.go`), so no old daemon ignores the field.

Done when: these tests pass and were seen failing first —
in `internal/workspace/local/runcommands_test.go` (temp projects with a written
`config.yaml`): each source above appears with its key and exact text, in the
order given; `verify.enabled: false` and `worktree_mode: false` leave out what
they turn off; `verify.commands` replaces the detected checks; a repository with
a Go module and a package in `web/` lists `verify.detected` and then its detected
commands, the second with `cd`; a folder where nothing is detected still lists
`verify.detected`, also when the base branch is another one and when the project
is a subfolder of the repository; a folder name with a quote is written as
`verify` writes it; a rule with mode `off`, or of another kind and with a `run`,
is left out; an agent with an empty argument list is left out; agents are sorted
by id; a command set in the project root's `dashboard.yaml` is listed; a project
with no config has none; a config that is not YAML, and one that cannot be
opened (a folder with that name), are errors; two calls give
the same hash; changing one character, the order or a key changes it;
in `internal/workspace/trust_test.go`: a context without a hash answers "", and
one with it gives it back;
in `internal/workspace/daemon/runs_trust_test.go` (a host that records the
context `RunStart` gets, put over `d.host` as `git_remote_test.go` does): the
hash of the client's context reaches the server's host, and with none it is "".

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: The sources are listed with their conditions; what is left is careful reading and a table of tests.
- **Dependencies**:
- **Files**:
  - `internal/workspace/local/runcommands.go`
  - `internal/workspace/local/runcommands_test.go`
  - `internal/workspace/trust.go`
  - `internal/workspace/trust_test.go`
  - `internal/workspace/remote/runs.go`
  - `internal/workspace/daemon/handlers_runs.go`
  - `internal/workspace/daemon/runs_trust_test.go`

### F27.3.T2 — The first run of a project shows its commands and asks

Turn the list of F27.3.T1 into a refusal, a question and a remembered answer
(D5). The refusal is in Go, where the run starts, so the page cannot skip it.

**`Runs.Start`** (`internal/workspace/local/runs.go`), used by this Mac's host
and by the daemon and never by a terminal's `orch run`. After the check that no
run holds the lock (so `run.already_running` still wins and Keep awake still
works) and before anything is created or started: an empty list starts the run; a
list whose hash equals `workspace.TrustedRun(ctx)` starts it; any other is
`run.untrusted_commands`; an error, or a list over `maxRunCommandBytes`, is
`run.commands_unknown`. Both codes and their parameters are in the preamble's
*Contract of the run question*. Update the comment of `MethodRunStart` in
`internal/workspace/wire/methods.go`: its parameters are now `{root, trusted}`.

**The desktop's Go side.** `Trust` in `desktop/agenttrust.go` gains
`TrustedRuns map[string]string` (json `trustedRuns,omitempty`): the hash allowed,
by `trustKey(root)`. A method beside `trustAgent` saves it the same way. The
code goes in a new file, `desktop/runtrust.go`. `StartRun` (`desktop/runs.go`)
puts the saved hash in the context. When it gets `run.untrusted_commands` it
remembers that hash as the one shown for that root (a map in `Projects`, under
`p.mu`) and answers the same error with `folder` set to the root as the page
names it; for a server the refusal comes from the server, with the server's copy
of the config. New bound method `Projects.TrustRunCommands(root, hash string)
error`: it accepts only the hash last shown for that root, as
`TrustAgentCommand` does, and saves it; any other hash, and a root that was not
added, is an error and saves nothing. Regenerate the bindings.

**Remote projects ask the same question.** The commands run on the server with
the person's account there. The answer is kept on the Mac under the qualified
root (`remote://<server>/…`), so each Mac asks once for itself.

**The page.** `src/runTrust.ts`, pure, after `src/agentTrust.ts`:
`withRunTrust(start, { ask, trust })` calls `start`; on
`run.untrusted_commands` it decodes `commands`, asks, and on yes calls `trust`
and starts again, at most `MAX_ASKS` (3) times; on no it throws the refusal, and
the panel shows it as a toast, as it does today for any refusal. `commands` that
do not decode are never shown as an empty question: the refusal is thrown.
`shell/RunTrustPrompt.tsx` is the dialog, drawn by `shell/RunPanel.tsx` so it
stays in the run panel's lazy chunk. It follows `shell/AgentTrustPrompt.tsx`:
`role="alertdialog"`, focus on *Cancel*, Escape and a click outside are
*Cancel*. It shows the folder, where the commands will run (this Mac, or the
server's name), how many there are, and all of them, each under its key, in a
box that scrolls; the list is never cut. The `verify.detected` entry has no
command: the dialog shows its own sentence for it (`runtrust.detected`: "orch
also runs the checks it detects in each task's copy of the repository: install,
lint, typecheck, test and build"). Folder, keys and commands go through
`visible()` of `src/agentTrust.ts`, so nothing can hide or reorder characters.
Both ways to start (the *Start run* button and an Estimate's *Run*) go through
`withRunTrust`.

The text of the question says three things: these commands come from the
project's files and run with your permissions; orch keeps the commands and not
the files they call, so a `git pull` can change what `pnpm test` does without a
new question; orch asks again when a command changes. Words in en, es and pt in
`i18n/parts/runfeed.ts` (it loads with the panel): the dialog's `runtrust.*`
keys, `code.run.untrusted_commands` and `code.run.commands_unknown`. The text of
the refusal says that nothing was started.

**README.** After *Agent commands from a folder's config*, a section *Commands a
project runs*: what is asked, what is in the list, where the answer is kept
(`trustedRuns` in `desktop.json`; delete the entry with the app closed to forget
it), servers, and the limits: files the commands call are not checked;
`orch run` reads the config again when it starts and again in each worktree, so
a file changed after the question is not covered; without `verify.commands` the
question says that orch runs the checks it detects in each task, because the
exact ones are only known there, so allowing it allows whatever checks the task's
copy holds later; an ACP agent of orch's own registry is not in
the list; hooks of the agents' own
tools (`.claude/settings.json`), MCP servers and git hooks are not in the list.
Correct the point of the older section that says orch runs the project's
commands as written: that is now true only of the CLI in a terminal. Say that a
project made by `orch init` has `verify.enabled: true`, so it is asked about
once.

Existing tests that start runs: `newRunsFixture` has no config, so its runs
start as before. `desktop/testdata/project` sets `acp.agents`, so
`TestRunMethodsRunALocalProject` is now refused at first and must allow the
commands with `TrustRunCommands` before it goes on.

Done when: these tests pass and were seen failing first —
in `internal/workspace/local/runs_test.go`: a project with a `verify.commands`
entry is refused with the folder, the hash and the commands, and no log folder
and no process exist afterwards; the same start with that hash runs; with an old
hash it is refused with the new one; a project with no commands starts with no
hash; a config that does not load is `run.commands_unknown`; a run already going
answers `run.already_running` and not the question;
in `desktop/runtrust_test.go`: `TrustRunCommands` with the hash shown is saved
in `desktop.json` and the next `StartRun` runs; with another hash, or before
anything was shown, it is refused and nothing is saved; a changed command is
asked about again; the answer of a project holds for the same folder reached
through a symlink and not for another folder with the same config; saving it
keeps `trustedAgents`; a server's refusal names the qualified root and its
answer is kept under it;
in `src/runTrust.test.ts`: yes trusts the hash and starts again; no throws the
refusal and trusts nothing; another error passes through; commands that do not
decode are thrown; a list that keeps changing is asked about three times and no
more;
in `src/shell/RunPanel.trust.test.tsx`: *Start run* on a refused project opens
the dialog with every command and *Cancel* focused; allowing calls
`TrustRunCommands` and `StartRun` again; Escape starts nothing and shows the
toast; a command with U+202E or a newline shows the escape; the confirmation of
an Estimate's *Run* asks too;
and `TestSeamCodesAreTranslated` passes.

- **Model**: claude/opus
- **Estimate**: 5h
- **Reason**: A security question across the seam, the settings and the window; a hole in one of them makes the others useless.
- **Dependencies**: F27.3.T1, F27.2.T4, F26.4.T2
- **Files**:
  - `internal/workspace/local/runs.go`
  - `internal/workspace/local/runs_test.go`
  - `internal/workspace/wire/methods.go`
  - `desktop/agenttrust.go`
  - `desktop/runtrust.go`
  - `desktop/runtrust_test.go`
  - `desktop/projects.go`
  - `desktop/runs.go`
  - `desktop/runs_test.go`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/runTrust.ts`
  - `desktop/frontend/src/runTrust.test.ts`
  - `desktop/frontend/src/shell/RunTrustPrompt.tsx`
  - `desktop/frontend/src/shell/RunPanel.tsx`
  - `desktop/frontend/src/shell/RunPanel.trust.test.tsx`
  - `desktop/frontend/src/i18n/parts/runfeed.ts`
  - `desktop/README.md`

## F27.4 — Package: spec headers

### F27.4.T1 — orch atomize accepts a colon and reports a header it cannot read

Two changes in `internal/atomize/parse.go` (D6).

**A colon is a separator.** `rePhase`, `rePackage` and `reTask` accept `:`
beside `—`, `–` and `-`. It cannot change how a spec parses today: a header with
a colon after its id matched nothing before, and no spec in this repository has
one. Do the same in the places that read the same headers, so they agree with
the parser: `phaseHeader` and `packageHeader` in
`internal/project/specoutline.go`, `phasePrefix` in
`internal/project/documents.go`, and `phaseName` in
`web/src/stakeholder/portal.ts`. A dash stays the form orch writes.

**A header that still does not match is reported.** Outside code fences, a line
of one to three `#` whose text begins with something shaped like a phase,
package or task id (`F1`, `F1.2`, `F1.2.T3`, letter case ignored) and that none
of the three patterns matched gets a warning. That covers an id with no
separator or another one (`F1.1.T2 Title`, `F1.1.T2. Title`, `F1.1.T2) Title`),
an id at the wrong level (a task id under `##`, a package id under `###`), no
space after the `#`, a lower-case id, and an id with no title. An id followed
directly by a letter or a digit (`F1score`, `F1.1.T2b`) is not one. Such a line
also ends the task above it (`flush()`), so the fields below it are never merged
into that task: they belong to a header that was not read. A line of four or
more `#` stays part of the description, as `docs/SPEC-FORMAT.md` says.

The warning follows the parser's others (Spanish, `file:line:` first) and gives
the correct form, built from the id and the title that was read:

    f1-auth.md:42: encabezado no reconocido '### F1.1.T2. Alta de usuario'; se ignora con sus campos. Forma correcta: '### F1.1.T2 — Alta de usuario'

The line is the line in the file. The parser counts lines after the
frontmatter, and the frozen goldens keep that number in `ParsedTask.Line` and in
the other warnings: leave both as they are and add the frontmatter's lines only
in the new warning. A file without a title in that header gets `<título>` in the
correct form. Exit codes do not change: `orch atomize` warns and never fails.
`RenderDiff` and `--list` already print the warnings.

Goldens under `internal/atomize/testdata/` do not move. In
`internal/cli/skills_contract_test.go`, the example of the orch-spec skill still
gives no warnings.

Docs in the same PR: `docs/SPEC-FORMAT.md` (Spanish: the separator rule, and in
the limitations what is reported and what H4 does), the *Headers* section of
`internal/skills/orch-spec/SKILL.md` (the separators, and that a header the
parser cannot read is a warning), and the `atomize` row of `docs/CLI.md`.

Done when: these tests pass and were seen failing first —
in `internal/atomize/header_test.go`: a phase, a package and a task written with
`:` give the same tasks as with `—`, and a title with a colon inside is kept
whole; for each form above, the warning has the file, the line in the file (with
and without frontmatter, and with CRLF) and the correct form; the model, the
estimate and the files of the task above stay its own when an unread header with
fields follows it; the same header in a code fence is not reported; `#### F1.1.T2
Title` stays in the description with no warning; `# F1score` and a heading such
as `## Manual check` are not reported; every spec under the repository's
`specs/` gives none of these warnings;
in `internal/project/specoutline_test.go` and
`internal/project/documents_test.go`: names written with `:` are read;
in `web/src/stakeholder/portal.test.ts`: `phaseName("F3: Pagos")` is "Pagos";
and `TestParseSampleSpecMatchesPythonGolden`,
`TestParseOrchSpecOutputMatchesPythonGolden` and
`TestTheOrchSpecExampleAtomizesCleanly` pass unchanged.

Checks: `go test ./internal/atomize/... ./internal/project/... ./internal/cli/...
-race`, `make lint`, and in `web/` `pnpm test`.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Small regular expressions with many cases and frozen goldens around them; the cases are listed.
- **Dependencies**: F26.3.T1
- **Files**:
  - `internal/atomize/parse.go`
  - `internal/atomize/header_test.go`
  - `internal/project/specoutline.go`
  - `internal/project/specoutline_test.go`
  - `internal/project/documents.go`
  - `internal/project/documents_test.go`
  - `web/src/stakeholder/portal.ts`
  - `web/src/stakeholder/portal.test.ts`
  - `internal/skills/orch-spec/SKILL.md`
  - `docs/SPEC-FORMAT.md`
  - `docs/CLI.md`

## Manual check

For the maintainer, on a Mac, in a packaged build. Agents do not open the app.

1. Open a project with a long history. Unfold folders, open files and use ⌘P:
   nothing waits. Remove the project in the sidebar: its open tab can no longer
   read files.
2. Open a file and change it from a terminal (`echo >> file`). Within about two
   seconds the tab shows the change; the cursor and the scroll did not move and
   there is no unsaved dot.
3. Type in the tab without saving and change the file again from the terminal.
   The banner appears and the text is untouched. Try *Compare*, then *Keep
   mine* and ⌘S: the file has your text. Do it again with *Reload*.
4. Delete the file from the terminal: the tab says so and *Save it again* brings
   it back. Switch branches with `git switch` while tabs are open.
5. Create, rename and delete files in an expanded folder from the terminal: the
   tree follows, and the selection and a name being typed stay.
6. Hide the window, and then cover it with another one, for a minute. While it
   is hidden the file and git pollers stop; the others (the projects and their
   runs, usage, the status bar) go on, so Activity Monitor shows little work,
   not none. When the window comes back, the file is current within a moment.
7. Repeat steps 2 to 5 in a folder on a server, and disconnect the server in the
   middle: no error toasts repeat.
8. Press *Start run* in a project with a `verify` block: the question lists its
   commands. *Cancel* starts nothing. Allow it and the run starts; the next run
   does not ask. Change a command in `config.yaml`: it asks again. `orch run` in
   a terminal never asks.
9. Do the same in a project on a server, and in one with no commands, which
   starts at once.
10. Write a spec with one header that uses a colon and one that uses a full stop,
    and run `orch atomize --file` on it: the first is a task, the second is a
    warning with its line and the correct form.
