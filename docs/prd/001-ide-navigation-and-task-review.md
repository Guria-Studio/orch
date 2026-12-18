---
type: prd
project_id: orch
version: 0.1
generated_by: orch-prd
generated_at: 2026-12-05
title: IDE navigation and task review
---

# IDE navigation and task review

## Problem

orch desktop (`desktop/`) is meant to be the IDE the operator develops in, with
orch built into it — the way Orca is an IDE first — not a dashboard with an
editor bolted on. Today it misses the three things a developer reaches for
every few minutes in any IDE: jump to a file by typing part of its path, find
a piece of text across the code base and land on the line, and read what
changed side by side. The Files panel's search matches file names only,
unranked and capped at 200, and there is no content search at all
(`docs/arch/000-discovery.md` §3.3, §3.6).

The gap is widest exactly where orch adds value. Agents work in task
worktrees (`<project>.worktrees/<task-id>`, on branch `orch/<task-id>`), which
live next to the project folder, outside anything the person added, so the
IDE refuses to open them unless the person adds each one by hand
(discovery §3.5, §10.1). The only task diff the IDE shows is the dashboard's:
hunks of the **committed** branch tip, so whatever the agent has written but
not committed yet is invisible, and there is no way to read a whole file
before and after (discovery §3.5).

So the operator leaves the IDE — for a terminal, for Orca — to find a file,
grep for a symbol, or review what an agent did. Each detour costs context and
time, and the review step, the one where the operator decides whether an
agent's work is right, is the one done with the worst tools.

## Users

- **The operator** — a single developer running orch locally. Agents do the
  work in task worktrees; the operator navigates the code, reviews what each
  agent changed and steers it from the IDE. Today they do the navigation and
  the review outside the IDE.

## Goals

- **G1** — The operator opens any file of the folder or task worktree they
  are viewing by typing part of its path, without the mouse and without
  leaving the IDE: ⌘P, a few characters, Enter.
- **G2** — The operator finds every occurrence of a text in the folder or task
  worktree they are viewing and lands on the line of any of them in one
  action.
- **G3** — The operator reviews everything an agent has changed in a task —
  committed or not — file by file, side by side, inside the IDE, with no
  terminal command.
- **G4** — None of this widens what the IDE can touch beyond the folders the
  person added and the task worktrees of those projects. The new features —
  quick open, project search and the task diff — use git read-only. Source
  Control keeps its existing writes (stage, unstage, discard, commit), now
  also in task worktrees, behind a confirmation there (FR-30). *(Reworded at
  the design gate, 2026-12-05.)*

## Non-goals

- **Instant file open** (text shown before Monaco loads, Monaco prefetch, the
  error boundary with retry). Delivered separately on branch
  `desktop/instant-editor`; this PRD assumes it.
- **Searching the whole portfolio at once.** ⌘P and ⌘⇧F search the folder or
  worktree being viewed, one at a time.
- **Replace / search-and-replace, regular-expression search, whole-word
  search.** The first version of content search is literal text, with a
  case-sensitivity switch (see *Assumptions*).
- **Symbol search, go to definition, a command palette (⇧⌘P), language
  servers.** Expected in an IDE, but each is its own feature.
- **Changing Source Control's diff view.** Its existing view (unified/split,
  stage and unstage per hunk) stays as it is; the side-by-side editor is for
  the task diff only.
- **Acting on a task from its diff** — editing in the diff, staging hunks,
  commenting on lines, approving, merging or rejecting the task. The task diff
  is read-only.
- **Opening arbitrary folders outside the added ones** (other repositories,
  worktrees of projects not added, the home folder).
- **A bundled search tool** such as ripgrep (see NFR-3).
- **Linux and Windows packaging.** The features must not be macOS-specific
  (NFR-13), but shipping other platforms is not part of this work.

## Functional requirements

### Task worktrees in the IDE

- **FR-1** — From a task that has a worktree, the person can open that
  worktree in the IDE: its files appear in the Files panel, labelled with the
  project and the task id. *Acceptance:* in an added project with
  `dispatch.worktree_mode: true` and a task `T1` whose worktree exists at
  `<project>.worktrees/T1`, choosing the task's open-worktree action shows the
  worktree's files in the Files panel under a label naming the project and
  `T1`; a task with no worktree does not offer the action.
