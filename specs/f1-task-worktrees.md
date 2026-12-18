---
type: spec
project_id: orch
phase: 1
version: 0.1
depends_on:
  - docs/prd/001-ide-navigation-and-task-review.md
  - docs/arch/001-ide-navigation-and-task-review.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-05
title: Task worktrees open in the IDE
---

# F1 — Task worktrees open in the IDE

Milestone M1 of `docs/prd/001-ide-navigation-and-task-review.md` (FR-1..FR-6,
FR-29, FR-30; NFR-1, NFR-10, NFR-13), built as the architecture
`docs/arch/001-ide-navigation-and-task-review.md` lays it out (components C1,
C2, C9; *Work breakdown* F1). An added orch project's task worktrees
(`<project>.worktrees/<id>`, and the legacy `<project>/.worktrees/<id>`) open
in the IDE as folders, with Files, Source Control and a terminal working in
them, without ever being added to the person's folders.

Precondition, not a task: the instant-open work of branch
`desktop/instant-editor` (`src/chunkLoad.ts`, `shell/ErrorBoundary.tsx`, the
`EditorPreview` in `shell/Files.tsx`) has landed on the base branch before F1
is dispatched (arch *Context*).

Rules every task here follows (`.orch/knowledge/`): a bound method reaches a
folder only through `Files.open` (an `os.Root`); git runs only through
`Git.git` / `runGit`; every message a person sees is a `*Coded` (or a value
with `Error` + `ErrorCode`) whose text exists in en, es and pt under
`desktop/frontend/src/i18n/parts/`; frontend logic lives in a pure
`src/*.ts` with a sibling `*.test.ts`, components stay thin, Monaco only in
its lazy chunk; a changed bound method means regenerating and committing
`desktop/frontend/bindings/`. Go checks: `cd desktop && CGO_ENABLED=0 go test
-tags purego ./...` and `cd desktop && CGO_ENABLED=0 GOOS=darwin go vet -tags
purego ./...`; frontend checks: `cd desktop/frontend && pnpm typecheck && pnpm
test`. Nothing may be macOS-only: the Go tests also run in the Linux CI job
(NFR-13).

## F1.1 — Package: skeleton

### F1.1.T1 — Task worktree resolver and widened Files.open (Go skeleton)

Implements C1 (partially) and C2 of docs/arch/001-ide-navigation-and-task-review.md,
and fixes the Go half of the *Interfaces* section for F1. Delivers FR-1 and
FR-3 (Go side), FR-5 (Go side), and the first part of NFR-1.

Create `desktop/worktrees.go` with the types `TaskWorktree` and
`WorktreeList` exactly as *Interfaces / Go bound methods* spells them, the
bound method `func (f *Files) Worktrees(projectRoot string) (WorktreeList,
error)`, and `func (p *Projects) taskWorktree(root string) (*os.Root,
error)`. In this skeleton the resolver does C1 verification steps 1, 2 and 5
only: the root is absolute and `filepath.Clean(root) == root`; its parent is
`worktree.Dir(P)` for an orch project `P` from the `projects` half of
`Projects.portfolioRoots()` (`desktop/files.go:524-549`) and its base name is
a valid task id (`^[A-Za-z0-9][A-Za-z0-9._-]*$`, not ending in `.lock`, no
`..`); its `.git` is a regular file `gitdir: X` whose target is under
`<P>/.git/worktrees/`. Take the layout from `internal/worktree` (`worktree.Dir`,
`worktree.NewManager(P, false).BranchName(id)`), never re-spell it. The
legacy layout, the symlink checks, `OpenRoot` from the parent, the
back-pointer and gone detection are F1.2's job; leave a `// F1.2:` comment
where each goes. `Files.Worktrees` lists the entries of `worktree.Dir(P)`
that pass, with each one's branch read from its gitdir `HEAD` (`parseHead`,
`desktop/gitinfo.go:66-75`), no git process; it refuses a `projectRoot` that
is not an added orch project.

