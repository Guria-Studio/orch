---
type: arch
project_id: orch
version: 0.2
depends_on:
  - docs/prd/001-ide-navigation-and-task-review.md
  - docs/arch/000-discovery.md
generated_by: orch-arch
generated_at: 2026-12-05
title: IDE navigation and task review — architecture
---

# IDE navigation and task review — architecture

Scope: `desktop/` (Go module + `desktop/frontend/`). Nothing in `internal/`,
`web/` or the root module changes; the desktop only *imports*
`internal/worktree` and `internal/config` (both already legal imports,
discovery §3.1). Line numbers are the working tree on branch
`desktop/instant-editor` unless marked "HEAD".

## Context

The desktop is a Wails v3 app whose bound Go services touch disk only through
`Files.open(root)`, an `os.Root` on a folder the portfolio matched
(`desktop/files.go:499-507`, `:516-549`), and run git only through
`Git.git` → `runGit` with an allow-list of ten subcommands
(`desktop/git.go:299-302`, `:319-351`, `:373-383`). It has no notion of a task
worktree: the task payload carries no path, branch or base
(`desktop/frontend/src/api.ts:20-42`), and the editor guesses "in a worktree"
from the path (`src/editor.ts:37-45`). File search is basename-only and
unranked (`files.go:219-254`), there is no content search, no ⌘P / ⇧⌘F
(`src/App.tsx:267-294`), and the only task diff is the dashboard's hunks of
the committed branch (`internal/dashboard/reviewroutes.go:57-101`).

The PRD adds: opening an added project's task worktrees as folders, with a
terminal in them and a confirmation before Source Control writes there (M1;
FR-29 and FR-30 were appended at the design gate), quick open (M2), project
search with jump-to-line (M3), and a read-only side-by-side diff of a task's
live worktree against its merge-base (M4).

**Design gate passed on 2026-12-05**: the user decided D1, D2 (extended to
terminals), D3 (Source Control writes allowed, behind a confirmation), D6 and
D9, and the rewording of G4, NFR-2's title and NFR-5 in the PRD.
This design builds on the instant-open work of `desktop/instant-editor`
(uncommitted today: `src/chunkLoad.ts`, `shell/ErrorBoundary.tsx`, the
`EditorPreview` and `prefetchEditor` in `shell/Files.tsx:584-641`,
`openingText` in `src/editor.ts:107-110`), which **lands before F1**.

Target size (PRD *Assumptions*, decided 2026-12-05): 50,000 tracked files.

## Components

### C1 — Task worktree resolver (Go, `desktop/worktrees.go`, new)

Responsibility: decide whether an absolute path is a task worktree of an
added orch project, and list a project's worktrees. Owns no state.

- **Layout** comes from `internal/worktree`, never re-spelled:
  `worktree.Dir(P)` = `<P>.worktrees` and `worktree.LegacyDir(P)` =
  `<P>/.worktrees` (`internal/worktree/worktree.go:115-123`); the legacy
  layout is still read and cleaned by orch (`internal/worktree/lifecycle.go:157`,
  `:366`; `internal/doctor/worktrees.go:48`), so it counts. The branch is
  `worktree.NewManager(P, false).BranchName(id)` = `orch/<id>`
  (`worktree.go:147-150`; `NewManager` has no side effects, `worktree.go:95-108`).
- **Projects** are the `projects` half of `Projects.portfolioRoots()`
  (`files.go:524-549`): only orch projects have worktrees.
- **Verification** of a candidate root `R` (all must hold, else refused):
  1. `R` is absolute and `filepath.Clean(R) == R` (no `..`, no trailing `/`).
  2. `filepath.Dir(R)` equals `worktree.Dir(P)` or `worktree.LegacyDir(P)` for
     some added project `P`; `id := filepath.Base(R)` is a valid task-id
     element (`^[A-Za-z0-9][A-Za-z0-9._-]*$`, not ending in `.lock`, no `..`).
     So `<P>.worktrees` itself is never a candidate.
  3. `os.Lstat` of the parent dir and of `R`: both real directories, **not
     symlinks**.
  4. Open `pr := os.OpenRoot(parent)` then `wr := pr.OpenRoot(id)` (Go 1.24+
     `(*os.Root).OpenRoot`, desktop is on 1.26, `desktop/go.mod:3`): the
     handle the caller gets is the verified directory, so a swap after the
     check cannot redirect later reads.
  5. Through `wr`, `.git` is a regular file `gitdir: X` (`readSmall`,
     `desktop/gitinfo.go:77-93`). `X` (joined to `R` when relative —
     `worktree.useRelativePaths`) must resolve, after `filepath.EvalSymlinks`
     on both sides, to `<P>/.git/worktrees/<name>`, and `P/.git` must be a
     directory.
  6. Back-pointer: `<P>/.git/worktrees/<name>/gitdir` (read through an
     `os.Root` on `<P>/.git/worktrees`) resolves to `R/.git`. A plain folder,
     a copy of a worktree, or another repository's worktree fails here.
- **Gone**: when step 2 matches but `R` does not exist, the error is the
  coded `files.worktree_gone` (FR-6), not "not added".
- **Listing**: reads the entries of both layout dirs, keeps those that pass
  verification, reads each one's branch from its gitdir `HEAD` (`parseHead`,
  `gitinfo.go:66-75`). No git process. Capped at `maxWorktrees = 500`.

### C2 — Widened `Files.open` (Go, `desktop/files.go`)

`open(root)` keeps today's fast path (`slices.Contains(folders(), root)` →
`os.OpenRoot`) and adds a second: `taskWorktree(root)` from C1 returns the
verified `*os.Root`. Every existing caller — `Files.*`, `Git.*` (`git.go:454`,
`:522`, `:947`, `:960`, `:1222`), `gitinfo.go:33`, `prompt.go:182` — then works
inside a worktree unchanged (FR-3). Its refusal becomes coded
(`files.not_added`, today a plain `fmt.Errorf`, `files.go:504`).

**Terminals (FR-29).** `Terminals.start` and `Terminals.OpenAgent` check
`slices.Contains(t.projects.folders(), dir)` today (`desktop/terminal.go:55`,
`:71`). Both checks are replaced by one helper, `t.allowedDir(dir)`, that calls
the widened `Files.open(dir)` and closes the root at once: an added folder or a
worktree that passes every C1 check, and the same coded refusal otherwise
(today an uncoded `fmt.Errorf`). No other path into a terminal exists, so a
terminal cannot start anywhere `Files.open` refuses. The bound signatures
(`Open(dir, cols, rows)`, `OpenAgent(dir, agent, cols, rows)`,
`terminal.go:46`, `:54`) do not change, so the bindings do not either. Limit,
stated plainly: `exec.Cmd` sets the shell's working directory by path
(`cmd.Dir = dir`, `terminal.go:75`), not by the verified handle, so a folder
swapped for a symlink between the check and the `chdir` would be followed; the
same is true of added folders today. A terminal is not a confinement boundary
either way — the shell runs with the person's rights and can `cd` anywhere —
what is confined is where the IDE starts it.

**Browser stays out.** A new `openAdded(root)` keeps the strict rule for
`Browser.listening` and `Browser.FileURL` (`desktop/browser.go:245`, `:460`).
Widening the `/_file/<token>/` route is not trivial under the same checks:
the route turns a token back into a root by scanning `folders()` on every
request (`browser.go:505-516`), the Go side does not know which worktrees the
page has open (that is page state, C9), so it would have to enumerate and
verify every project's worktrees per request or keep new state. `FileURL`
therefore stays on `openAdded`, so it never hands out a URL the route would
404.

### C3 — Hardened git reads (Go, `desktop/git.go`)

- `gitSubcommands` gains exactly `grep`, `ls-files`, `show`, `merge-base`
  (NFR-2). Each new subcommand gets a **flag allow-list** in `checkGitArgs`,
  on top of the existing deny-list (`git.go:306-312`, which stays in force):
  | Subcommand | Why it is needed | Flags allowed (before `--`) |
  | --- | --- | --- |
  | `ls-files` | quick-open listing: tracked + untracked-not-ignored (FR-11) | `--cached --others --exclude-standard -z` |
  | `grep` | content search (FR-14, NFR-3) | `--fixed-strings --ignore-case --untracked -I --null --line-number --full-name --no-column --no-color --threads=<n>` and the single token `-f-` (patterns from stdin; the separate token `-f` stays denied) |
  | `show` | a file's text at a commit, `<sha>:<path>` (FR-25) | `--no-textconv --no-ext-diff --no-color` |
  | `merge-base` | the task diff's base commit, shown in the header (FR-23) | none |
  Explicitly refused for them (defence in depth; some are also outside the
  allow-list): `--output`/`--output=*` (writes a file), `-O*`/
  `--open-files-in-pager` (runs a program), `--no-index`,
  `--no-exclude-standard`, `--textconv`, `--ext-diff`, `-f <file>` and any
  `-f<x>` other than `-f-` (reads a file outside the root). `cat-file` is **not** added: `show` with a capped
  output covers size and binary detection.
