---
type: spec
project_id: orch
phase: 2
version: 0.1
depends_on:
  - docs/prd/001-ide-navigation-and-task-review.md
  - docs/arch/001-ide-navigation-and-task-review.md
  - specs/f1-task-worktrees.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-05
title: Quick open
---

# F2 — Quick open ⌘P

Milestone M2 of `docs/prd/001-ide-navigation-and-task-review.md` (FR-7..FR-12;
NFR-2, NFR-3, NFR-5, NFR-6, NFR-11, NFR-12), built as the architecture
`docs/arch/001-ide-navigation-and-task-review.md` lays it out (components C3,
C4 *Paths*, C6, C7; decisions D4, D5, D6, D10; *Work breakdown* F2). ⌘P,
pressed anywhere in the window, lists the files of the folder or task
worktree being viewed, ranked by a path-aware scorer, and opens the chosen
one. The new git subcommands are read-only and allow-listed flag by flag.

Rules every task here follows (`.orch/knowledge/`): a bound method reaches a
folder only through `Files.open`; git runs only through `Git.git` /
`runGit`, and a new subcommand is added to `gitSubcommands` explicitly, as a
read, never with a denied flag; every walk, read or git call has a named cap
and a timeout, skips `.git` and `node_modules`, and reports truncation;
messages a person sees are coded, in en, es and pt; frontend logic in a pure
`src/*.ts` with a sibling test, Monaco only in its lazy chunk; a changed
bound method means regenerating and committing
`desktop/frontend/bindings/`. Go checks: `cd desktop && CGO_ENABLED=0 go test
-tags purego ./...` and `cd desktop && CGO_ENABLED=0 GOOS=darwin go vet -tags
purego ./...`; frontend checks: `cd desktop/frontend && pnpm typecheck && pnpm
test`. No new dependency, no bundled search tool (NFR-3); nothing
macOS-only (NFR-13).

## F2.1 — Package: skeleton

### F2.1.T1 — Hardened git reads: four read subcommands, flag allow-lists, gitCtx

Implements C3 of docs/arch/001-ide-navigation-and-task-review.md completely
(decisions D8 and the C3 table), and the internal seams `gitCall.OnOut` and
`Git.gitCtx` of its *Interfaces / Internal seams*. Delivers NFR-2 and the
runner half of NFR-11.

In `desktop/git.go`: add exactly `grep`, `ls-files`, `show` and
`merge-base` to `gitSubcommands` (`git.go:299-302`). Give each a flag
allow-list in `checkGitArgs`, checked on the arguments before a lone `--`,
on top of the existing deny-list (`git.go:306-312`), which stays in force
for them: `ls-files` allows only `--cached --others --exclude-standard -z`;
`grep` allows only `--fixed-strings --ignore-case --untracked -I --null
--line-number --full-name --no-column --no-color --threads=<n>` and the
single token `-f-` (patterns from stdin; the separate `-f` stays denied, so
no deny-list exception is needed); `show` allows only `--no-textconv
--no-ext-diff --no-color`; `merge-base` allows no flag. Refuse explicitly for
them `--output` and `--output=*`, `-O*` and `--open-files-in-pager`,
`--no-index`, `--no-exclude-standard`, `--textconv`, `--ext-diff`, and any
`-f<x>` other than `-f-`. Non-flag arguments (a `<sha>:<path>`, two shas)
are not flags. Add `OnOut func([]byte)` to `gitCall` so `runGit` streams
stdout chunks while still enforcing `MaxOut` and the deadline
(`git.go:242-297`), and `func (g *Git) gitCtx(ctx, root, read, timeout,
maxOut, stdin, onOut, args...)`; `git()` calls it with
`context.Background()` (`git.go:382`). Cancelling `ctx` kills the process
through `exec.CommandContext`; `WaitDelay` stays 2 s. The runner seam
`Git.run` (`git.go:36`) keeps its signature. Do not change any existing
command's behaviour.

Write the tests below first and see each fail before implementing.