In `desktop/files.go`, widen `open(root)`: keep today's fast path
(`slices.Contains(folders(), root)` then `os.OpenRoot`), and otherwise return
`f.projects.taskWorktree(root)`. Its refusal becomes the coded
`files.not_added {root}` (today a plain `fmt.Errorf`, `files.go:504`);
declare `files.not_a_worktree {root}` and `files.worktree_gone {root}` as
coded errors too (use the helpers in `desktop/coded.go`). Add `func (f *Files)
openAdded(root string) (*os.Root, error)` with today's strict rule and switch
`Browser.listening` and `Browser.FileURL` (`desktop/browser.go:245`, `:460`)
to it, so the browser's local-file route never serves a worktree. Then
regenerate the bindings from `desktop/`: `wails3 generate bindings
-clean=true -ts -i` (the Taskfile's command, `desktop/build/Taskfile.yml:191`;
without `wails3` on PATH, `go run
github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 generate bindings -clean=true
-ts -i`), and commit `desktop/frontend/bindings/`.

Write the tests below first and see each one fail before implementing (repo
rule: a new test is seen failing before it is trusted). Build the fixture
with the helpers that exist: `copyProject` (desktop_test.go) for an orch
project, `isolateGit` (git_test.go) for git, a real `git init`, a commit,
then `git worktree add <P>.worktrees/T1 -b orch/T1`. Resolve `t.TempDir()`
with `filepath.EvalSymlinks` first (on macOS it lives under a symlink).

Done when: these tests pass in `desktop/worktrees_test.go` —
`Files.Worktrees(P)` lists `T1` with its root and branch `orch/T1`;
`Files.List` and `Files.Read` on the worktree root return its files;
`Files.Write` on it saves a file that reads back; a root that is neither
added nor a worktree is refused with code `files.not_added`;
`Files.Worktrees` on a folder that is not an added orch project is refused;
`Browser.FileURL` on the worktree root is refused (strict `openAdded`);
after all of that `p.Status().Paths` and the portfolio's project list are
unchanged (FR-5). The existing tests in `desktop/files_test.go` and
`desktop/browser_test.go` still pass unchanged.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Wiring across files, browser and bindings; the security-heavy checks are deferred to F1.2.
- **Dependencies**:
- **Files**:
  - `desktop/worktrees.go`
  - `desktop/worktrees_test.go`
  - `desktop/files.go`
  - `desktop/browser.go`
  - `desktop/frontend/bindings/`

### F1.1.T2 — Worktree scope in the shell (frontend skeleton)

Implements the skeleton of C9 of docs/arch/001-ide-navigation-and-task-review.md
and the frontend contract `src/worktrees.ts` of its *Interfaces / Frontend
contracts*. Delivers the plumbing for FR-1, FR-2, FR-5 and FR-29; NFR-10.

Create `desktop/frontend/src/worktrees.ts` (pure, no React, no bindings
calls): `isTaskWorktreeRoot(root)` (true when the parent folder's name ends
in `.worktrees`, so both `<P>.worktrees/<id>` and legacy `<P>/.worktrees/<id>`
count; false for the `.worktrees` folder itself), the `Opened` type (a
`Map<root, {projectRoot, taskId}>`), `openedWith(opened, projectRoot, wt)`
returning a new map, `worktreeLabel(root, opened, workspaces)` returning
`<project name> · <task id>` for an opened worktree and the existing folder
name otherwise, and `taskWorktree(taskId, list)` returning the
`TaskWorktree` of that task or undefined.

In `desktop/frontend/src/App.tsx`: keep `opened` in state (session only,
never written to settings: FR-5); `onOpenWorktree(projectRoot, wt)` adds it
and sets `pickedRoot` (`App.tsx:52`) to `wt.root`, so the right panel's
Files and Source Control follow it; `onOpenTerminal(root)` opens the existing
`{kind: "terminal", root}` tab; `nameOf` uses `worktreeLabel`. Thread both
callbacks to `shell/Sidebar.tsx` and `shell/TaskPage.tsx` as props, each with
a bare button (no styling work; F1.3 builds the real UI): the task page's
"Open worktree" calls `Files.Worktrees(project)` and opens the task's entry
when there is one. Create the i18n part
`desktop/frontend/src/i18n/parts/worktrees.ts` (en, es, pt) with the button
labels and the coded texts `code.files.not_added`, `code.files.not_a_worktree`
and `code.files.worktree_gone` (the `code.<code>` convention of
`src/coded.ts`), and register it in `src/i18n/en.ts`, `es.ts` and `pt.ts`.