- Because `-i`, `-e`, `-p`, `-a` are already denied for every subcommand
  (`git.go:306-312`), grep uses `--ignore-case`, and the query goes in on
  **stdin** with `-f-` (`gitCall.Stdin`, `git.go:198`), so a query like
  `-p` or `--force` is data, never a flag. The stuck form `-f-` is one
  argument, not the denied `-f`, so the deny-list needs no exception for grep
  (NFR-2: the flags denied today stay denied); `git grep -f-` reads its
  patterns from stdin (checked with git 2.54).
- `git()` gains a context-taking variant
  `gitCtx(ctx, root, read, timeout, maxOut, stdin, onOut, args...)`; `git()`
  calls it with `context.Background()` (`git.go:382` today). `gitCall` gains
  `OnOut func([]byte)` so `runGit` can stream stdout while still enforcing
  `MaxOut` and the deadline (`git.go:242-297`). Cancelling `ctx` kills the
  process through `exec.CommandContext`; `WaitDelay` stays 2 s
  (`git.go:282`). The runner seam `Git.run` (`git.go:36`) keeps its
  signature, so tests still wrap it.

### C4 — `Search` service (Go, `desktop/search.go` + engines, new)

A new bound service (registered in `desktop/main.go:51-62`, its `emit` wired
like `terminals.emit`, `main.go:69-72`) holding `*Files`, `*Git` and the
running search. Two jobs:

- **Paths (quick open)** — `paths.go`: if the root has a `.git` entry (the
  rule `Git.Status` uses, `git.go:516-531`), `git ls-files --cached --others
  --exclude-standard -z` through `gitCtx`; else an `fs.WalkDir` over the
  `os.Root`'s FS (as `Find`, `files.go:238-252`). Both drop any path with a
  `.git` or `node_modules` segment (FR-11; a tracked `node_modules/` is still
  dropped), dedupe (unmerged entries repeat in `ls-files`), stop at
  `maxPaths = 100_000` and `pathsTimeout = 10 s`, and say so (`Truncated`,
  FR-12).
- **Content search** — single-flight: `Start` cancels whatever search is
  running, then runs one engine in a goroutine under
  `context.WithTimeout(searchTimeout = 20 s)` and emits `search` events in
  batches (every 100 ms or 200 matches). `Cancel(id)` cancels it.
  - `grep.go` (git repos): `git grep --null --line-number --full-name
    --no-column --no-color -I --untracked --fixed-strings [--ignore-case]
    -f-` with the query + `\n` on stdin, streamed through `OnOut`, parsed
    line by line. Files over `maxRead` (1 MiB, `files.go:47`) are dropped
    after an `Lstat` through the `os.Root` (git has no size filter); binary
    files are skipped by `-I` (git's rule: NUL in the first 8000 bytes or a
    `binary` attribute — close to, not identical with, the editor's 8 KiB
    rule, `files.go:284`). Reaching `maxSearchLines = 2000` cancels the
    process and reports `results` truncation.
  - `grepwalk.go` (no git): walk of the `os.Root` FS skipping `.git` and
    `node_modules`, a pool of `min(8, GOMAXPROCS)` readers, each file read
    through the root, skipped when > 1 MiB or NUL in its first 8 KiB, lines
    matched literally (case-folded with `unicode.SimpleFold` when
    `matchCase` is off). The walk and the readers check `ctx` per file.
  - Both build each match's snippet in Go (`snippet.go`, pure): at most
    `maxSnippet = 200` characters around the first match, with every match
    range inside it, and the match column — offsets in **UTF-16 code units**,
    which is what Monaco and JS strings index by.

### C5 — Task diff (Go, `desktop/taskdiff*.go`, new; methods on `Git`)

- **Source resolution** (`TaskSource`): validate the project root with
  `openAdded` and require it in the portfolio's `projects`; base branch from
  the project's config, loaded as `configuredAgents` does
  (`config.ResolvePaths` + `config.Load`, `desktop/chat.go:296-321`) →
  `Dispatch.BaseBranch`, default `main` (`internal/config/load.go:70`). The
  base name is validated as a ref (`^[A-Za-z0-9][A-Za-z0-9._/-]*$`, no `..`,
  `//`, `@{`, trailing `/` or `.lock`; this repo's own base is
  `desktop/wails-ide`, `.orchestrator/config.yaml:109`, so `/` is allowed).
  Then, as the dashboard does (`reviewroutes.go:77-94`) but through the
  hardened runner: source = the live worktree (C1, both layouts) if it
  verifies, else `orch/<id>`, else `origin/orch/<id>` (`rev-parse --verify
  --quiet <ref>^{commit}`); base ref = `origin/<base>`, else `<base>`.
- **List** (`TaskDiff`): `merge-base <baseSha> <headSha>`; then
  - live worktree, run in the worktree: `diff --name-status -z -M
    --no-ext-diff --no-textconv <mergeBase> --` (working tree against the
    merge-base: committed and uncommitted tracked changes) plus `ls-files
    --others --exclude-standard -z` (untracked, not ignored → `A`);
  - branch, run in the project root: `diff --name-status -z -M --no-ext-diff
    --no-textconv <mergeBase> <tipSha> --`.
  Capped at `maxTaskDiffFiles = 1000`, each git call at `gitReadTimeout`
  (`git.go:65`).
- **One file** (`TaskDiffFile`): left = `show --no-textconv <mergeBase>:<oldPath|path>`
  (absent for `A`); right = the worktree file read through the worktree's
  `os.Root` (live; absent for `D`) or `show <tipSha>:<path>` (branch). Each
  side capped at `maxRead + 1` (`MaxOut`; capped → `TooLarge`), NUL in the
  first 8 KiB → `Binary` (FR-26). Paths go through `gitRelPath`
  (`git.go:405-426`); shas must be full hex.
- **Not reused**: the dashboard endpoint (`reviewroutes.go:57-101`) diffs only
  the committed tip in the project root, returns hunks (256 KiB per file,
  `:31-33`) not full texts, signals errors as 404 text the SPA pattern-matches
  (`src/taskDiff.ts:61-71`), and runs git without the desktop's hardening
  (`reviewroutes.go:103-118`). It stays as it is for the Changes panel
  (`shell/TaskChanges.tsx:25-55`); only its ref order is reproduced.

### C6 — Global shortcuts (frontend, `src/shortcuts.ts` + `App.tsx`)

A pure `globalShortcut(e) → "quickOpen" | "search" | null` (⌘P without
⇧/⌥; ⇧⌘F without ⌥; matched on `e.key.toLowerCase()` like the existing
handler, `App.tsx:268-276`), registered by `App` as a **capture-phase**
`window` `keydown` listener that calls `preventDefault()` and
`stopPropagation()` on a match. The existing bubble listener
(`App.tsx:267-294`) is unchanged. See *Keyboard* under Decisions for the
Monaco evidence.

### C7 — Quick open (frontend, `src/quickOpen.ts`, `shell/QuickOpen.tsx`)

- `quickOpen.ts` (pure): a per-root cache `Map<root, PathIndex>` (paths,
  their lower-case form, the basename offset), a path-aware scorer and a
  top-K ranker (`limit = 50`) that re-ranks only the previous matches when
  the query extends the previous one.