Done when: these tests pass in `desktop/git_test.go` — the allow-list equals
today's plus exactly `grep`, `ls-files`, `show`, `merge-base` (NFR-2); each
new subcommand accepts its listed flags; for each new subcommand, every
write subcommand name and every flag of today's deny-list (`--force`, `-f`,
`-p`, `-e`, `-i`, `-a`, …) is refused through `gitCtx`; `--output=x`,
`-Oless`, `--open-files-in-pager`, `--no-index`, `--no-exclude-standard`,
`--textconv`, `--ext-diff`, `-f /etc/passwd` and `-f./q` are refused; `git
grep … -f-` with the query `-p` on stdin finds the literal text `-p` in a
real repo (the `newRepo` helper); `OnOut` receives the whole stdout of a real
`ls-files` and `MaxOut` still stops it; cancelling the context of a long
`gitCtx` call returns within 1 s and leaves no child process; the existing
git tests pass unchanged.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: The git runner is a security boundary (NFR-2); premium tier for the allow-list and streaming cancel.
- **Dependencies**: F1.3.T1, F1.4.T1, F1.5.T1
- **Files**:
  - `desktop/git.go`
  - `desktop/git_test.go`

### F2.1.T2 — Search service, ⌘P shortcut and a bare quick open

Implements the skeleton of C4 (the `Search` service and `Paths`), C6 and C7
of docs/arch/001-ide-navigation-and-task-review.md, and fixes their Go and
frontend contracts (*Interfaces*: `PathList`, `Search.Paths`, `Search.Start`,
`Search.Cancel`, `SearchMatch`, `SearchFile`, `SearchEvent`;
`src/shortcuts.ts`, `src/quickOpen.ts`). Delivers FR-7 (wiring), NFR-5,
NFR-10; decision D4.

Go: create `desktop/search.go` with a bound service `Search` holding `*Files`,
`*Git`, its `emit` and the running search; the types of *Interfaces*
exactly; `Paths(root)` opens the root through `Files.open` (so it works in
task worktrees and refuses anything else with the coded error) and delegates
to `listPaths(ctx, files, git, root)` declared in `desktop/paths.go` as a
stub that walks at most the first level of the root (F2.2 replaces its
body; keep the signature); `Start(id, root, query, matchCase)` and
`Cancel(id)` are declared with bodies that return `nil` / do nothing (F3
fills them); register `SearchEvent` with
`application.RegisterEvent[SearchEvent]("search")` in an `init()` like
`chat.go:67`. In `desktop/main.go`, register the service next to the others
(`main.go:51-62`) and wire its `emit` like `terminals.emit` (`main.go:69-72`).
Regenerate the bindings from `desktop/` (`wails3 generate bindings
-clean=true -ts -i`, or `go run github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
generate bindings -clean=true -ts -i`) and commit
`desktop/frontend/bindings/`.

Frontend: create `src/shortcuts.ts` with `globalShortcut(e)` returning
`"quickOpen"` for ⌘P without ⇧/⌥, `"search"` for ⇧⌘F without ⌥, else null,
matched on `e.key.toLowerCase()` like `App.tsx:268-276`. In `App.tsx`
register a capture-phase `window` `keydown` listener that calls
`preventDefault()` and `stopPropagation()` on a match (D4: Monaco binds
neither key, capture keeps a Monaco chord or a later binding from eating
them); leave the existing bubble listener and ⌘K alone; ⇧⌘F is recognised
but does nothing yet (F3.1.T2 wires it). Create `src/quickOpen.ts` with the
contract `PathIndex`, `buildIndex(root, list)`, `rankPaths(ix, query, limit
= 50, prev?)` returning `{hits, state}` with a substring stub ranker (F2.3
replaces the body), and a per-root cache: `cachedIndex(root)`,
`storeIndex(ix)`, `markAllStale()`, `isStale(ix)`. Create a bare
`src/shell/QuickOpen.tsx` overlay that loads `Search.Paths(activeRoot)`,
lists `rankPaths` hits and opens a click or Enter with the existing `open`
of a `{kind: "file", root, path}` tab. Create the i18n part
`src/i18n/parts/navigation.ts` (en, es, pt) and register it in
`src/i18n/en.ts`, `es.ts`, `pt.ts`. Add `src/bundle.test.ts`: it follows the
static imports from `src/main.tsx` (relative imports only, skipping
`import()` calls) and fails if any module reached imports `monaco-editor`
or `shell/monacoSetup` (NFR-5); see it fail once by adding a static import
temporarily.