Write the tests below first and see each fail before implementing.

Done when: these tests pass in `desktop/frontend/src/worktrees.test.ts` —
`isTaskWorktreeRoot` is true for `/a/p.worktrees/T1` and `/a/p/.worktrees/T1`
and false for `/a/p.worktrees`, `/a/p` and `/a/p.worktreesX/T1`;
`worktreeLabel` names the project and `T1` for an opened worktree and the
folder's name for an added folder; `openedWith` does not mutate its input;
`taskWorktree` finds `T1` in a list and returns undefined for a task with no
worktree. `pnpm typecheck` passes (it fails if a key lacks es or pt).

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Thin React plumbing plus one pure module; standard tier.
- **Dependencies**: F1.1.T1
- **Files**:
  - `desktop/frontend/src/worktrees.ts`
  - `desktop/frontend/src/worktrees.test.ts`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/TaskPage.tsx`
  - `desktop/frontend/src/i18n/parts/worktrees.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`

## F1.2 — Package: confinement hardening

### F1.2.T1 — Every C1 check, with a refusal test per FR-4 case

Implements the rest of C1 of docs/arch/001-ide-navigation-and-task-review.md
(verification steps 3, 4 and 6, the legacy layout, *Gone*, *Listing* cap).
Delivers FR-4, FR-6 (Go side) and NFR-1.

In `desktop/worktrees.go`, complete `taskWorktree` and `Files.Worktrees`:
`os.Lstat` of the parent folder and of the root, both real directories and
not symlinks; open the parent with `os.OpenRoot` and the worktree with
`(*os.Root).OpenRoot(id)`, and return that handle, so a swap after the check
cannot redirect later reads; read `.git` through that handle; resolve its
`gitdir:` target (joined to the root when relative, git's
`worktree.useRelativePaths`) with `filepath.EvalSymlinks` on both sides and
require `<P>/.git/worktrees/<name>` with `<P>/.git` a directory; check the
back-pointer `<P>/.git/worktrees/<name>/gitdir` (read through an `os.Root` on
`<P>/.git/worktrees`) resolves to `<root>/.git`. Accept the legacy layout
`worktree.LegacyDir(P)` = `<P>/.worktrees` too (`internal/worktree/worktree.go:115-123`),
with `Legacy: true` in the listing. When step 2 matches but the root does
not exist, return the coded `files.worktree_gone {root}`, not
`files.not_added`. Cap the listing at a named `maxWorktrees = 500` and set
`Truncated`. Every refusal reads nothing beyond what the check needs and
returns a coded error.

Write the tests below first and see each fail against F1.1.T1's partial
checks before implementing. Fixtures as in F1.1.T1 (`copyProject`,
`isolateGit`, a real `git worktree add`; `EvalSymlinks` the temp dir).

Done when: a table test in `desktop/worktrees_test.go` refuses, with a coded
error and without returning a handle, each of: a worktree of a project that
is not added; a symlink `<P>.worktrees/T9` pointing to another folder; a
`<P>.worktrees` that is itself a symlink; the `<P>.worktrees` folder as the
root; a root containing `..` that leaves a worktree; a plain folder under
`<P>.worktrees`; a copy (`cp -R`) of a real worktree; a worktree whose
back-pointer names another path; a worktree of another repository moved
under `<P>.worktrees`. It accepts a worktree created with relative links
(`git -c worktree.useRelativePaths=true worktree add`, skipped with
`t.Skip` when the installed git does not support it) and a legacy
`<P>/.worktrees/T2` (listed with `Legacy: true`). A removed worktree yields
`files.worktree_gone`. A listing over the cap reports `Truncated` (make the
cap a package variable the test can lower). And in `desktop/files_test.go`:
inside an opened worktree, a symlink pointing outside it is refused by
`Files.Read`, `Files.Write` and `Files.List`, and `Git.Status` on the
worktree root does not follow it (NFR-1).

- **Model**: claude/opus
- **Estimate**: 5h
- **Reason**: The confinement boundary of the IDE; security-sensitive edge cases need the premium tier.
- **Dependencies**: F1.1.T1
- **Files**:
  - `desktop/worktrees.go`
  - `desktop/worktrees_test.go`
  - `desktop/files_test.go`

## F1.3 — Package: worktrees in the shell

### F1.3.T1 — Worktrees list, task page actions and gone handling

Implements C9 of docs/arch/001-ide-navigation-and-task-review.md (the
`Worktrees.tsx` list, the task page actions, the scope label, refresh).
Delivers FR-1, FR-2, FR-5, FR-6 (UI) and FR-29 (UI); NFR-10, NFR-12.

Create `desktop/frontend/src/shell/Worktrees.tsx`: under each orch project in
the sidebar (`shell/Sidebar.tsx:172-205`), a foldable "Worktrees" list from
`Files.Worktrees(projectRoot)`, one row per task id, each row with "Open"
(calls `onOpenWorktree`) and "Open terminal" (calls `onOpenTerminal` with the
row's root); a truncated listing says so. It refreshes on unfold, on window
`focus`, and when a worktree is reported gone. On the task page
(`shell/TaskPage.tsx`, header actions near `:60`), replace F1.1.T2's bare
buttons with real "Open worktree" and "Open terminal" actions, offered only
when the project's list has the task's id (FR-1). The active scope shows the
`<project> · <task id>` label from `worktreeLabel`.

Gone handling (FR-6): `shell/Files.tsx` and `shell/FileEditor.tsx` show a
binding error with a local `errorText` that prints only the English message
(`Files.tsx:24`, `FileEditor.tsx:10`); switch both to `src/coded.ts`'s
`errorText` so every coded error is translated. Add to `src/worktrees.ts` a
tiny pub/sub, `reportGone(root)` and `onGone(fn)`, plus
`isGone(err)` (the error's cause code is `files.worktree_gone`, via
`causeOf`); `Files.tsx` and `FileEditor.tsx` call `reportGone` when an action
fails that way, and `Worktrees.tsx` subscribes and refreshes. A tab with
unsaved edits keeps its text and reports the failed save (the existing
`docReducer` "failed" path, `src/editor.ts:59-74`); do not change it. Copy in
en, es and pt in `src/i18n/parts/worktrees.ts`. Add a short "Task worktrees"
paragraph to `desktop/README.md` (what opens, that it is never saved to the
folder list, that the browser's file route stays limited to added folders).

Write the tests below first and see each fail before implementing.

Done when: these tests pass in `desktop/frontend/src/worktrees.test.ts` —
`isGone` is true for an error whose cause code is `files.worktree_gone` and
false for `files.not_added` and for a plain Error; `onGone` subscribers are
called once per `reportGone` and can unsubscribe; the label for an opened
worktree is used as the scope name. `pnpm typecheck` passes with every new
key in en, es and pt, and the existing frontend tests still pass.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: UI wiring over F1.1's contracts with a small pure helper; standard tier.
- **Dependencies**: F1.1.T2
- **Files**:
  - `desktop/frontend/src/shell/Worktrees.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/TaskPage.tsx`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/FileEditor.tsx`
  - `desktop/frontend/src/worktrees.ts`
  - `desktop/frontend/src/worktrees.test.ts`
  - `desktop/frontend/src/i18n/parts/worktrees.ts`
  - `desktop/README.md`