- **FR-2** — For each added project, the person can see that project's
  existing task worktrees and open any of them as a folder, without going
  through a task and without adding it by hand. *Acceptance:* with three
  worktrees under `<project>.worktrees/`, the project's worktree list in the
  IDE shows all three by task id; choosing one opens it as in FR-1; the
  settings' list of added folders is unchanged afterwards.
- **FR-3** — Inside an opened task worktree, the person can do everything they
  can do in an added folder: browse, open and edit files, save, create,
  rename, duplicate and trash files, see Source Control, and use quick open
  (FR-7) and project search (FR-13). The existing ask-before-first-save in a
  task worktree still applies. *Acceptance:* in an opened worktree, a file
  edited and saved shows the new content when reopened; the first save asks
  for confirmation once, as it does today; ⌘P and ⇧⌘F search that worktree's
  files.
- **FR-4** — The IDE opens nothing else outside the added folders: only a
  folder that is a task worktree of an added project counts. *Acceptance:*
  each of these is refused with a message and nothing is read: a worktree of
  a project that is not added; a symlink under `<project>.worktrees/` that
  points elsewhere; the `<project>.worktrees/` folder itself; a path with
  `..` that leaves a worktree; a plain folder under `<project>.worktrees/`
  that is not a git worktree of that project.
- **FR-5** — Opening a task worktree does not add it to the person's folders
  or to the portfolio. *Acceptance:* after opening a worktree, the settings'
  folder list and the portfolio's project list are unchanged, and no new
  project appears in the sidebar; after quitting and relaunching, the
  worktree can be opened again from its task or the project's list.
- **FR-6** — When a task worktree that is open in the IDE is removed (the task
  finished, or it was cleaned up), the IDE says so instead of failing
  silently. *Acceptance:* removing an open worktree from a terminal, then
  acting on it (opening a file, saving, searching), shows a message that the
  worktree no longer exists; a tab with unsaved edits keeps its text and
  reports that it could not be saved; the worktree disappears from the
  project's list on the next refresh.

### Quick open (⌘P)

- **FR-7** — Pressing ⌘P anywhere in the window, including while the editor
  has focus, opens quick open over the folder or worktree being viewed, and
  shows which one that is. ⌘K keeps focusing the sidebar search.
  *Acceptance:* with a file tab of worktree `T1` active, ⌘P opens a list of
  `T1`'s files and names `T1` as the scope; with the cursor in the editor, ⌘P
  still opens it and no character is typed into the file; ⌘K still focuses the
  sidebar search; with no folder open, ⌘P says to open a folder first.
- **FR-8** — Quick open matches what the person types against each file's
  full path relative to the scope, not only its name, allowing characters in
  between. *Acceptance:* in the orch repository, typing `fe/edi` lists
  `desktop/frontend/src/shell/FileEditor.tsx`; typing `FileEditor` lists it
  too; typing a string that no path contains in order shows "no matching
  files".
- **FR-9** — Results are ranked so the file the person most likely means comes
  first: a match in the file name ranks above a match spread across folders,
  a contiguous match above a scattered one, and a shorter path above a longer
  one when otherwise equal. *Acceptance:* in the orch repository, typing
  `editor.ts` ranks `desktop/frontend/src/editor.ts` above
  `desktop/frontend/src/editor.test.ts`; typing `FileEditor` puts
  `desktop/frontend/src/shell/FileEditor.tsx` first.
- **FR-10** — Quick open is driven from the keyboard: ↑/↓ move the selection,
  Enter opens the selected file in a tab (focusing the existing tab if the
  file is already open), Esc closes quick open and returns focus to where it
  was. A click opens a result too. *Acceptance:* ⌘P, `editor.ts`, ↓, Enter
  opens the second result in a tab; doing it again for an open file focuses
  that tab and does not create a second one; ⌘P then Esc leaves the
  previously focused editor with its cursor where it was.
- **FR-11** — Quick open lists the files a developer works on and leaves out
  the noise: in a git repository, files ignored by the repository's ignore
  rules are not listed, untracked files that are not ignored are; everywhere,
  `.git` and `node_modules` are never listed. *Acceptance:* a file under
  `node_modules/` never appears; a file matched by `.gitignore` does not
  appear; a new file an agent created but did not commit or `git add` does
  appear.
