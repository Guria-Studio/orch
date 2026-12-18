---
type: spec
project_id: orch
phase: 4
version: 0.1
depends_on:
  - docs/prd/001-ide-navigation-and-task-review.md
  - docs/arch/001-ide-navigation-and-task-review.md
  - specs/f3-project-search.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-05
title: Task diff side by side
---

# F4 — Task diff, side by side

Milestone M4 of `docs/prd/001-ide-navigation-and-task-review.md` (FR-21..FR-28;
NFR-4, NFR-8, NFR-12), built as the architecture
`docs/arch/001-ide-navigation-and-task-review.md` lays it out (components C5,
C11; decisions D12, D13; *Work breakdown* F4). From a task, a read-only
side-by-side diff of everything the agent has right now (the live worktree,
committed or not, untracked included) against the merge-base with the
project's base branch, falling back to the committed branch when the
worktree is gone. Source Control's own diff view is not changed (NFR-4); the
dashboard's Changes panel and its endpoint stay as they are.

Rules every task here follows (`.orch/knowledge/`): a bound method reaches a
folder only through `Files.open` / `openAdded`; git runs only through
`Git.git` / `Git.gitCtx` with the allow-list F2.1.T1 set (`merge-base`,
`show`, `ls-files` are there; `diff`, `rev-parse` were already); every read
or git call has a named cap and a timeout and reports truncation; messages a
person sees are coded, in en, es and pt; frontend logic in a pure
`src/*.ts` with a sibling test, Monaco only through `shell/monacoSetup.ts`
in a lazy chunk; a changed bound method means regenerating and committing
`desktop/frontend/bindings/`. Go checks: `cd desktop && CGO_ENABLED=0 go test
-tags purego ./...` and `cd desktop && CGO_ENABLED=0 GOOS=darwin go vet -tags
purego ./...`; frontend checks: `cd desktop/frontend && pnpm typecheck && pnpm
test`. Nothing macOS-only (NFR-13).

## F4.1 — Package: skeleton

### F4.1.T1 — TaskSource, TaskDiff and TaskDiffFile declared; live source resolved

Implements the skeleton of C5 of docs/arch/001-ide-navigation-and-task-review.md
and fixes its Go contract (*Interfaces*: `TaskSource`, `TaskDiffEntry`,
`TaskDiffList`, `DiffSide`, `TaskDiffSides`, and the three methods on
`Git`). Delivers FR-21 and FR-22 (live case), FR-23 (base name), NFR-1.

Create `desktop/taskdiff.go` with the types and methods exactly as
*Interfaces / Go bound methods* spells them (value-style errors with
`Error`, `ErrorCode`, `Params`, like `GitStatus`). `TaskSource(projectRoot,
taskID)`: validate the project root with `openAdded` and require it in the
portfolio's `projects`; validate the task id (the C1 id rule; else
`git.bad_task_id {task}`); load the base branch from the project's config as
`configuredAgents` does (`config.ResolvePaths` + `config.Load`,
`desktop/chat.go:296-321`) → `Dispatch.BaseBranch`, default `main`, and
validate it as a ref (`^[A-Za-z0-9][A-Za-z0-9._/-]*$`, no `..`, `//`, `@{`,
trailing `/` or `.lock`; else `git.bad_ref {ref}`; `/` is allowed, this
repo's base is `desktop/wails-ide`); then the live worktree (C1's
`taskWorktree`, both layouts) gives `Kind: "worktree"`; otherwise it asks
`g.branchSource(projectRoot, taskID)`, declared in `desktop/taskdiff_list.go`
as a stub returning `Kind: "none"` with `git.task_no_source {task}` (F4.2
fills it). Put the shared part in one unexported
`g.resolveTask(projectRoot, taskID) (src TaskSource, base string)` that the
three methods call. `TaskDiff` resolves and delegates to
`g.taskDiffList(projectRoot, src, base)` in `taskdiff_list.go` (stub: an
empty list). `TaskDiffFile` re-resolves the source itself (it never trusts a
root from the page), checks `mergeBase` and `head` are full hex shas (`head`
may be empty for a live source), and delegates to
`g.taskDiffSides(projectRoot, src, e, mergeBase, head)` declared in
`desktop/taskdiff_file.go` (stub: two missing sides; F4.3 fills it). These
three stub signatures are the contract F4.2 and F4.3 fill; keep them. Declare the coded errors `git.bad_ref`,
`git.bad_task_id`, `git.no_base`, `git.no_merge_base`,
`git.task_no_source`. Regenerate the bindings from `desktop/` (`wails3
generate bindings -clean=true -ts -i`, or `go run
github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 generate bindings -clean=true
-ts -i`) and commit `desktop/frontend/bindings/`.