## F1.4 — Package: terminal in a worktree

### F1.4.T1 — Terminals admit a folder only through Files.open

Implements the *Terminals (FR-29)* part of C2 of
docs/arch/001-ide-navigation-and-task-review.md and its internal seam
`func (t *Terminals) allowedDir(dir string) error`. Delivers FR-29 and the
terminal half of NFR-1; NFR-10.

In `desktop/terminal.go`, replace both
`slices.Contains(t.projects.folders(), dir)` checks (`terminal.go:55`, `:71`,
in `start` and `OpenAgent`) with one helper `t.allowedDir(dir)` that calls the
widened `Files.open(dir)` (build `&Files{projects: t.projects}`; no change to
`main.go`) and closes the returned root at once. An added folder or a
worktree that passes every C1 check is admitted; anything else gets the same
coded refusal `Files.open` returns (`files.not_added`,
`files.not_a_worktree`, `files.worktree_gone`), and no process is started.
The bound signatures `Open(dir, cols, rows)` and
`OpenAgent(dir, agent, cols, rows)` do not change, so the bindings do not
either. In `desktop/frontend/src/shell/Terminal.tsx`, the refusal is printed
with `String(err.message)` (`Terminal.tsx:62`); use `src/coded.ts`'s
`errorText` so it is translated.

