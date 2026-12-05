---
type: spec
project_id: orch
phase: 3
version: 0.1
depends_on:
  - docs/prd/001-ide-navigation-and-task-review.md
  - docs/arch/001-ide-navigation-and-task-review.md
  - specs/f2-quick-open.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-05
title: Project search with jump to line
---

# F3 — Project search ⇧⌘F with jump to line

Milestone M3 of `docs/prd/001-ide-navigation-and-task-review.md` (FR-13..FR-20;
NFR-7, NFR-9, NFR-11, NFR-12), built as the architecture
`docs/arch/001-ide-navigation-and-task-review.md` lays it out (components C4
*Content search*, C8, C10; decisions D7, D8, D9, D10, D11; *Work breakdown*
F3). ⇧⌘F opens a Search tab in the right panel over the folder or task
worktree being viewed; a literal query runs `git grep` (or a confined walk
without git), results stream in grouped by file, and opening one lands the
editor on the line.

Rules every task here follows (`.orch/knowledge/`): a bound method reaches a
folder only through `Files.open`; git runs only through `Git.gitCtx` /
`runGit` with the allow-list F2.1.T1 set (the query is data on stdin, never
an argument); every walk, read or git call has a named cap and a timeout,
skips `.git` and `node_modules`, and reports truncation; messages a person
sees are coded, in en, es and pt; frontend logic in a pure `src/*.ts` with a
sibling test, Monaco only in its lazy chunk. The `Search` bound signatures and
the `SearchEvent` type were fixed in F2.1.T2: no task here changes them, so
the bindings do not change. Go checks: `cd desktop && CGO_ENABLED=0 go test
-tags purego ./...` and `cd desktop && CGO_ENABLED=0 GOOS=darwin go vet -tags
purego ./...`; frontend checks: `cd desktop/frontend && pnpm typecheck && pnpm
test`. No bundled search tool (NFR-3); nothing macOS-only (NFR-13).

## F3.1 — Package: skeleton

### F3.1.T1 — Search.Start and Cancel: single-flight, batching, engine choice

Implements *Content search* of C4 (the service half) and decisions D7 and D10
of docs/arch/001-ide-navigation-and-task-review.md, with the caps of
*Interfaces / Named caps*. Delivers FR-19 (Go side), FR-20 (errors),
NFR-11.

Fill `Search.Start` and `Search.Cancel` in `desktop/search.go` (signatures
fixed in F2.1.T2). `Start(id, root, query, matchCase)` validates the id (1
to 64 characters of `[A-Za-z0-9-]`) and the query (non-empty, at most
`maxQuery = 1000` bytes, no newline, no NUL; else the coded
`search.bad_query`), opens the root through `Files.open`, cancels whatever
search is running, and returns at once; the search runs in a goroutine under
`context.WithTimeout(searchTimeout = 20 s)`. Fix the engine contract in
`search.go` and document it there for F3.2 and F3.3: `type searchJob struct`
with the root path, its `*os.Root`, the query, `matchCase` and the `*Git`;
`type engine func(ctx context.Context, job searchJob, emit func(SearchFile)
bool) (truncated string, err error)`, where `emit` returns false once the
search must stop and the engine then stops at once; and the snippet helper
F3.2 will write, `snippet(line, q string, matchCase bool) (text string, col
int, ranges [][2]int)`. Choose the engine as D10 says: `grepEngine` when the
root has a `.git` entry (the rule `Git.Status` uses, `git.go:516-531`), else
`walkEngine`, through a field tests can replace. Declare `grepEngine` in
`desktop/grep.go` and `walkEngine` in `desktop/grepwalk.go` as stubs that
return `"", nil` (F3.2 and F3.3 fill them; keep the signatures). `Start`
counts matching lines across files and stops the engine at
`maxSearchLines = 2000` (`Truncated: "results"`), reports the deadline as
`"time"` and an engine's `"output"` as is, and emits `search` events in
batches every 100 ms or 200 matches, then one `Done` event. An engine error
becomes `Error` + `ErrorCode` + `Params` on the final event (e.g. the
reused `git.missing`). `Cancel(id)` cancels the running search when the id
matches. A cancelled or superseded search emits nothing more.

Write the tests below first and see each fail against the F2.1.T2 stubs.