- Scorer (new, not composer's): a candidate must contain the query as a
  subsequence (case-insensitive); the matched window is found with a forward
  scan to the earliest end and a backward scan to the tightest start
  (O(path length)), then scored: contiguous runs, matches at segment starts
  (after `/`, `.`, `_`, `-`, a lower→upper camelCase step), a match lying
  inside the basename, and the shorter path on ties (FR-9).
- `QuickOpen.tsx` (thin): overlay with the scope label (C9), input,
  results, ↑/↓/Enter/Esc/click (FR-10), the "only part of the folder" notice
  (FR-12), "no matching files", "open a folder first" (FR-7). Saves
  `document.activeElement` on open and restores focus on close, so a Monaco
  editor gets its cursor back.
- Data flow: on ⌘P, a cached index renders at once (NFR-6, later presses) and
  `Search.Paths` re-validates in the background; the first press in a scope
  waits for it (NFR-6, 500 ms). Window `focus` marks every cached root stale.
  No file watcher exists to drive invalidation: `desktop/watch.go:94-119`
  only polls `/api/portfolio` every 15 s for the tray label and
  notifications, and git status refresh is a window event the app raises
  itself (`src/scm.ts:218-219`, `src/gitStatus.ts:37-45`).

### C8 — Project search (frontend, `src/search.ts`, `shell/SearchPanel.tsx`)

- `search.ts` (pure): a reducer over `{id, query, matchCase, groups (sorted
  by path), total, fileCount, running, truncated, error}`; batches whose `id`
  is not the current one are dropped, so results never mix (FR-19);
  debounce 250 ms or Enter, empty query → no search (FR-14).
- The frontend makes the id (`crypto.randomUUID()`) and sets it as current
  **before** calling `Search.Start(id, …)`, so the first batch can never
  arrive for an id the page does not know yet.
- `SearchPanel.tsx` (thin): a new **Search** tab of the right panel
  (`shell/RightSidebar.tsx:16-25`), scope = the panel's `root`, which is
  `activeRoot` (`App.tsx:89-96`, the PRD's scope rule). Query box, match-case
  toggle, grouped results with highlighted ranges, "N results in M files",
  truncation / no results / error notices (FR-15, FR-18, FR-20), ↑/↓/Enter
  (NFR-12). Esc or closing the panel calls `Search.Cancel(id)`.

### C9 — Worktree scope in the shell (frontend, `src/worktrees.ts`, `shell/Worktrees.tsx`)

- `worktrees.ts` (pure): `worktreeLabel(root, opened, workspaces)` →
  "`<project> · <task id>`"; `taskWorktree(task, list)`; the session-only set
  of opened worktree roots (FR-5: never written to `desktop.json`).
- `App` keeps `opened: Map<root, {projectRoot, taskId}>` in state; opening a
  worktree sets `pickedRoot` (`App.tsx:52`) to its root, so the right panel's
  Files / Source Control / Search follow it with no other change
  (`shell/RightSidebar.tsx:96-108`). `nameOf` (`App.tsx:97`) uses
  `worktreeLabel` (FR-1 label).
- `Worktrees.tsx`: under each orch project in the sidebar
  (`shell/Sidebar.tsx:172-205`), a foldable "Worktrees" list from
  `Files.Worktrees` (FR-2), refreshed on unfold, on window focus and after
  an action fails with `files.worktree_gone` (FR-6). The task page
  (`shell/TaskPage.tsx`, header actions near `:60`) offers "Open worktree"
  when the project's list has the task's id (FR-1).
- The save guard keeps using `inTaskWorktree` (`src/editor.ts:41-45`), which
  is already true for both layouts when the root is the worktree itself.
- **Terminal (FR-29)**: each worktree row and the task page offer "Open
  terminal", which opens the existing `{kind: "terminal", root}` tab
  (`src/tabs.ts:16`) on the worktree root; the New-tab menu's terminal already
  follows `activeRoot` (`src/App.tsx:126-127`), so it opens there too while
  the worktree is picked. The tab title uses `nameOf` (`App.tsx:360-363`), so
  it carries the worktree label.
- **Source Control confirmation (FR-30)**: a pure `src/scmGuard.ts` keeps the
  session's confirmed worktree roots (`needsConfirm(root)`, `confirm(root)`)
  and uses `isTaskWorktreeRoot(root)` from `worktrees.ts` (its parent folder is
  named `*.worktrees`, the rule `inTaskWorktree` applies to files, so a
  worktree added by hand as a folder is covered too). A small
  `shell/WorktreeWriteGuard.tsx` banner — same look and wording pattern as
  `FileEditor`'s save guard (`shell/FileEditor.tsx:31-33`, `:53`, `:143-148`) —
  names `orch/<id>` and says orch may also commit and push it. It wraps every
  write call site: Stage / Unstage / Stage all / Unstage all and Commit in
  `shell/SourceControl.tsx:84`, `:226-230`, Stage / Unstage file and hunk in
  `shell/GitDiff.tsx:136-137`; for Discard, which already confirms
  (`SourceControl.tsx:71`, `:241`), the warning is added to its own dialog
  instead of a second one. Once confirmed, a root does not ask again until the
  app restarts. The guard is in the page, as the save guard is; the Go write
  path is unchanged.

### C10 — Jump to line (frontend, `src/reveal.ts`; `FileEditor.tsx`, `Files.tsx`)

- `reveal.ts` (pure): a one-shot store keyed by `tabKey` (`src/tabs.ts:20-42`):
  `requestReveal(key, pos)`, `peekReveal(key)`, `takeReveal(key)`,
  `onReveal(key, fn)`, and `clampReveal(pos, lineCount, lineLength)` (a line
  past the end goes to the last line, FR-16 / PRD assumption), plus
  `previewScrollTop(line, lineHeight = 20, viewport)`.
- Opening a search result: `open({kind:"file", root, path})` (unchanged
  identity, `tabs.ts:48-60`) then `requestReveal(key, pos)`.
- `FileEditor` (`shell/FileEditor.tsx:93-127`): after `ed.focus()`,
  `takeReveal(key)` → `setSelection` on the match + `revealLineInCenter`; and
  `onReveal(key, …)` while mounted, so a second result in the same open tab
  moves it (FR-16) and the draft is untouched.
- The instant-open preview (`EditorPreview`, `shell/Files.tsx:610-641`):
  `peekReveal` scrolls its numbered text to the line (same 12px/20px metrics
  as Monaco, `FileEditor.tsx:106-107`), leaving the reveal for Monaco to take
  when its chunk arrives. `TextView` (`Files.tsx:646-704`) starts markdown in
  source mode when a reveal is pending, since the reader has no lines.

### C11 — Task diff view (frontend, `src/taskDiffView.ts`, `shell/TaskDiffTab.tsx`, `shell/TaskDiffEditor.tsx`)

- New tab kind `{kind:"taskdiff"; project; task}`, key
  `taskdiff:<project>:<task>` (`src/tabs.ts`).
- `TaskDiffTab.tsx` (main bundle, no Monaco): header (source — live worktree
  / committed branch "because the worktree is gone" —, base ref, short
  merge-base, FR-22/23), refresh (FR-27), the file list with A/M/D/R and
  `old → new` (FR-24), ↑/↓/Enter (NFR-12), "open in editor" for a live
  source only (FR-28), and the binary / too-large / error notices (FR-26).
- `TaskDiffEditor.tsx` (lazy chunk, imports only `shell/monacoSetup.ts`):
  `monaco.editor.createDiffEditor` with `readOnly`, `originalEditable:
  false`, `renderSideBySide: true`, `maxComputationTime` bounded; models
  under an `orch-diff:` URI scheme so they never collide with the file
  editor's `Uri.file(root/path)` models (`FileEditor.tsx:96-97`). Loaded with
  the same `onceLoader` + `ErrorBoundary` pattern as the file editor
  (`src/chunkLoad.ts:7-19`, `shell/ErrorBoundary.tsx:6-22`).
- `taskDiffView.ts` (pure): status letters, rename label, list selection,
  which notice a file gets, the header text inputs.
- Source Control's diff view (`shell/GitDiff.tsx`) keeps its rendering and
  its stage/unstage behaviour (NFR-4); its only change is F1's FR-30 guard,
  which asks nothing outside task worktrees. The Changes panel is untouched.

## Data model

No storage, no migration. Runtime status stays in the orch DB, which holds
no worktree path or branch (none in `internal/state/migrations/`); the
desktop derives both from the layout functions (C1). Everything new is
in memory:

| Entity | Where | Lifetime |
| --- | --- | --- |
| Opened worktrees `{root, projectRoot, taskId}` | `App` state | session (FR-5) |
| Path index per root | `quickOpen.ts` module map | session, re-validated per open |
| Running search `{id, cancel}` | `Search` (Go) | one at a time |
| Search results | `search.ts` reducer in the panel | until the next query |
| Pending reveals | `reveal.ts` module map | until taken |
| Worktree roots confirmed for Source Control writes | `scmGuard.ts` module set | session (FR-30) |
| Task diff list / sides | `TaskDiffTab` state | until refresh or close |

`desktop.json` (`desktop/projects.go:53-59`) is not touched.

## Interfaces

Fixed in each phase's skeleton (F*.1); later packages fill bodies without
changing them. Bindings are regenerated (`wails3 generate bindings`,
`desktop/build/Taskfile.yml:191`) and committed in the skeleton.

### Go bound methods and types

```go
// C1 / C2 — desktop/worktrees.go
type TaskWorktree struct {
    TaskID string `json:"taskId"`
    Root   string `json:"root"`   // absolute, verified
    Branch string `json:"branch"` // from its HEAD; "" when detached/unreadable
    Legacy bool   `json:"legacy"` // <project>/.worktrees/<id>
}
type WorktreeList struct {
    Worktrees []TaskWorktree `json:"worktrees"`
    Truncated bool           `json:"truncated"` // more than maxWorktrees
}
func (f *Files) Worktrees(projectRoot string) (WorktreeList, error)

// C4 — desktop/search.go
type PathList struct {
    Paths     []string `json:"paths"`     // slash, relative to root, files only
    Truncated bool     `json:"truncated"` // stopped at maxPaths or pathsTimeout
    Source    string   `json:"source"`    // "git" | "walk"
}
func (s *Search) Paths(root string) (PathList, error)
func (s *Search) Start(id, root, query string, matchCase bool) error // returns at once
func (s *Search) Cancel(id string)

type SearchMatch struct {
    Line   int      `json:"line"`   // 1-based
    Column int      `json:"column"` // 1-based, UTF-16 units, first match
    Text   string   `json:"text"`   // snippet, <= maxSnippet chars
    Ranges [][2]int `json:"ranges"` // [start, end) in Text, UTF-16 units
}
type SearchFile struct {
    Path    string        `json:"path"`
    Matches []SearchMatch `json:"matches"`
}
type SearchEvent struct { // event "search", registered with application.RegisterEvent
    ID        string            `json:"id"`
    Files     []SearchFile      `json:"files"`     // this batch only
    Done      bool              `json:"done"`
    Truncated string            `json:"truncated"` // "" | "results" | "time" | "output"
    Error     string            `json:"error,omitempty"`
    ErrorCode string            `json:"errorCode,omitempty"`
    Params    map[string]string `json:"params,omitempty"`
}

// C5 — desktop/taskdiff.go (methods on Git)
type TaskSource struct {
    Kind      string `json:"kind"`   // "worktree" | "branch" | "remote" | "none"
    Root      string `json:"root"`   // worktree root when Kind == "worktree"
    Ref       string `json:"ref"`    // orch/<id> | origin/orch/<id>
    WorktreeGone bool `json:"worktreeGone"` // branch shown because no worktree
    Error, ErrorCode string; Params map[string]string // value-style, like GitStatus
}
type TaskDiffEntry struct {
    Status  string `json:"status"` // "A" | "M" | "D" | "R"
    Path    string `json:"path"`
    OldPath string `json:"oldPath,omitempty"`
}
type TaskDiffList struct {
    Source    TaskSource      `json:"source"`
    BaseRef   string          `json:"baseRef"`   // origin/main | main
    MergeBase string          `json:"mergeBase"` // full sha
    Head      string          `json:"head"`      // tip sha (branch) or "" (live)
    Files     []TaskDiffEntry `json:"files"`
    Truncated bool            `json:"truncated"` // > maxTaskDiffFiles
    Error, ErrorCode string; Params map[string]string
}
type DiffSide struct {
    Text     string `json:"text"`
    Missing  bool   `json:"missing"`  // added (left) / deleted (right)
    Binary   bool   `json:"binary"`
    TooLarge bool   `json:"tooLarge"`
}
type TaskDiffSides struct{ Base, Head DiffSide }

func (g *Git) TaskSource(projectRoot, taskID string) TaskSource
func (g *Git) TaskDiff(projectRoot, taskID string) TaskDiffList
func (g *Git) TaskDiffFile(projectRoot, taskID string, e TaskDiffEntry,
    mergeBase, head string) (TaskDiffSides, error)
```

`TaskDiffFile` re-resolves the source itself (it never trusts a root from
the page) and checks `mergeBase`/`head` are full hex shas.

### Internal seams (Go)

```go
type gitCall struct { /* existing fields */ OnOut func([]byte) } // streamed stdout
func (g *Git) gitCtx(ctx context.Context, root string, read bool, timeout time.Duration,
    maxOut int, stdin []byte, onOut func([]byte), args ...string) (gitOut, error)
func (p *Projects) taskWorktree(root string) (*os.Root, error) // C1; coded errors
func (f *Files) openAdded(root string) (*os.Root, error)       // strict, for Browser
func (t *Terminals) allowedDir(dir string) error                // Files.open + Close; used by start and OpenAgent
```

`Terminals.Open` / `OpenAgent` keep their bound signatures; only their
refusal changes (the `files.*` codes below).

### Named caps (Go)

`maxWorktrees = 500`; `maxPaths = 100_000`, `pathsTimeout = 10 s`,
`pathsMaxOut = 16 MiB`; `maxSearchLines = 2000`, `searchTimeout = 20 s`,
`maxSnippet = 200`, `searchMaxOut = 32 MiB`, `maxQuery = 1000` bytes, no
newline or NUL; `maxTaskDiffFiles = 1000`; file sides `maxRead` (1 MiB). Every
one is reported when reached (rule from `.orch/knowledge`, NFR-11).

### Coded messages (new, each with en/es/pt in `src/i18n/parts/*.ts`)

`files.not_added {root}` (replaces the uncoded text in `Files.open` and in
`Terminals`, `files.go:504`, `terminal.go:56`, `:72`), `files.not_a_worktree
{root}`, `files.worktree_gone {root}`, `search.bad_query`, `git.bad_ref
{ref}`, `git.bad_task_id {task}`, `git.no_base {base}`, `git.no_merge_base
{base}`, `git.task_no_source {task}`; `git.missing` and `git.timeout` are
reused (`git.go:215`, `:294`). The i18n check that fails `tsc` on a missing
translation (`desktop/README.md:82` at HEAD) covers NFR-10.

### Frontend contracts

```ts
// src/shortcuts.ts
export type GlobalShortcut = "quickOpen" | "search";
export function globalShortcut(e: Pick<KeyboardEvent, "key" | "metaKey" | "shiftKey" | "altKey" | "ctrlKey">): GlobalShortcut | null;
// src/quickOpen.ts
export type PathIndex = { root: string; paths: string[]; truncated: boolean; at: number };
export function buildIndex(root: string, list: PathList): PathIndex;
export function rankPaths(ix: PathIndex, query: string, limit?: number, prev?: RankState): { hits: Hit[]; state: RankState };
// src/search.ts
export function searchReducer(s: SearchState, a: SearchAction): SearchState; // drops events of another id
// src/reveal.ts
export type Reveal = { line: number; column?: number; length?: number };
export function requestReveal(key: string, r: Reveal): void;
export function peekReveal(key: string): Reveal | undefined;
export function takeReveal(key: string): Reveal | undefined;
export function onReveal(key: string, fn: (r: Reveal) => void): () => void;
// src/worktrees.ts (F1.1)
export function isTaskWorktreeRoot(root: string): boolean; // parent named *.worktrees
export function worktreeLabel(root: string, opened: Opened, workspaces: Workspace[]): string;
// src/scmGuard.ts (F1.5)
export function needsConfirm(root: string): boolean; // task worktree root not yet confirmed
export function confirm(root: string): void;
export function branchFor(root: string): string;      // "orch/<id>" for the message
// src/tabs.ts
| { kind: "taskdiff"; project: string; task: string } // key taskdiff:<project>:<task>
// events
Events.On("search", (e: { data: SearchEvent }) => …)
```

`App` passes `onOpenWorktree(projectRoot, wt)`, `onOpenTerminal(root)`,
`onOpenTaskDiff(project, task)` to `Sidebar` / `TaskPage`, and `focusSearch`
(a counter) to `RightSidebar`. The FR-30 banner's text is page copy (keys in
`src/i18n/parts/scm.ts`), not a Go code: nothing is refused on the Go side.

## Decisions

Decisions marked **(gate: decided 2026-12-05)** passed the design gate with
the user's answer recorded in them; the rest follow from the accepted
constraints or the code.

- **D1 — How the desktop learns a task's worktree, branch and base (gate:
  decided 2026-12-05 — accepted as proposed).**
  Chosen: derive them in the desktop's Go side from the layout functions
  (`internal/worktree.Dir/LegacyDir/BranchName`) plus on-disk verification
  (C1), and the base from `config.Load` (C5). Rejected: extending the task
  payload of `/p/<id>/api/tasks` (`internal/dashboard/readroutes.go:24`,
  `:45-70`) — the DB has no such field (the engine keeps worktree paths in
  memory only, `internal/worktree/worktree.go:84`), so the dashboard would
  `stat` every task on every 10 s poll (`src/api.ts:90-98`); it puts absolute
  local paths in a payload an operator can expose to stakeholders through
  `dashboard.stakeholder_routes` (`internal/dashboard/access.go:50-79`); and
  it changes `internal/` and `web/` for a desktop-only need. Tradeoff: the
  desktop duplicates the dashboard's ref-picking order (C5) instead of sharing
  it.