- **FR-12** — When a scope has more files than quick open considers, it says
  so. *Acceptance:* in a folder with more files than the cap in *Assumptions*,
  quick open shows a notice that only part of the folder is listed.

### Project search (⇧⌘F)

- **FR-13** — Pressing ⇧⌘F anywhere in the window, including while the editor
  has focus, opens project search over the folder or worktree being viewed,
  shows which one that is, and puts the cursor in the query box.
  *Acceptance:* with a file tab of worktree `T1` active, ⇧⌘F opens search with
  `T1` named as the scope and the query box focused; with the cursor in the
  editor, ⇧⌘F still opens it and nothing is typed into the file.
- **FR-14** — Search finds a literal text, ignoring case by default, with a
  switch to match case. The search runs when the person stops typing or
  presses Enter; an empty query shows no results. *Acceptance:* searching
  `fuzzyscore` finds `fuzzyScore` with case ignored and not with match case
  on; searching `a.b` matches the text `a.b` and not `axb`.
- **FR-15** — Results are grouped by file, each file with its relative path
  and number of matches, each match with its line number and a one-line
  snippet in which the match is highlighted, plus a total ("N results in M
  files"). *Acceptance:* a query present on lines 3 and 40 of one file and on
  line 7 of another shows two groups, the first with lines 3 and 40, a total of
  "3 results in 2 files", and each snippet highlighting the matched text.
- **FR-16** — Opening a result (Enter on the selected result, or a click)
  opens the file in its tab — the existing tab if the file is already open —
  with the matched line in view and the cursor on it. *Acceptance:* opening a
  result on line 400 of a file shows line 400 in the editor with the cursor on
  it; opening a second result of the same file moves the same tab to that line
  and does not open a second tab; unsaved edits in that tab are kept.
- **FR-17** — Search covers the same files as quick open (FR-11) and skips
  files it cannot show as text: binary files and files over the size limit.
  *Acceptance:* a file with a NUL byte in its first 8 KiB that contains the
  query is not listed; a 2 MiB text file that contains the query is not
  listed; an untracked, not-ignored file that contains the query is listed; a
  file under `node_modules/` is not.
- **FR-18** — When a search stops at the result cap or the time limit, it says
  so and keeps what it found. *Acceptance:* a query matching more lines than
  the cap in *Assumptions* shows the capped results and a notice that results
  were truncated.
- **FR-19** — A running search can be cancelled, and a new query replaces the
  one that is running. *Acceptance:* typing a new query while a search runs
  shows only the new query's results, never a mix; pressing Esc or closing
  search while it runs stops it, the in-progress indicator goes away and no
  further results are added.
- **FR-20** — A search that cannot run, or finds nothing, says so.
  *Acceptance:* a query with no matches shows "no results"; a search in a git
  repository on a machine without `git` shows a message naming the problem,
  not an empty list.

### Task diff, side by side

- **FR-21** — From a task, the person can open the task's changes side by
  side when the task has a worktree or a branch; when it has neither, the
  action is not offered and the task says why. *Acceptance:* a task with a
  worktree offers the action; a task whose worktree was removed but whose
  branch remains offers it; a task with neither (not started, or a project
  with `dispatch.worktree_mode: false` and no branch) does not offer it and
  shows that there is nothing to compare yet.
- **FR-22** — The diff shows what the agent has **right now**: the worktree's
  current files, committed or not, including untracked files that are not
  ignored. When the worktree no longer exists, it shows the committed branch
  instead. The view always says which of the two it is showing.
  *Acceptance:* a file the agent edited but did not commit appears as
  modified, with the uncommitted text on the right; a file the agent created
  and did not `git add` appears as added; after the worktree is removed, the
  same task's diff shows the branch's last commit and a label saying it is
  the committed branch because the worktree is gone.
- **FR-23** — The diff compares against the point where the task's work began
  — the merge-base between the task and the project's base branch — and the
  view shows which base it used. When no base can be found, it says so.
  *Acceptance:* the header names the base reference (for example
  `origin/main`) and the merge-base commit; after new commits land on the base
  branch, files the task did not touch do not appear in its diff; a project
  whose base branch does not exist shows a message naming the missing branch.
- **FR-24** — The diff lists every changed file with its status — added,
  modified, deleted, renamed — and, for a rename, both paths. *Acceptance:* a
  task that adds `a.txt`, modifies `b.txt`, deletes `c.txt` and renames `d.txt`
  to `e.txt` lists four entries with statuses A, M, D, R, the last reading
  `d.txt → e.txt`.
- **FR-25** — Choosing a changed file shows the whole file before (at the
  merge-base) and after (in the worktree, or at the branch tip) side by side,
  read-only, with the changes marked. An added file has an empty left side, a
  deleted file an empty right side, a renamed file its old path on the left.
  *Acceptance:* opening the modified `b.txt` shows its base and current text
  side by side with changed lines marked; typing in either side changes
  nothing; `a.txt` shows only a right side, `c.txt` only a left side.
- **FR-26** — Files the diff cannot show as text — binary, or over the size
  limit on either side — are listed but not rendered, and say why.
  *Acceptance:* a changed PNG and a changed 2 MiB text file are listed with
  their status, and opening either shows a message instead of a diff.
- **FR-27** — The person can refresh the diff to pick up what the agent did
  since it was opened. *Acceptance:* with the diff open, the agent (or a
  terminal) modifies one more file; after refresh, that file is listed and its
  right side shows the new text.
- **FR-28** — From a changed file in a live-worktree diff, the person can open
  that file in an editor tab. *Acceptance:* the open-file action on `b.txt`
  opens the worktree's `b.txt` in a file tab; the action is not offered when
  the diff shows the committed branch.

### Added at the design gate (2026-12-05)

Appended by the user's decisions on `docs/arch/001-ide-navigation-and-task-review.md`
(D2, D3); part of milestone M1.

- **FR-29** — The person can open a terminal whose shell starts in a task
  worktree of an added project — from that worktree while it is open in the
  IDE, or from the worktree's entry in the project's list (FR-2) — through the
  same checks that decide what counts as a task worktree (FR-4). *Acceptance:*
  with worktree `T1` open, opening a new terminal shows a terminal tab
  labelled with the project and `T1`, and `pwd` in it prints
  `<project>.worktrees/T1`; asking for a terminal in each folder FR-4 refuses
  starts no shell and shows a message; afterwards the settings' folder list is
  unchanged.
- **FR-30** — Before the first Source Control write (stage, unstage, discard
  or commit — from the Source Control panel or the diff tab) in a task
  worktree, the IDE asks for confirmation, saying that orch may also commit
  and push that task's branch (`orch/<id>`). *Acceptance:* in an opened
  worktree `T1`, the first Stage shows the confirmation naming `orch/T1`;
  Cancel leaves `git status` unchanged; confirming stages the file; a second
  stage or a commit in `T1` in the same session does not ask again; Source
  Control in an added folder that is not a task worktree never asks.

## Non-functional requirements

- **NFR-1 — Confinement (security).** Every read, write, listing, search and
  diff, and every terminal's starting folder (FR-29), stays inside the folders
  the person added plus the task worktrees of those projects
  (`<project>.worktrees/<id>`). A path that resolves outside them — through
  `..`, an absolute path or a symlink — is refused.
  *Acceptance:* automated tests for each case in FR-4, and for a symlink inside
  an opened worktree pointing outside it, all refuse without reading or
  starting a shell.
- **NFR-2 — the new features' git stays read-only (user constraint).** The git subcommands the
  IDE may run grow only by the read-only `grep`, `ls-files`, `show` and
  `merge-base`, which serve quick open, search and the task diff. None of
  these features runs a git command that writes, and the flags denied today
  stay denied for the new subcommands. *Acceptance:* a test that asks the
  IDE's git runner for each write subcommand or denied flag through the new
  paths is refused; the allow-list differs from today's by exactly those four
  subcommands.
- **NFR-3 — Search engine (user constraint).** Content search uses `git grep`
  in git repositories and a walk confined to the folder in folders without
  git. No new runtime dependency: the features work on a machine that has only
  `git`, with no ripgrep or other tool installed. *Acceptance:* the features'
  tests pass on CI runners without ripgrep; the packaged app adds no
  executable or system requirement.
- **NFR-4 — Diff surfaces (user constraint).** Monaco's side-by-side diff
  editor is used for the task diff only. Source Control's diff view keeps its
  current behaviour (unified/split, stage/unstage per file and hunk).
  *Acceptance:* Source Control's diff tests pass unchanged, and staging a hunk
  from Source Control works as before.
- **NFR-5 — Monaco stays lazy.** Opening quick open or project search does
  not trigger loading Monaco; it is loaded for a file editor or the task diff
  (or by the instant-editor's idle prefetch), in a chunk separate from the
  main bundle.
  *Acceptance:* the main bundle contains no Monaco code; opening ⌘P/⇧⌘F does
  not trigger loading a Monaco chunk. *(Reworded at the design gate,
  2026-12-05: the instant-editor change prefetches the editor chunk once the
  window is idle, whatever the person opens.)*
- **NFR-6 — Quick open performance.** On the target repository (50,000
  tracked files; decided 2026-12-05, see *Assumptions*) on the reference machine, the first
  results appear within 500 ms of pressing ⌘P the first time in a scope and
  within 150 ms on later presses in the same scope, and each keystroke
  re-ranks the list within 100 ms.
- **NFR-7 — Search performance.** On the target repository, a literal search
  shows its first results within 1 s and completes within 5 s; in a folder
  without git of the same size, within 2 s and 15 s.
- **NFR-8 — Task diff performance.** For a task with up to 500 changed files
  in the target repository, the changed-file list appears within 2 s, and a
  file up to 1 MiB shows side by side within 1 s of being chosen.
- **NFR-9 — Responsiveness.** While a listing, search or diff is running, the
  window keeps responding: typing in an open editor shows each character
  within 100 ms, and tabs can be switched.
- **NFR-10 — Languages.** Every message, label and notice these features show
  a person exists in English, Spanish and Portuguese. *Acceptance:* the
  frontend's typecheck fails if any of them lacks one of the three.
- **NFR-11 — Bounded work.** Every listing, search and diff has a named cap
  and a time limit (values in *Assumptions*); reaching either produces a
  notice, never a hang or an unbounded result. A cancelled or superseded
  search stops its work within 1 s — no search process keeps running behind
  it.
- **NFR-12 — Keyboard operability.** Quick open, project search and the task
  diff's file list can be used start to finish without a mouse, with the
  selected item visibly marked.
- **NFR-13 — Not macOS-specific.** macOS is the target, but nothing in these
  features depends on macOS. *Acceptance:* their tests run and pass in the
  existing Linux CI job.

## Assumptions

Decisions taken without the user, each open to challenge.

- **Scope.** "The folder or worktree being viewed" is the folder of the active
  file tab; with no file tab active, the folder shown in the Files panel; with
  neither, there is no scope and ⌘P / ⇧⌘F say so.
- **What counts as a task worktree.** A folder directly under
  `<project-root>.worktrees/`, not a symlink, that is a git worktree of that
  project's repository. The pre-#249 layout (`<project>/.worktrees/<id>`) is
  already inside the added folder, so it is reachable today; it counts as the
  task's worktree for FR-1 and FR-21 too.
- **Widened confinement covers Source Control and terminals (decided by the
  user, 2026-12-05).** An opened worktree supports the same operations as an
  added folder, Source Control included (FR-3) — its writes behind the
  confirmation of FR-30 — since the operator steering an agent may need to see
  or stage its changes; and a terminal can start in it (FR-29). The browser's
  local-file route stays limited to added folders.
- **Opened worktrees are not remembered.** They are not saved to the folder
  list (FR-5); whether open tabs from a worktree are restored after a relaunch
  follows whatever file tabs do today.
- **`dispatch.worktree_mode` defaults to `false`** (`internal/config/load.go:70`),
  so in many projects there are no worktrees: FR-1/FR-2 have nothing to show,
  and the task diff falls back to the branch `orch/<id>` when it exists, else
  is not offered (FR-21).
- **Base reference.** The base branch is the project's `dispatch.base_branch`
  (default `main`); `origin/<base>` is preferred over the local `<base>`, the
  same rule as the dashboard's task diff (`internal/dashboard/reviewroutes.go:90`).
- **Branch fallback.** When the worktree is gone, the branch is `orch/<id>`,
  then `origin/orch/<id>`, the same order as the dashboard
  (`reviewroutes.go:85`).
- **Ignore rules.** In git repositories, the repository's own ignore rules
  apply and untracked, not-ignored files are included. In folders without git,
  only `.git` and `node_modules` are skipped; `.gitignore` files there are not
  interpreted. `.git` and `node_modules` are skipped everywhere.
- **Size and binary rule.** Search and the task diff skip, or do not render,
  files over 1 MiB and files with a NUL byte in their first 8 KiB — the same
  rule the editor uses to read a file today (`desktop/files.go:47,284`).
- **Caps and time limits.**
  - Quick open considers up to 100,000 paths per scope and shows the best 50
    matches.
  - Search stops at 2,000 matching lines or after 20 s, whichever comes
    first; a snippet shows at most 200 characters around the match.
  - The task diff lists up to 1,000 changed files.
- **Search options.** Literal text, case-insensitive by default, with a
  match-case switch. No regular expressions, whole-word or replace in this
  version. Results are ordered by file path, then line.
- **Jump to line is a one-shot reveal.** A file tab's identity stays one tab
  per file; the line is not part of it. If the file changed and the line no
  longer exists, the file opens at its end without an error.
- **The task diff refreshes on demand** (FR-27) and when it is opened; it does
  not follow the agent's writes live.
- **The task's existing Changes panel** (the dashboard's hunks of the
  committed branch) stays; the side-by-side diff is added beside it. Whether
  to retire it is a later decision.
- **Keyboard.** ⌘P and ⇧⌘F are unbound today (`desktop/frontend/src/App.tsx:262-289`);
  ⌘K keeps focusing the sidebar search.
- **Monaco and ⌘P / ⇧⌘F (resolved by the architecture, 2026-12-05).** Monaco
  0.58 binds neither key, so it does not consume them while the editor has
  focus; FR-7 and FR-13 are still met with a capture-phase window listener for
  these two keys, so a Monaco chord (⌘K …) or a later binding cannot swallow
  them. Evidence and the rejected alternatives: D4 in
  `docs/arch/001-ide-navigation-and-task-review.md`.
- **Target repository size (decided by the user, 2026-12-05).** NFR-6 to
  NFR-8 must hold for a repository of **50,000 tracked files**. Larger
  monorepos (several hundred thousand files) are not a target; the caps above
  are sized for this one.
- **Reference machine for the performance NFRs**: an Apple Silicon Mac, with
  the repository already in the file cache.
- **Platform.** macOS first: signing and the Trash/Reveal/Open With actions are
  macOS-only today (`desktop/files_ops.go:54-57`), but these features add
  nothing macOS-specific (NFR-13).

## Open questions

None. Question 1 (does Monaco 0.58 consume ⌘P / ⇧⌘F while the editor has
focus) was resolved by the architecture's D4 on 2026-12-05 and is recorded
under *Assumptions*.

## Milestones

- **M1 — Task worktrees open in the IDE**: FR-1, FR-2, FR-3, FR-4, FR-5,
  FR-6, FR-29, FR-30. First because M2–M4 are only useful to the operator inside a task's
  worktree, and their acceptance checks run there.
- **M2 — Quick open ⌘P**: FR-7, FR-8, FR-9, FR-10, FR-11, FR-12.
- **M3 — Project search ⇧⌘F with jump to line**: FR-13, FR-14, FR-15, FR-16,
  FR-17, FR-18, FR-19, FR-20.
- **M4 — Task diff, side by side**: FR-21, FR-22, FR-23, FR-24, FR-25, FR-26,
  FR-27, FR-28.

The non-functional requirements apply to every milestone that touches them:
NFR-1 from M1; NFR-2, NFR-3, NFR-6, NFR-11 and NFR-12 from M2; NFR-7 and
NFR-9 from M3; NFR-4 and NFR-8 in M4; NFR-5, NFR-10 and NFR-13 throughout.