Done when: these tests pass in `desktop/search_test.go`, with a fake engine
— `Start` returns before the engine finishes; events carry the id, arrive in
batches and end with exactly one `Done`; a second `Start` cancels the first
(its engine sees `ctx.Done()` within 1 s) and no event of the first id is
emitted after the second `Start` returns; `Cancel` of the running id stops
it and `Cancel` of another id does nothing; an empty query, a query with a
newline or NUL, and a 1001-byte query are refused with `search.bad_query`;
a root that is not added is refused with `files.not_added`; an engine that
keeps emitting is stopped at the line cap with `Truncated: "results"`; a
lowered timeout gives `"time"`; a root with `.git` picks `grepEngine` and one
without picks `walkEngine`.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Concurrency with clear rules and a fake engine to test against; standard tier.
- **Dependencies**: F2.4.T1
- **Files**:
  - `desktop/search.go`
  - `desktop/search_test.go`
  - `desktop/grep.go`
  - `desktop/grepwalk.go`

### F3.1.T2 — Search tab, ⇧⌘F, reducer skeleton and reveal contract

Implements the skeletons of C8 and C10 of
docs/arch/001-ide-navigation-and-task-review.md and their frontend
contracts (`src/search.ts`'s `searchReducer`, `src/reveal.ts`); decision D9
(a Search tab in the right panel). Delivers FR-13 and FR-16 (wiring),
NFR-5, NFR-10.

Create `desktop/frontend/src/search.ts` with the state of C8 (`id, query,
matchCase, groups sorted by path, total, fileCount, running, truncated,
error`) and `searchReducer(state, action)`: a `start` action sets the
current id (the page makes it with `crypto.randomUUID()` and sets it before
calling `Search.Start`, so the first batch always has a known id); an
`event` action whose id is not the current one is dropped (results never
mix, FR-19); `Done` clears `running`; an error is kept. Create
`desktop/frontend/src/reveal.ts` with the contract of *Interfaces*:
`Reveal`, `requestReveal`, `peekReveal`, `takeReveal`, `onReveal`, as a
simple module map (F3.5 completes and tests it). Create a bare
`src/shell/SearchPanel.tsx` (query box, Enter runs the search, a flat list
of results from the `search` events via `Events.On("search", …)`, a click
opens `{kind: "file", root, path}` and then calls `requestReveal(tabKey,
{line, column, length})`), and add a Search tab to
`src/shell/RightSidebar.tsx` (`:16-25`) whose scope is the panel's `root`
(`activeRoot`). In `src/App.tsx`, the capture listener's `"search"` result
bumps a `focusSearch` counter passed to `RightSidebar`, which switches to
the Search tab and focuses the query box. Copy, and the coded text
`code.search.bad_query`, in en, es and pt in `src/i18n/parts/navigation.ts`.
SearchPanel imports nothing from Monaco (`src/bundle.test.ts` must still
pass).

Write the tests below first and see each fail before implementing.

Done when: these tests pass in `desktop/frontend/src/search.test.ts`, fed
with `SearchEvent` fixtures shaped like the Go JSON — after `start`, an
event of the current id adds its files and the totals; an event of an older
id is dropped; two batches of the same file merge into one group; groups
stay sorted by path; `Done` clears `running`; an event with `errorCode`
keeps the error. `pnpm typecheck` passes with the new keys in en, es and pt,
and `src/bundle.test.ts` passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: React wiring plus a small reducer; standard tier.
- **Dependencies**: F2.4.T1
- **Files**:
  - `desktop/frontend/src/search.ts`
  - `desktop/frontend/src/search.test.ts`
  - `desktop/frontend/src/reveal.ts`
  - `desktop/frontend/src/shell/SearchPanel.tsx`
  - `desktop/frontend/src/shell/RightSidebar.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/i18n/parts/navigation.ts`

## F3.2 — Package: git grep engine

### F3.2.T1 — git grep engine and the shared snippet

Implements the `grep.go` engine and `snippet.go` of C4 and decision D8 of
docs/arch/001-ide-navigation-and-task-review.md. Delivers FR-14, FR-17,
FR-18, FR-19, FR-20 and NFR-7, NFR-11 in git repositories.

Fill `grepEngine` in `desktop/grep.go` (signature from F3.1.T1). Run, through
`Git.gitCtx` with `searchMaxOut = 32 MiB` and the job's context, `git grep
--null --line-number --full-name --no-column --no-color -I --untracked
--fixed-strings [--ignore-case] -f- --` with the query plus `\n` on stdin
(never as an argument: a query `-p` or `--force` is data). Parse the
streamed stdout (`OnOut`) line by line (`path NUL line NUL text`), group
consecutive lines of one file into a `SearchFile`, and `emit` each; stop and
cancel the process when `emit` returns false. Drop paths with a `.git` or
`node_modules` segment, and files over `maxRead` (1 MiB, `files.go:47`)
after an `Lstat` through the job's `*os.Root` (git has no size filter);
binary files are skipped by `-I`. Exit status 1 (no match) is not an error;
git missing is the coded `git.missing`; reaching `searchMaxOut` returns
`"output"`. Create `desktop/snippet.go` with `snippet(line, q, matchCase)`:
at most `maxSnippet = 200` characters around the first match, every match
range inside the text, the 1-based column of the first match, and all
offsets in UTF-16 code units (what Monaco and JS strings index by).

Write the tests below first and see each fail against the stub. Use real git
(`newRepo`, `isolateGit`).

Done when: these tests pass — in `desktop/grep_test.go`: `fuzzyscore` finds
`fuzzyScore` with case ignored and not with match case; `a.b` matches `a.b`
and not `axb`; the query `-p` finds the literal `-p`; a file with a NUL byte
in its first 8 KiB that contains the query is not listed; a 2 MiB text file
that contains it is not listed; an untracked, not-ignored file is listed; an
ignored file is not; a tracked file under `node_modules/` is not; an `emit`
that returns false stops the process; cancelling the context returns within
1 s and leaves no git process; with `PATH` emptied the error code is
`git.missing`. In `desktop/snippet_test.go`: a long line is cut to 200
characters with the match inside; ranges and column are counted in UTF-16
units when an emoji precedes the match; every occurrence inside the snippet
has a range; case-insensitive matching marks the original text's casing.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Streaming parse and process control with real-git tests; standard tier with a precise brief.
- **Dependencies**: F3.1.T1, F2.1.T1
- **Files**:
  - `desktop/grep.go`
  - `desktop/grep_test.go`
  - `desktop/snippet.go`
  - `desktop/snippet_test.go`

## F3.3 — Package: walk engine

### F3.3.T1 — Confined walk engine for folders without git

Implements the `grepwalk.go` engine of C4 of
docs/arch/001-ide-navigation-and-task-review.md. Delivers FR-14, FR-17,
FR-18, FR-19 and NFR-7, NFR-11 in folders without git.

Fill `walkEngine` in `desktop/grepwalk.go` (signature from F3.1.T1). Walk the
job's `*os.Root` FS (`fs.WalkDir`), skipping `.git` and `node_modules` and
never following a symlink out of the root, and feed files to a pool of
`min(8, GOMAXPROCS)` readers. Each reader reads its file through the root,
skips it when it is over `maxRead` (1 MiB) or has a NUL byte in its first
8 KiB (the editor's rule, `files.go:284`), and matches lines literally,
case-folded with `unicode.SimpleFold` when `matchCase` is off. Build each
match with `snippet` from `desktop/snippet.go` (F3.2). The walk and the
readers check `ctx` per file and stop when `emit` returns false. Results may
arrive out of path order; the page sorts groups (C8).

Write the tests below first and see each fail against the stub.

Done when: these tests pass in `desktop/grepwalk_test.go`, in a temp folder
without git — case ignored and match case behave as in F3.2's tests; `a.b`
is literal; a NUL file and a 2 MiB file are not listed; files under
`node_modules/` and `.git/` are not listed; a symlink pointing outside the
folder is not followed; an `emit` that returns false stops the walk;
cancelling the context returns within 1 s; a 10,000-file fixture completes
in under 5 s (generous bound for CI; log the time).

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A bounded worker pool with clear rules; standard tier.
- **Dependencies**: F3.2.T1
- **Files**:
  - `desktop/grepwalk.go`
  - `desktop/grepwalk_test.go`

## F3.4 — Package: search panel

### F3.4.T1 — Search panel: grouping, highlights, notices, keyboard, cancel

Implements C8 of docs/arch/001-ide-navigation-and-task-review.md. Delivers
FR-13, FR-14 (page side), FR-15, FR-18, FR-19, FR-20, NFR-9, NFR-10,
NFR-12.

Complete `desktop/frontend/src/search.ts` (pure): totals and the "N results
in M files" inputs; `highlightSegments(text, ranges)` splitting a snippet
into plain and marked parts; a flat selection over all matches with
`moveSelection(state, ±1)`; `shouldRun(query)` (an empty or blank query
shows no results and runs nothing); which notice to show (truncated by
results, time or output; no results; an error). Finish
`src/shell/SearchPanel.tsx` over it: the scope label (`worktreeLabel` or the
folder name), the query box with a 250 ms debounce and Enter to run at once,
a match-case toggle that re-runs the query, results grouped by file with the
relative path and match count, each match with its line number and the
highlighted snippet, the total, the notices, ↑/↓/Enter with a visibly marked
selection; Esc, a new query or closing the panel calls `Search.Cancel(id)`
and hides the in-progress indicator. Coded errors go through `src/coded.ts`.
Copy in en, es and pt in `src/i18n/parts/navigation.ts`.

Write the tests below first and see each fail before implementing.

Done when: these tests pass in `desktop/frontend/src/search.test.ts` — a
query on lines 3 and 40 of one file and line 7 of another gives two groups,
the first with lines 3 and 40, and the text "3 results in 2 files";
`highlightSegments` marks exactly the ranges and keeps the rest; selection
moves across groups and stops at the ends; a blank query does not run;
truncation by `results`, `time` and `output` each picks its notice; zero
matches with `Done` picks "no results"; a `git.missing` error picks the
error notice, not "no results"; after `cancel` no later event changes the
state. The F3.1.T2 tests still pass; `pnpm typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: UI plus pure helpers with many small cases; standard tier.
- **Dependencies**: F3.1.T2
- **Files**:
  - `desktop/frontend/src/search.ts`
  - `desktop/frontend/src/search.test.ts`
  - `desktop/frontend/src/shell/SearchPanel.tsx`
  - `desktop/frontend/src/i18n/parts/navigation.ts`

## F3.5 — Package: jump to line

### F3.5.T1 — One-shot reveal: the editor and the preview land on the line

Implements C10 and decision D11 of
docs/arch/001-ide-navigation-and-task-review.md. Delivers FR-16.

Complete `desktop/frontend/src/reveal.ts` (contract from F3.1.T2): a one-shot
store keyed by `tabKey` (`src/tabs.ts:20-42`); `peekReveal` does not consume,
`takeReveal` consumes; `onReveal(key, fn)` delivers a reveal requested while
subscribed (and consumes it) and returns an unsubscribe; `clampReveal(pos,
lineCount, lineLength)` sends a line past the end to the last line and a
column past the line's end to its end (the PRD's rule: no error); and
`previewScrollTop(line, lineHeight = 20, viewport)`. In
`src/shell/FileEditor.tsx` (`:93-127`), after `ed.focus()`, `takeReveal(key)`
then `setSelection` on the match and `revealLineInCenter`; while mounted,
`onReveal(key, …)` moves the same tab to a second result, leaving the draft
untouched (FR-16: one tab per file, unsaved edits kept). In the instant-open
preview (`EditorPreview`, `src/shell/Files.tsx:610-641`), `peekReveal`
scrolls its numbered text to the line with the same 12px/20px metrics as
Monaco (`FileEditor.tsx:106-107`), leaving the reveal for Monaco to take when
its chunk arrives; `TextView` (`Files.tsx:646-704`) starts markdown in source
mode when a reveal is pending.

Write the tests below first and see each fail before implementing.

Done when: these tests pass in `desktop/frontend/src/reveal.test.ts` — a
requested reveal is seen by `peekReveal` any number of times and by
`takeReveal` once; a subscriber gets a reveal requested after it subscribed,
and nothing after unsubscribing; reveals of two keys do not mix;
`clampReveal` sends line 500 of a 100-line file to line 100 and a column past
the end to the line's end; `previewScrollTop` centres line 400 for a given
viewport. `pnpm typecheck` passes and `src/bundle.test.ts` still passes.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A small pure store plus two careful component edits; standard tier.
- **Dependencies**: F3.1.T2
- **Files**:
  - `desktop/frontend/src/reveal.ts`
  - `desktop/frontend/src/reveal.test.ts`
  - `desktop/frontend/src/shell/FileEditor.tsx`
  - `desktop/frontend/src/shell/Files.tsx`