- **D2 — Where the confinement widens (gate: decided 2026-12-05 — accepted,
  extended to terminals).** Chosen: inside `Files.open`, by structural
  verification on an `os.Root` handle (C1/C2), so every Files/Git method works
  in a worktree with no per-method change. The user asked for a terminal in a
  task worktree in this delivery (FR-29): `Terminals` now admits a folder
  only through the same `Files.open` (C2, `allowedDir`), so there is no second
  path past the checks. Browser's file route stays on added folders
  (`openAdded`) — not trivial under the same checks (C2). Rejected: (a) adding
  worktree roots to `folders()` / the portfolio — they would become projects,
  show in the sidebar and be saved (FR-5 forbids); (b) a path-prefix check
  (`strings.HasPrefix(root, P+".worktrees/")`) — passes symlinks, plain
  folders and copies (FR-4); (c) a terminal-specific worktree check — a
  second gate to keep in step with C1. Tradeoff: each call into a worktree
  costs a few `Lstat`s and two 512-byte reads on top of today's in-process
  portfolio request (`files.go:524-548`); the shell's working directory is
  set by path, not handle (C2, *Risks*).
- **D3 — Source Control in an opened worktree may stage, unstage, discard and
  commit, behind a confirmation (gate: decided 2026-12-05 — writes allowed,
  with FR-30's confirmation).** Chosen: the writes fall out of D2 with no Go
  change; before the first write in a task worktree the page asks, naming
  `orch/<id>` and saying orch may also commit and push it (C9, `scmGuard.ts`,
  `WorktreeWriteGuard.tsx`), the same pattern as the editor's first-save
  guard. The PRD's G4 now says the *new* features use git read-only and Source
  Control keeps its writes, in worktrees behind that confirmation. Rejected:
  read-only Source Control in worktrees (a `readOnly` flag on the Git write
  path); no confirmation. Tradeoff: the operator can fix up an agent's work in
  place, but a commit there can still race the engine's own `CommitPending` /
  push on that branch (`internal/worktree/worktree.go:13-16`); the
  confirmation makes that visible, it does not lock anything. The guard lives
  in the page, as the save guard does: a call made to `Git.*` from elsewhere
  is not asked.
- **D4 — Keyboard: capture-phase listener for ⌘P / ⇧⌘F.** Closes the PRD's
  open question 1. Evidence from `desktop/frontend/node_modules/monaco-editor`
  (0.58.0): Monaco binds **neither** key. Its bindings near them are ⌘F
  (`esm/vs/editor/contrib/find/browser/findController.js:433-441`), ⌥⌘F on
  mac (`findController.js:809-818`), ⌥⌘P inside the find widget
  (`esm/vs/editor/contrib/find/browser/findModel.js:45-46`) and F1 for the
  command palette
  (`esm/vs/editor/standalone/browser/quickAccess/standaloneCommandsQuickAccess.js:52-64`).
  Monaco stops a keydown only when a binding matches or a chord is pending
  (`esm/vs/editor/standalone/browser/standaloneServices.js:235-242`;
  `esm/vs/platform/keybinding/common/abstractKeybindingService.js:219-255`)
  or during IME composition
  (`esm/vs/editor/browser/controller/editContext/textArea/textAreaEditContextInput.js:116-122`,
  `…/editContext/native/nativeEditContext.js:346-352`); a ⌘-chord never
  produces input. The Wails default macOS menu has no ⌘P / ⇧⌘F item
  (`wails/v3@v3.1.0/pkg/application/menu_darwin_shared.go:13-22`,
  `roles.go:68-137`; the Print / Find-and-Replace items with those
  accelerators exist, `menuitem_roles.go:281-289`, `:335-343`, but are not in
  it), and the app sets only a tray menu (`desktop/main.go:122-129`). So
  today's bubble listener would already see both keys from the editor.
  Chosen anyway: a capture-phase window listener for these two keys only,
  with `preventDefault` + `stopPropagation`, because (a) Monaco's chord mode
  swallows the next key (`abstractKeybindingService.js:220-229`,
  `:231-236`) — ⌘K starts chords (`esm/vs/editor/contrib/format/browser/formatActions.js:220`),
  so ⌘K then ⌘P would be eaten; (b) a later Monaco, the diff editor or an
  `addCommand` could bind them and silently break FR-7/FR-13. Rejected:
  `editor.addCommand` per editor instance (needs Monaco loaded, misses the
  terminal, the diff editor and plain views); relying on bubble (works on
  0.58 only by absence). Note: for the same chord reason, **⌘K pressed inside
  the editor never reaches the sidebar search today**; FR-7 only asks that
  ⌘K keep its meaning, so it is left alone (capturing ⌘K would break
  Monaco's ⌘K chords).
- **D5 — Quick open: one listing call, ranking on the page.** Chosen:
  `Search.Paths(root)` returns all paths once per scope (capped), cached per
  root on the page and re-validated on each ⌘P and on window focus; ranking
  in `quickOpen.ts`. Rejected: server-side filtering per keystroke — an IPC
  round trip plus an in-process portfolio request per key
  (`files.go:502-507`) against a 100 ms budget (NFR-6), and a second ranker
  to keep in step; a file watcher for invalidation — none exists
  (`watch.go:94-119` polls the portfolio), and fsnotify would be a new Go
  dependency (excluded). Tradeoff: ~50k strings (≈3–4 MB JSON) cross the
  bridge on the first ⌘P per scope; a file created outside the app shows up
  on the next ⌘P or focus, not live.
- **D6 — A new path scorer, composer's left alone (gate: decided 2026-12-05
  — accepted as proposed; the @-mention scorer stays unchanged).** Chosen: a
  path-aware scorer in `quickOpen.ts` (C7). Rejected: reusing
  `fuzzyScore`/`rankPaths` (`src/composer.ts:11-27`, `:74-81`): it matches the
  leftmost subsequence greedily with no notion of segment starts, so on 50k
  paths a query like `fe/edi` ranks many scattered `desktop/frontend/…`
  matches by gap count alone, and `rank` sorts the whole list each keystroke
  (`composer.ts:29-35`). Alternative worth weighing: generalise composer's
  scorer into the new one and switch the @-mention menu to it (one ranker,
  but changes @-mention ordering and `composer.test.ts` in this work).
- **D7 — Search transport: page-made id, streamed events, single-flight.**
  Chosen: `Search.Start(id, …)` returns at once; results arrive as `search`
  events in batches; a new `Start` cancels the running search; `Cancel(id)`
  for Esc / close; the 20 s cap is the context deadline. Rejected: one
  blocking call returning everything — bound methods take no context
  (discovery §3.2), so a superseded call could not be stopped, and a walk
  cannot show first results within 2 s (NFR-7); polling a results buffer —
  more calls, same Go state. Tradeoff: a little shared state in `Search`
  (one running search for the whole window).
- **D8 — git grep's pattern on stdin, flags allow-listed per subcommand.**
  Chosen: C3. Rejected: `-e <query>` / a positional pattern —
  `checkGitArgs` scans every argument before `--` against the deny-list
  (`git.go:324-332`), so a query `-p` or `--force` would be refused, and
  `-e` itself is denied; relying on the deny-list alone for the new
  subcommands — it does not know `--output`, `-O`, `--no-index`.
- **D9 — Where project search lives (gate: decided 2026-12-05 — the right
  panel's Search tab, as proposed).** Chosen: a Search tab in the
  right panel, next to Files and Source Control, so the editor stays in view
  while results are walked. Alternative: a main-area tab (`kind: "search"`)
  with the full width for snippets. Tradeoff: the panel is narrower
  (`RightSidebar`'s width), so snippets wrap or clip sooner.
- **D10 — Which engine runs.** Chosen: `git grep` / `ls-files` when the root
  has a `.git` entry (the rule `Git.Status` already applies, `git.go:516-531`;
  linked worktrees' `.git` file counts), the Go walk otherwise. Rejected:
  asking `git rev-parse --show-toplevel` so a sub-folder of a repository also
  uses git — inconsistent with Source Control, which already says such a
  folder is not a repository. Tradeoff: in an added sub-folder of a repo,
  `.gitignore` is not honoured (the PRD's rule for folders without git).
- **D11 — Jump to line is a one-shot reveal store.** Chosen: C10. Rejected:
  a position in the file tab (`tabs.ts:5-18`) — it would make two tabs for
  one file or need identity rules that ignore it, and a stored position
  re-applies on every remount (each tab switch remounts the editor,
  `FileEditor.tsx:19-20`).
- **D12 — Task diff is desktop-native.** Chosen: C5 on the hardened runner.
  Rejected: extending the dashboard's `/api/task/{id}/diff` — committed tip
  only, project root only, hunks without full texts, unhardened runner
  (`reviewroutes.go:95`, `:103-118`). Both sides come back from one
  `TaskDiffFile` call (not `Files.Read` from the page for the live side), so
  binary/size flags and the rename's old path are judged in one place.
- **D13 — The diff editor is a separate lazy chunk on `monacoSetup.ts`, with
  `orch-diff:` model URIs.** Rejected: reusing `Uri.file(root/path)` —
  `FileEditor` disposes any model at its file URI on mount
  (`FileEditor.tsx:96-97`), which would destroy a diff's model if the same
  file is open.

### Assumptions (no alternative worth a decision)

- `TaskDiff` on a live worktree detects a rename only when git knows the new
  path (committed or staged); a plain `mv` the agent never `git add`ed shows
  as D + A. The engine commits before pushing
  (`internal/worktree/worktree.go:13-16`), so finished work is committed.
- NFR-5 now reads "opening ⌘P/⇧⌘F does not trigger loading a Monaco chunk"
  (reworded at the gate, 2026-12-05). The instant-editor change prefetches the
  editor chunk once the window is idle (`App.tsx:152`,
  `src/chunkLoad.ts:36-43`), so in a fresh window Monaco does load ~2 s after
  start whatever the person opens; the NFR-5 check stubs `prefetchEditor` or
  checks before idle.

## Risks

- **First ⌘P on 50k files misses 500 ms** (git `ls-files --others` walks
  untracked dirs; ~3–4 MB over the bridge). *Mitigation:* the F2.2 test
  builds a 50k-file fixture and times `Paths`; if the bridge dominates,
  switch `Paths` to one `\n`-joined string (a type change inside F2, before
  F2.4 consumes it), and pre-fetch the index for the active root on idle.
- **Ranking 50k paths per keystroke over 100 ms** on the main thread.
  *Mitigation:* O(length) scorer, top-K instead of a full sort, incremental
  narrowing; `quickOpen.test.ts` asserts a 50k synthetic rank under a
  generous bound; a Web Worker is the fallback, not the plan.
- **git grep output on minified files** (one 900 KB line per match).
  *Mitigation:* `searchMaxOut` stops the process and reports `output`
  truncation; snippets are cut in Go before they cross the bridge.
- **Monaco diff on a large, heavily changed file exceeds 1 s** (NFR-8).
  *Mitigation:* `maxComputationTime`; past it Monaco shows the files without
  a computed diff, and the view says so.
- **git version features** (`--no-column`, `-f-`, relative worktree links).
  *Mitigation:* the git tests run the real binary on the CI runners
  (`desktop/git_test.go:256-267` pattern); C1 handles absolute and relative
  `gitdir` links.
- **Confinement bypass** through a crafted `.git` file or symlink.
  *Mitigation:* C1's six checks, done on the opened handle; a table test per
  FR-4 case (foreign project, symlinked id, symlinked `.worktrees`, the
  `.worktrees` dir itself, `..`, plain folder, copy of a worktree, mismatched
  back-pointer) plus a symlink inside an opened worktree pointing out
  (NFR-1), all on Linux CI too (NFR-13).
- **Bindings drift** (CI does not check, discovery §8.2). *Mitigation:* only
  skeleton packages change bound signatures, and they commit the regenerated
  `desktop/frontend/bindings/`. FR-29 changes no bound signature.
- **A terminal started in the wrong folder** (FR-29): a regression in C1, or a
  folder swapped between the check and the shell's `chdir` (C2), starts a
  shell — a process with the person's full rights — outside the worktree.
  *Mitigation:* `Terminals` has a single admission point (`allowedDir` →
  `Files.open`), F1.4 depends on F1.2 so the terminal is never wired to a
  partial check, and its tests replay the FR-4 refusals through
  `Terminals.Open`. *Proposal, not applied:* add `desktop/terminal.go` and
  `desktop/worktrees.go` to `gate.critical_paths`, next to the
  `desktop/files.go`, `desktop/git.go` and `desktop/browser.go` that
  discovery §11.1 already proposes.
- **Source Control writes racing the engine** in a worktree (D3). *Mitigation:*
  FR-30's confirmation names the branch and the risk; nothing is locked.

### PRD tension

Resolved at the design gate (2026-12-05): NFR-5 reworded; G4 reworded so the
read-only promise covers the new features, with Source Control's writes in
worktrees behind FR-30. Nothing in the PRD was found unbuildable.

## Requirement coverage

| Requirement | Component(s) |
| --- | --- |
| FR-1 | C1 `Files.Worktrees`, C9 (task page action, label) |
| FR-2 | C1 listing, C9 `Worktrees.tsx` |
| FR-3 | C2 widened `Files.open` (Files, Git, gitinfo, prompt), C4/C8 (F2, F3) in worktree roots; save guard `editor.ts:41-45` |
| FR-4 | C1 verification, C2 |
| FR-5 | C9 session-only `opened` set; no `Projects.Add` call |
| FR-6 | C1 `files.worktree_gone`, C9 refresh and messages; draft kept by `docReducer` "failed" (`src/editor.ts:59-74`) |
| FR-7 | C6, C7 |
| FR-8 | C7 scorer |
| FR-9 | C7 scorer |
| FR-10 | C7 `QuickOpen.tsx`, `openTab` focus-existing (`tabs.ts:48-55`) |
| FR-11 | C4 `paths.go` (`ls-files --cached --others --exclude-standard`, segment filter), walk skips |
| FR-12 | C4 `maxPaths` + `Truncated`, C7 notice |
| FR-13 | C6, C8 (right-panel tab, focus) |
| FR-14 | C4 `--fixed-strings [--ignore-case]`, walk literal match; C8 debounce/Enter |
| FR-15 | C4 snippet + ranges, C8 grouping and totals |
| FR-16 | C10 |
| FR-17 | C4 (`-I`, 1 MiB `Lstat` filter, `--untracked`, segment filter; walk rules) |
| FR-18 | C4 `Truncated`, C8 notice |
| FR-19 | C4 single-flight + `Cancel`, C8 id filter |
| FR-20 | C4 `git.missing` / errors in `SearchEvent`, C8 "no results" |
| FR-21 | C5 `TaskSource`, C11 action on the task page |
| FR-22 | C5 source resolution + untracked listing, C11 header |
| FR-23 | C5 base ref + `merge-base`, `git.no_base`, C11 header |
| FR-24 | C5 `--name-status -M`, C11 list |
| FR-25 | C5 `TaskDiffFile`, C11 `TaskDiffEditor` read-only |
| FR-26 | C5 `Binary`/`TooLarge`, C11 notice |
| FR-27 | C11 refresh → `TaskDiff` again |
| FR-28 | C11 open-in-editor (live only) → file tab on the worktree root (C2) |
| FR-29 | C2 `Terminals.allowedDir` → `Files.open`; C9 "Open terminal" actions, tab label |
| FR-30 | C9 `scmGuard.ts`, `WorktreeWriteGuard.tsx` at every Source Control write site |
| NFR-1 | C1, C2 (files, git, terminals' starting folder), `os.Root` everywhere; C5 `gitRelPath`; table tests |
| NFR-2 | C3 (exactly four subcommands, per-subcommand flag allow-lists, deny-list kept) |
| NFR-3 | C4 (`git grep` / Go walk; no new binary or dependency) |
| NFR-4 | C11 only; `GitDiff.tsx` keeps its behaviour outside task worktrees (FR-30 guard only) |
| NFR-5 | C7/C8 in the main bundle without Monaco; C11 editor lazy; reworded NFR-5, see *Assumptions* |
| NFR-6 | C4 `Paths`, C7 cache + ranker; perf tests in F2.2/F2.3 |
| NFR-7 | C4 streaming engines, C8 |
| NFR-8 | C5 (two cheap git calls + one `show`), C11 `maxComputationTime` |
| NFR-9 | Go work off the UI thread (bound calls, goroutines); C7 O(n) ranker; Monaco diff in its worker (`monacoSetup.ts:17-37`) |
| NFR-10 | coded messages + i18n parts per phase |
| NFR-11 | named caps (Interfaces), cancellation via context + `exec.CommandContext` |
| NFR-12 | C7, C8, C11 keyboard paths |
| NFR-13 | no macOS-only calls; tests on the Linux `desktop-test` job (`.github/workflows/desktop.yml:40-44`) |

## Work breakdown

Phases start at F1: `specs/` holds only its README and `tasks.json` only
`F0.T1`. Every Go package runs `cd desktop && CGO_ENABLED=0 go test -tags
purego ./...` and every frontend package `pnpm typecheck && pnpm test`
(`.github/workflows/desktop.yml:40-44`). Shared files of a phase (bound
signatures, `desktop/frontend/bindings/**`, `main.go`, `App.tsx`, i18n
index files `src/i18n/{en,es,pt}.ts`, `src/tabs.ts`) belong to its skeleton.

### F1 — Task worktrees open in the IDE (M1: FR-1..FR-6, FR-29, FR-30; NFR-1, NFR-10, NFR-13)

- **F1.1 — skeleton**: `Files.Worktrees` and `taskWorktree` with the layout
  match and the `.git`-link check (steps 1, 2, 5); `open` widened, `openAdded`
  for Browser, coded `files.*` errors; bindings regenerated; `worktrees.ts`
  with `worktreeLabel` and `isTaskWorktreeRoot`; `App` state for opened
  worktrees, `nameOf`, the `onOpenWorktree` and `onOpenTerminal` callbacks
  threaded to `Sidebar` and `TaskPage` with bare buttons; i18n part
  `worktrees.ts` registered. One Go test that creates a
  real `git worktree add` under `<P>.worktrees/T1` and lists + reads a file
  through `Files.List` / `Files.Read` on it. Files/dirs:
  `desktop/worktrees.go`, `desktop/worktrees_test.go`, `desktop/files.go`,
  `desktop/browser.go`, `desktop/frontend/bindings/`,
  `desktop/frontend/src/worktrees.ts`, `desktop/frontend/src/worktrees.test.ts`,
  `desktop/frontend/src/App.tsx`, `desktop/frontend/src/i18n/parts/worktrees.ts`,
  `desktop/frontend/src/i18n/en.ts`, `desktop/frontend/src/i18n/es.ts`,
  `desktop/frontend/src/i18n/pt.ts`, `desktop/frontend/src/shell/Sidebar.tsx`,
  `desktop/frontend/src/shell/TaskPage.tsx` (the props the callbacks are
  threaded through).
- **F1.2 — confinement hardening** (FR-4, FR-6, NFR-1): the remaining C1
  checks (symlinks at both levels, `OpenRoot` from the parent, back-pointer,
  `EvalSymlinks` comparison, relative links, legacy layout, gone detection,
  `maxWorktrees`), and the table test of every refusal plus a symlink out of
  an opened worktree through `Files.Read`/`Write`/`List`/`Git.Status`.
  Files/dirs: `desktop/worktrees.go`, `desktop/worktrees_test.go`,
  `desktop/files_test.go`. Depends on: F1.1.
- **F1.3 — worktrees in the shell** (FR-1, FR-2, FR-5, FR-6 UI, FR-29 UI):
  the sidebar's per-project Worktrees list, the task page's "Open worktree"
  and "Open terminal", the same actions on each worktree row, the scope label,
  refresh on focus/unfold/gone, `files.worktree_gone` shown on file actions
  (translated via `src/coded.ts`), copy in en/es/pt. Files/dirs:
  `desktop/frontend/src/shell/Worktrees.tsx`,
  `desktop/frontend/src/shell/Sidebar.tsx`,
  `desktop/frontend/src/shell/TaskPage.tsx`,
  `desktop/frontend/src/worktrees.ts`, `desktop/frontend/src/worktrees.test.ts`,
  `desktop/frontend/src/i18n/parts/worktrees.ts`, `desktop/README.md`,
  `desktop/frontend/src/shell/Files.tsx`,
  `desktop/frontend/src/shell/FileEditor.tsx` (both show a binding error as
  its English message today, `Files.tsx:24`, `FileEditor.tsx:10`; they switch
  to `src/coded.ts`'s `errorText` and report `files.worktree_gone` so the list
  refreshes). Depends on: F1.1.
- **F1.4 — terminal in a worktree** (FR-29, NFR-1): `Terminals.allowedDir`
  through `Files.open`, used by `start` and `OpenAgent` (one admission point,
  coded refusal); tests with a real worktree (the shell's `cmd.Dir` is the
  worktree root) and the FR-4 refusals replayed through `Terminals.Open`
  (no process started). Files/dirs: `desktop/terminal.go`,
  `desktop/terminal_test.go`, `desktop/frontend/src/shell/Terminal.tsx` (it
  prints a refusal as its English message, `Terminal.tsx:62`; it switches to
  `src/coded.ts`'s `errorText`, NFR-10). Depends on: F1.2 (never wired to a
  partial check).
- **F1.5 — Source Control confirmation in worktrees** (FR-30): `scmGuard.ts`
  + test, `WorktreeWriteGuard.tsx`, the guard at every write site of the
  panel and the diff tab, the warning inside Discard's existing dialog, copy
  in en/es/pt (in the existing `scm` part, already registered). Files/dirs:
  `desktop/frontend/src/scmGuard.ts`, `desktop/frontend/src/scmGuard.test.ts`,
  `desktop/frontend/src/shell/WorktreeWriteGuard.tsx`,
  `desktop/frontend/src/shell/SourceControl.tsx`,
  `desktop/frontend/src/shell/GitDiff.tsx`,
  `desktop/frontend/src/i18n/parts/scm.ts`. Depends on: F1.1.

### F2 — Quick open ⌘P (M2: FR-7..FR-12; NFR-2, NFR-3, NFR-5, NFR-6, NFR-11, NFR-12)

- **F2.1 — skeleton**: C3 complete (all four subcommands with their flag
  allow-lists and refusals, `gitCtx`, `OnOut` streaming in `runGit`, the
  NFR-2 test that the allow-list differs from today's by exactly four and
  that each write subcommand / denied flag is refused through the new
  paths); `Search` service registered in `main.go` with `Paths` delegating to
  a stub `listPaths` and `Start`/`Cancel` declared (bodies in F3);
  `SearchEvent` registered; bindings regenerated; `shortcuts.ts` + test, the
  capture listener in `App`; a bare `QuickOpen.tsx` that lists the stub's
  paths and opens one; i18n part `navigation.ts` registered. Files/dirs:
  `desktop/git.go`, `desktop/git_test.go`, `desktop/search.go`,
  `desktop/paths.go`, `desktop/main.go`, `desktop/frontend/bindings/`,
  `desktop/frontend/src/shortcuts.ts`, `desktop/frontend/src/shortcuts.test.ts`,
  `desktop/frontend/src/App.tsx`, `desktop/frontend/src/shell/QuickOpen.tsx`,
  `desktop/frontend/src/quickOpen.ts` (the C7 contract with a substring
  stub ranker), `desktop/frontend/src/i18n/parts/navigation.ts`,
  `desktop/frontend/src/i18n/en.ts`, `desktop/frontend/src/i18n/es.ts`,
  `desktop/frontend/src/i18n/pt.ts`. Depends on: F1.3, F1.4, F1.5.
- **F2.2 — path listing** (FR-11, FR-12, NFR-6, NFR-11): `listPaths` for git
  and walk, segment filter, dedupe, caps, timeout, truncation; tests incl. an
  ignored file, an untracked file, tracked `node_modules`, a worktree root,
  and a timed 50k-file fixture. Files/dirs: `desktop/paths.go`,
  `desktop/paths_test.go`. Depends on: F2.1.
- **F2.3 — ranking** (FR-8, FR-9, NFR-6): `quickOpen.ts` index, scorer,
  top-K, incremental narrowing, cache with staleness; tests with the PRD's
  examples (`fe/edi`, `editor.ts` vs `editor.test.ts`, `FileEditor`) and a
  50k synthetic timing. Files/dirs: `desktop/frontend/src/quickOpen.ts`,
  `desktop/frontend/src/quickOpen.test.ts`. Depends on: F2.1.
- **F2.4 — quick open UI** (FR-7, FR-10, FR-12, NFR-12): overlay, scope
  label, keyboard, focus restore, notices, background re-validation, copy.
  Files/dirs: `desktop/frontend/src/shell/QuickOpen.tsx`,
  `desktop/frontend/src/i18n/parts/navigation.ts`. Depends on: F2.1 (the
  page calls `rankPaths` through the F2.1 contract; F2.3 replaces its body).

### F3 — Project search ⇧⌘F with jump to line (M3: FR-13..FR-20; NFR-7, NFR-9, NFR-11)

- **F3.1 — skeleton**: `Search.Start`/`Cancel` single-flight, id
  validation, batching and the event emit, with an engine interface
  `type engine func(ctx, root, q, matchCase, emit)` and a stub engine; Search
  tab in `RightSidebar` with a bare `SearchPanel.tsx` (query, results list,
  open result); `search.ts` reducer skeleton; `reveal.ts` contract;
  ⇧⌘F wired to open the panel and focus its query; a test crossing Start →
  event → reducer. `search.go` also owns the engine choice (D10) between
  `grepEngine` and `walkEngine`, declared as stubs in `desktop/grep.go` and
  `desktop/grepwalk.go` so F3.2 and F3.3 fill bodies without touching
  `search.go`. Files/dirs: `desktop/search.go`, `desktop/search_test.go`,
  `desktop/grep.go`, `desktop/grepwalk.go`,
  `desktop/frontend/src/search.ts`, `desktop/frontend/src/search.test.ts`,
  `desktop/frontend/src/reveal.ts`, `desktop/frontend/src/shell/SearchPanel.tsx`,
  `desktop/frontend/src/shell/RightSidebar.tsx`, `desktop/frontend/src/App.tsx`,
  `desktop/frontend/src/i18n/parts/navigation.ts`. Depends on: F2.4.
- **F3.2 — git grep engine** (FR-14, FR-17, FR-18, FR-19, FR-20, NFR-7,
  NFR-11): args, stdin pattern, streaming parser, size filter, caps, the
  shared `snippet.go`; tests: case, `a.b` literal, a query `-p`, NUL file,
  2 MiB file, untracked, `node_modules`, cap, cancel stops the process within
  1 s, git missing. Files/dirs: `desktop/grep.go`, `desktop/grep_test.go`,
  `desktop/snippet.go`, `desktop/snippet_test.go`. Depends on: F3.1.
- **F3.3 — walk engine** (FR-14, FR-17, FR-18, FR-19, NFR-7): confined walk,
  reader pool, binary/size rules, case folding, cancellation, timed fixture.
  Uses `snippet.go` from F3.2's contract (signature fixed in F3.1's
  `search.go` doc: `snippet(line, q string, matchCase bool) (text string,
  col int, ranges [][2]int)`). Files/dirs: `desktop/grepwalk.go`,
  `desktop/grepwalk_test.go`. Depends on: F3.2.
- **F3.4 — search panel** (FR-13, FR-15, FR-18, FR-19, FR-20, NFR-9,
  NFR-12): reducer complete, debounce, match-case toggle, grouping, totals,
  highlights, notices, keyboard, Esc/close → `Cancel`, copy. Files/dirs:
  `desktop/frontend/src/search.ts`, `desktop/frontend/src/search.test.ts`,
  `desktop/frontend/src/shell/SearchPanel.tsx`,
  `desktop/frontend/src/i18n/parts/navigation.ts`. Depends on: F3.1.
- **F3.5 — jump to line** (FR-16): `reveal.ts` + tests (clamp, peek/take,
  subscription), `FileEditor` take + subscribe, `EditorPreview` scroll,
  markdown opens in source when a reveal is pending. Files/dirs:
  `desktop/frontend/src/reveal.ts`, `desktop/frontend/src/reveal.test.ts`,
  `desktop/frontend/src/shell/FileEditor.tsx`,
  `desktop/frontend/src/shell/Files.tsx`. Depends on: F3.1.

### F4 — Task diff, side by side (M4: FR-21..FR-28; NFR-4, NFR-8)

- **F4.1 — skeleton**: `TaskSource`/`TaskDiff`/`TaskDiffFile` declared with
  their types, `TaskSource` implemented end to end for the live-worktree
  case, `TaskDiff`/`TaskDiffFile` stubs; base-branch loading and ref
  validation; bindings regenerated; `taskdiff` tab kind; `TaskDiffTab.tsx`
  with a bare list and the lazy `TaskDiffEditor.tsx` showing two texts; task
  page action; i18n part `taskdiff.ts` registered. `TaskSource` asks a stub
  `branchSource` in `desktop/taskdiff_list.go` for the branch fallback,
  `TaskDiff` delegates to a stub `taskDiffList` there, and `TaskDiffFile`
  resolves the source and delegates to a stub `taskDiffSides` in
  `desktop/taskdiff_file.go`, so F4.2 and F4.3 fill bodies without touching
  `taskdiff.go`. Files/dirs:
  `desktop/taskdiff.go`, `desktop/taskdiff_test.go`,
  `desktop/taskdiff_list.go`, `desktop/taskdiff_file.go`,
  `desktop/frontend/bindings/`, `desktop/frontend/src/tabs.ts`,
  `desktop/frontend/src/tabs.test.ts`, `desktop/frontend/src/App.tsx`,
  `desktop/frontend/src/shell/TaskPage.tsx`,
  `desktop/frontend/src/shell/TaskDiffTab.tsx`,
  `desktop/frontend/src/shell/TaskDiffEditor.tsx`,
  `desktop/frontend/src/taskDiffView.ts`,
  `desktop/frontend/src/i18n/parts/taskdiff.ts`,
  `desktop/frontend/src/i18n/en.ts`, `desktop/frontend/src/i18n/es.ts`,
  `desktop/frontend/src/i18n/pt.ts`. Depends on: F3.5.
- **F4.2 — diff list** (FR-21..FR-24, NFR-8): source fallback chain,
  `origin/<base>` before `<base>`, `merge-base`, name-status + untracked,
  rename parsing, cap; real-repo tests: uncommitted edit, untracked file,
  removed worktree → branch, `origin/orch/<id>` only, base advanced after
  branching, missing base, no source. Files/dirs: `desktop/taskdiff_list.go`,
  `desktop/taskdiff_list_test.go`. Depends on: F4.1.
- **F4.3 — file sides** (FR-25, FR-26): `show` of the base and branch side,
  live side through the worktree root, missing / binary / too-large, rename
  old path, sha and path validation. Files/dirs: `desktop/taskdiff_file.go`,
  `desktop/taskdiff_file_test.go`. Depends on: F4.1.
- **F4.4 — diff view** (FR-22..FR-28, NFR-4, NFR-12): header, list with
  statuses and keyboard, refresh, open-in-editor for live only, notices,
  Monaco diff editor read-only with `orch-diff:` models and
  `maxComputationTime`, copy. Files/dirs:
  `desktop/frontend/src/taskDiffView.ts`,
  `desktop/frontend/src/taskDiffView.test.ts`,
  `desktop/frontend/src/shell/TaskDiffTab.tsx`,
  `desktop/frontend/src/shell/TaskDiffEditor.tsx`,
  `desktop/frontend/src/i18n/parts/taskdiff.ts`, `desktop/README.md`.
  Depends on: F4.1.

Within a phase, the packages after the skeleton touch disjoint files except
where a dependency is named (F3.3 after F3.2 for `snippet.go`). Phases are
ordered F1 → F2 → F3 → F4; each skeleton depends on the previous phase's
last packages because `App.tsx` and the i18n index files are shared across
skeletons. In F1, F1.2, F1.3 and F1.5 run in parallel after F1.1, and F1.4
waits for F1.2.

*Amended while writing the specs (2026-12-05), no decision changed:* grep's
pattern flag is the single token `-f-` (C3, C4), because `-f` is on the
deny-list for every subcommand; F1.1, F1.3 and F1.4 list the shell files
their work already needed (`Sidebar.tsx`, `TaskPage.tsx`; `Files.tsx`,
`FileEditor.tsx`; `Terminal.tsx`); F3.1 and F4.1 declare the stubs their
later packages fill, so those packages own disjoint files. The specs are
`specs/f1-task-worktrees.md` … `specs/f4-task-diff.md`.