Write the tests below first and see each fail before implementing. Fixtures:
`copyProject` for an orch project, `isolateGit`, a real `git worktree add
<P>.worktrees/T1 -b orch/T1`, the temp dir resolved with `EvalSymlinks`.

Done when: these tests pass in `desktop/taskdiff_test.go` — a task with a
live worktree gives `Kind: "worktree"` and its root; a task with none gives
`Kind: "none"` with `git.task_no_source` (from the stub); a project that is
not added, or added but not an orch project, is refused; task ids `../x`,
`-p` and `a.lock` give `git.bad_task_id`; base branches `a..b`, `-x`, `a//b`,
`a@{1}` and `main.lock` give `git.bad_ref`, and `desktop/wails-ide` is
accepted; a missing config falls back to `main`; `TaskDiffFile` refuses a
short or non-hex `mergeBase` and `head`.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Contract and validation wiring with real-git fixtures; standard tier.
- **Dependencies**: F3.5.T1
- **Files**:
  - `desktop/taskdiff.go`
  - `desktop/taskdiff_test.go`
  - `desktop/taskdiff_list.go`
  - `desktop/taskdiff_file.go`
  - `desktop/frontend/bindings/`

### F4.1.T2 — taskdiff tab, task page action and the lazy diff editor

Implements the skeleton of C11 of docs/arch/001-ide-navigation-and-task-review.md
and its frontend contract (the `taskdiff` tab kind of *Interfaces / Frontend
contracts*); decision D13. Delivers FR-21 (action), FR-25 (rendering path),
NFR-4, NFR-5, NFR-10.

In `desktop/frontend/src/tabs.ts` add the tab kind `{kind: "taskdiff";
project; task}` with key `taskdiff:<project>:<task>`, so opening it twice
focuses the same tab. In `src/App.tsx` render it and pass
`onOpenTaskDiff(project, task)` to `shell/TaskPage.tsx`, whose header offers
"Changes side by side" when `Git.TaskSource` says there is a source, and
otherwise says there is nothing to compare yet (FR-21). Create
`src/taskDiffView.ts` (pure) with the inputs the view needs: status letter
and label for A/M/D/R, the rename label `old → new`, and which notice a
file gets (F4.4 completes it). Create `src/shell/TaskDiffTab.tsx` (main
bundle, no Monaco): calls `Git.TaskDiff`, shows a bare file list, and on a
choice calls `Git.TaskDiffFile` and renders `TaskDiffEditor`. Create
`src/shell/TaskDiffEditor.tsx`, loaded lazily with the same `onceLoader` +
`ErrorBoundary` pattern as the file editor (`src/chunkLoad.ts:7-19`,
`shell/ErrorBoundary.tsx:6-22`), importing Monaco only through
`shell/monacoSetup.ts`: `monaco.editor.createDiffEditor` with `readOnly`,
`originalEditable: false`, `renderSideBySide: true` and a bounded
`maxComputationTime`, its models under an `orch-diff:` URI scheme so they
never collide with the file editor's `Uri.file(root/path)` models
(`FileEditor.tsx:96-97`), disposed on unmount. Create the i18n part
`src/i18n/parts/taskdiff.ts` (en, es, pt) with the labels and the coded
texts `code.git.bad_ref`, `code.git.bad_task_id`, `code.git.no_base`,
`code.git.no_merge_base`, `code.git.task_no_source`, and register it in
`src/i18n/en.ts`, `es.ts`, `pt.ts`.

Write the tests below first and see each fail before implementing.