Write the tests below first and see each fail against today's
`folders()` check before implementing. Use the worktree fixture of
`desktop/worktrees_test.go` (copy what you need into the test file; do not
edit `worktrees_test.go`).

Done when: these tests pass in `desktop/terminal_test.go` — `Terminals.Open`
on a real task worktree root starts a shell whose `cmd.Dir` is that root
(assert through a seam on the started command, or run `pwd` and read the
output); every FR-4 refusal (a foreign project's worktree, a symlinked id, the
`.worktrees` folder itself, a `..` path, a plain folder) returns a coded error
and starts no process; `OpenAgent` refuses the same folders; after them the
settings' folder list is unchanged; an added folder still opens as before.

- **Model**: claude/opus
- **Estimate**: 2h
- **Reason**: Small change, but it decides where a shell with the person's full rights starts.
- **Dependencies**: F1.2.T1
- **Files**:
  - `desktop/terminal.go`
  - `desktop/terminal_test.go`
  - `desktop/frontend/src/shell/Terminal.tsx`

## F1.5 — Package: Source Control confirmation in worktrees

### F1.5.T1 — Confirm the first Source Control write in a task worktree

Implements the *Source Control confirmation (FR-30)* part of C9 of
docs/arch/001-ide-navigation-and-task-review.md and the `src/scmGuard.ts`
contract of its *Interfaces / Frontend contracts*. Delivers FR-30; NFR-4
(Source Control otherwise unchanged), NFR-10.

Create `desktop/frontend/src/scmGuard.ts` (pure): a session-only set of
confirmed roots; `needsConfirm(root)` is true for a task worktree root
(`isTaskWorktreeRoot` from `src/worktrees.ts`) not yet confirmed and always
false for any other folder; `confirm(root)`; `branchFor(root)` returns
`orch/<id>` from the root's base name. Create
`desktop/frontend/src/shell/WorktreeWriteGuard.tsx`, a small banner with the
look and wording pattern of `FileEditor`'s save guard
(`shell/FileEditor.tsx:31-33`, `:53`, `:143-148`): it names `orch/<id>`, says
orch may also commit and push that branch, and offers Confirm / Cancel. Wrap
every write call site with it: Stage, Unstage, Stage all, Unstage all and
Commit in `shell/SourceControl.tsx` (`:84`, `:226-230`), and Stage / Unstage
of a file and of a hunk in `shell/GitDiff.tsx` (`:136-137`). Cancel leaves
everything as it was; Confirm runs the action and records the root. Discard
already confirms (`SourceControl.tsx:71`, `:241`): add the warning inside its
own dialog instead of a second prompt. The Go write path is unchanged. Copy
in en, es and pt in the existing `src/i18n/parts/scm.ts` (already
registered).

Write the tests below first and see each fail before implementing.

Done when: these tests pass in `desktop/frontend/src/scmGuard.test.ts` —
`needsConfirm` is true for `/a/p.worktrees/T1` before `confirm` and false
after it; it is false for an added folder that is not a task worktree, and
for the `.worktrees` folder itself; confirming `T1` does not confirm `T2`;
`branchFor("/a/p.worktrees/T1")` is `orch/T1`. The existing Source Control
tests (`src/scm.test.ts`) pass unchanged, and `pnpm typecheck` passes with
the new keys in en, es and pt.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A pure guard plus wrapping known call sites; standard tier.
- **Dependencies**: F1.1.T2
- **Files**:
  - `desktop/frontend/src/scmGuard.ts`
  - `desktop/frontend/src/scmGuard.test.ts`
  - `desktop/frontend/src/shell/WorktreeWriteGuard.tsx`
  - `desktop/frontend/src/shell/SourceControl.tsx`
  - `desktop/frontend/src/shell/GitDiff.tsx`
  - `desktop/frontend/src/i18n/parts/scm.ts`