Write the tests below first and see each fail before implementing.

Done when: these tests pass — `desktop/search_test.go`: `Search.Paths` on an
added folder returns the stub's paths with `Source` set, on a task worktree
root it works too, and on a folder not added it returns the coded
`files.not_added`; `desktop/frontend/src/shortcuts.test.ts`: ⌘P →
`quickOpen`, ⇧⌘F → `search`, ⌥⌘P, ⌘F, ⌘K, ⇧⌘P and plain `p` → null;
`desktop/frontend/src/quickOpen.test.ts`: `buildIndex` keeps the paths,
`rankPaths` returns at most `limit` hits that contain the query, the cache
returns a stored index and `markAllStale` marks it stale;
`desktop/frontend/src/bundle.test.ts` passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Contract wiring across Go, bindings and React; no hard algorithm yet.
- **Dependencies**: F1.3.T1, F1.4.T1, F1.5.T1
- **Files**:
  - `desktop/search.go`
  - `desktop/search_test.go`
  - `desktop/paths.go`
  - `desktop/main.go`
  - `desktop/frontend/bindings/`
  - `desktop/frontend/src/shortcuts.ts`
  - `desktop/frontend/src/shortcuts.test.ts`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/shell/QuickOpen.tsx`
  - `desktop/frontend/src/quickOpen.ts`
  - `desktop/frontend/src/quickOpen.test.ts`
  - `desktop/frontend/src/bundle.test.ts`
  - `desktop/frontend/src/i18n/parts/navigation.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`

## F2.2 — Package: path listing

### F2.2.T1 — listPaths with git ls-files or a confined walk

Implements *Paths (quick open)* of C4 and decision D10 of
docs/arch/001-ide-navigation-and-task-review.md, with the caps of
*Interfaces / Named caps*. Delivers FR-11, FR-12, NFR-3, NFR-6 (listing),
NFR-11.

Replace the stub body of `listPaths` in `desktop/paths.go` (keep its
signature). If the root has a `.git` entry (the rule `Git.Status` uses,
`git.go:516-531`; a linked worktree's `.git` file counts), run `git ls-files
--cached --others --exclude-standard -z` through `Git.gitCtx` with
`pathsTimeout = 10 s` and `pathsMaxOut = 16 MiB`; otherwise `fs.WalkDir`
over the `os.Root`'s FS (as `Find` does, `files.go:238-252`). Both drop any
path with a `.git` or `node_modules` segment (a tracked `node_modules/` is
dropped too), dedupe (unmerged entries repeat in `ls-files`), return slash
paths relative to the root, files only, stop at `maxPaths = 100_000` or the
timeout and set `Truncated`, and set `Source` to `git` or `walk`. Without
`git` on PATH in a git repository, return the coded `git.missing`. If the
50k-file timing below shows the bridge dominates, the arch's *Risks* allows
switching `Paths` to one newline-joined string; that is a contract change to
raise, not to make silently.

Write the tests below first and see each fail against the stub.

Done when: these tests pass in `desktop/paths_test.go` (real git via the
`newRepo` / `isolateGit` helpers) — a file matched by `.gitignore` is not
listed; an untracked, not-ignored file is listed; a tracked file under
`node_modules/` is not listed; nothing under `.git` is listed; an unmerged
path appears once; a folder without git is walked and its `node_modules`
skipped; a task worktree root is listed through `git`; a listing over a
lowered cap (make the cap a package variable) reports `Truncated`; a
50,000-file git fixture lists in under 2 s (generous bound for CI; log the
time).

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Bounded listing with clear rules; standard tier.
- **Dependencies**: F2.1.T1, F2.1.T2
- **Files**:
  - `desktop/paths.go`
  - `desktop/paths_test.go`

## F2.3 — Package: ranking

### F2.3.T1 — Path-aware scorer, top-K and incremental narrowing

Implements the scorer and ranker of C7 and decision D6 of
docs/arch/001-ide-navigation-and-task-review.md (a new scorer; composer's
`fuzzyScore` in `src/composer.ts` stays unchanged). Delivers FR-8, FR-9 and
NFR-6 (ranking).

Replace the stub ranker in `desktop/frontend/src/quickOpen.ts` without
changing its exported contract. `buildIndex` keeps each path, its lower-case
form and its basename offset. A candidate must contain the query as a
case-insensitive subsequence; find the matched window with a forward scan to
the earliest end and a backward scan to the tightest start (O(path length));
score contiguous runs, matches at segment starts (after `/`, `.`, `_`, `-`,
or a lower-to-upper camelCase step), a match lying inside the basename, and
prefer the shorter path on ties. Keep the best `limit` (default 50) with a
top-K selection, not a full sort; when the query extends the previous one,
re-rank only the previous matches (`prev` / `state`). Hits carry the matched
character positions so the UI can highlight them.

Write the tests below first and see each fail against the stub.

Done when: these tests pass in `desktop/frontend/src/quickOpen.test.ts`, on
a fixture of real paths from this repository — `fe/edi` lists
`desktop/frontend/src/shell/FileEditor.tsx`; `FileEditor` puts it first;
`editor.ts` ranks `desktop/frontend/src/editor.ts` above
`desktop/frontend/src/editor.test.ts`; a query that no path contains in
order returns no hits; matching ignores case; extending a query gives the
same hits as ranking from scratch; a synthetic 50,000-path index ranks one
keystroke in under 100 ms (generous bound for CI; log the time); the cache
tests from F2.1.T2 still pass.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A small algorithm with performance bounds; standard tier is enough with good tests.
- **Dependencies**: F2.1.T2
- **Files**:
  - `desktop/frontend/src/quickOpen.ts`
  - `desktop/frontend/src/quickOpen.test.ts`

## F2.4 — Package: quick open UI

### F2.4.T1 — Quick open overlay: scope, keyboard, focus and notices

Implements `QuickOpen.tsx` and the data flow of C7 of
docs/arch/001-ide-navigation-and-task-review.md. Delivers FR-7, FR-10,
FR-12, NFR-5, NFR-6 (cached index), NFR-10, NFR-12.

Finish `desktop/frontend/src/shell/QuickOpen.tsx` over the F2.1.T2
contracts (it calls `rankPaths` and the cache in `src/quickOpen.ts`; F2.3
improves the ranking without changing them). The overlay names its scope
with the worktree label (`worktreeLabel` from `src/worktrees.ts`) or the
folder name; with no scope it says to open a folder first. ↑/↓ move a
visibly marked selection, Enter or a click opens the file in a tab (the
existing tab when the file is open already: `open` focuses it), Esc closes.
It saves `document.activeElement` on open and restores focus on close, so a
Monaco editor gets its cursor back. A cached index for the root renders at
once and `Search.Paths` re-validates it in the background; the first press
in a scope waits for it; a window `focus` calls `markAllStale()`. It shows
the "only part of the folder is listed" notice when the index is truncated,
"no matching files" when nothing matches, and a coded error's text through
`src/coded.ts`. It imports nothing from Monaco (NFR-5;
`src/bundle.test.ts` guards it). Copy in en, es and pt in
`src/i18n/parts/navigation.ts`.

This task has no new pure logic to test: it is a thin component over tested
modules. Its checks are `pnpm typecheck` (every key in en, es and pt), the
existing frontend tests, and `src/bundle.test.ts` still passing. Keep any
helper it needs (selection wrap-around, which notice to show) inline and
small; do not edit `src/quickOpen.ts`, which F2.3 owns while this runs.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: UI work over fixed contracts; standard tier.
- **Dependencies**: F2.1.T2
- **Files**:
  - `desktop/frontend/src/shell/QuickOpen.tsx`
  - `desktop/frontend/src/i18n/parts/navigation.ts`