Done when: these tests pass — in `desktop/frontend/src/tabs.test.ts`: a
`taskdiff` tab's key is `taskdiff:<project>:<task>`, opening the same task
twice keeps one tab, two tasks give two tabs; in
`desktop/frontend/src/taskDiffView.test.ts`: the four statuses map to their
letters and a rename reads `d.txt → e.txt`; `src/bundle.test.ts` still
passes (TaskDiffTab reaches no Monaco statically); `pnpm typecheck` passes
with every key in en, es and pt.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: React and lazy-chunk wiring on known patterns; standard tier.
- **Dependencies**: F4.1.T1
- **Files**:
  - `desktop/frontend/src/tabs.ts`
  - `desktop/frontend/src/tabs.test.ts`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/shell/TaskPage.tsx`
  - `desktop/frontend/src/shell/TaskDiffTab.tsx`
  - `desktop/frontend/src/shell/TaskDiffEditor.tsx`
  - `desktop/frontend/src/taskDiffView.ts`
  - `desktop/frontend/src/taskDiffView.test.ts`
  - `desktop/frontend/src/i18n/parts/taskdiff.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`

## F4.2 — Package: diff list

### F4.2.T1 — Source fallback, merge-base and the changed-file list

Implements *Source resolution* (the branch fallback) and *List* of C5 of
docs/arch/001-ide-navigation-and-task-review.md. Delivers FR-21, FR-22,
FR-23, FR-24 and NFR-8 (list).

Fill `branchSource` and `taskDiffList` in `desktop/taskdiff_list.go`
(signatures from F4.1.T1; do not edit `taskdiff.go`). `branchSource`: as the
dashboard does (`internal/dashboard/reviewroutes.go:77-94`) but through the
hardened runner, `orch/<id>` (`worktree.NewManager(P, false).BranchName`),
else `origin/orch/<id>`, each checked with `rev-parse --verify --quiet
<ref>^{commit}` in the project root; `WorktreeGone` is true when a branch is
used; neither gives `Kind: "none"` and `git.task_no_source`. `taskDiffList`:
the base ref is `origin/<base>`, else `<base>`, else `git.no_base {base}`;
`merge-base <baseSha> <headSha>` (none: `git.no_merge_base {base}`); then
for a live worktree, run in the worktree, `diff --name-status -z -M
--no-ext-diff --no-textconv <mergeBase> --` (committed and uncommitted
tracked changes) plus `ls-files --others --exclude-standard -z` (untracked,
not ignored, as `A`); for a branch, run in the project root, `diff
--name-status -z -M --no-ext-diff --no-textconv <mergeBase> <tipSha> --`.
Parse renames (`R<score>` with old and new paths) into `R` with `OldPath`,
copies are not requested. Fill `BaseRef`, `MergeBase` (full sha), `Head`
(the tip sha for a branch, empty for live), and cap at
`maxTaskDiffFiles = 1000` with `Truncated`. Each git call uses
`gitReadTimeout` (`git.go:65`).

Write the tests below first and see each fail against the stubs. Real git:
an orch project with an `origin` (a bare repo in the temp dir) and a task
worktree.

Done when: these tests pass in `desktop/taskdiff_list_test.go` — a file the
agent edited and did not commit is listed `M`; a new file not `git add`ed is
listed `A`; added, modified, deleted and renamed files give A, M, D and R
with the rename's old path; after the worktree is removed the list comes
from `orch/<id>` with `WorktreeGone`; with only `origin/orch/<id>` left that
ref is used; after new commits land on the base branch, files the task did
not touch are not listed; `origin/<base>` is preferred over `<base>`; a
missing base gives `git.no_base` naming it; no worktree and no branch gives
`git.task_no_source`; a list over a lowered cap reports `Truncated`.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Git plumbing with many real-repo cases; standard tier with a precise brief.
- **Dependencies**: F4.1.T1, F2.1.T1
- **Files**:
  - `desktop/taskdiff_list.go`
  - `desktop/taskdiff_list_test.go`

## F4.3 — Package: file sides

### F4.3.T1 — Both sides of one changed file, capped and binary-aware

Implements *One file* of C5 and decision D12 of
docs/arch/001-ide-navigation-and-task-review.md. Delivers FR-25, FR-26,
NFR-1 and NFR-8 (one file).

Fill `taskDiffSides` in `desktop/taskdiff_file.go` (signature from F4.1.T1;
do not edit `taskdiff.go`). Left: `show --no-textconv <mergeBase>:<oldPath
or path>` (missing for `A`). Right: for a live source, the file read through
the worktree's `os.Root` (missing for `D`); for a branch, `show
--no-textconv <head>:<path>`. Each side is capped at `maxRead + 1` through
`MaxOut` (capped means `TooLarge`) and a NUL byte in its first 8 KiB means
`Binary`; neither ships text. Paths go through `gitRelPath`
(`git.go:405-426`); shas must be full hex. Tests call `taskDiffSides` with a
`TaskSource` built in the test, so they do not depend on F4.2's
`branchSource`.

Write the tests below first and see each fail against the stub. Real git
fixtures as in F4.1.T1.

Done when: these tests pass in `desktop/taskdiff_file_test.go` — a modified
file gives its base text on the left and its uncommitted worktree text on
the right; an added file has a missing left; a deleted file a missing right;
a renamed file reads its old path on the left; a branch source reads the
right side at `head`; a PNG gives `Binary` and a 2 MiB text file `TooLarge`
with no text; a path with `..` or an absolute path is refused; a symlink in
the worktree pointing outside it is not followed (NFR-1); a non-hex sha is
refused.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Bounded reads with clear rules; standard tier.
- **Dependencies**: F4.1.T1, F2.1.T1
- **Files**:
  - `desktop/taskdiff_file.go`
  - `desktop/taskdiff_file_test.go`

## F4.4 — Package: diff view

### F4.4.T1 — Task diff view: header, list, keyboard, refresh, notices

Implements C11 of docs/arch/001-ide-navigation-and-task-review.md. Delivers
FR-22, FR-23, FR-24, FR-25, FR-26, FR-27, FR-28, NFR-4, NFR-8 (render),
NFR-10, NFR-12.

Complete `desktop/frontend/src/taskDiffView.ts` (pure): the header inputs
(live worktree, or committed branch "because the worktree is gone"; the base
ref; the short merge-base), the list selection with `moveSelection`, which
notice a file gets (binary, too large, an error, a truncated list), and
whether "open in editor" is offered (live source only, FR-28). Finish
`src/shell/TaskDiffTab.tsx` over it: header, refresh (calls `Git.TaskDiff`
again, FR-27), the file list with A/M/D/R and `old → new`, ↑/↓/Enter with a
visibly marked selection, "open in editor" opening `{kind: "file", root:
worktree root, path}`, and the notices; coded errors through
`src/coded.ts`. Finish `src/shell/TaskDiffEditor.tsx`: read-only both sides,
an empty side for a missing one, and when `maxComputationTime` is exceeded
the view says the diff was not computed. Source Control's `shell/GitDiff.tsx`
is not touched (NFR-4). Copy in en, es and pt in
`src/i18n/parts/taskdiff.ts`. Add a short "Task diff" paragraph to
`desktop/README.md` (what it compares, the worktree-gone fallback, that it is
read-only).

Write the tests below first and see each fail before implementing.

Done when: these tests pass in `desktop/frontend/src/taskDiffView.test.ts` —
a live source's header says live and offers "open in editor"; a branch
source with `worktreeGone` says committed branch because the worktree is gone
and does not offer it; the header names `origin/main` and a 7-character
merge-base; selection moves through the list and stops at the ends; a
`binary` side, a `tooLarge` side and an error each pick their notice; a
truncated list picks its notice. The F4.1.T2 tests and Source Control's
existing tests (`src/scm.test.ts`) pass unchanged; `pnpm typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: UI over fixed contracts with pure helpers; standard tier.
- **Dependencies**: F4.1.T2
- **Files**:
  - `desktop/frontend/src/taskDiffView.ts`
  - `desktop/frontend/src/taskDiffView.test.ts`
  - `desktop/frontend/src/shell/TaskDiffTab.tsx`
  - `desktop/frontend/src/shell/TaskDiffEditor.tsx`
  - `desktop/frontend/src/i18n/parts/taskdiff.ts`
  - `desktop/README.md`
