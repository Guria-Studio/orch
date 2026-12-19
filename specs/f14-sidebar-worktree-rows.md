---
type: spec
project_id: orch
phase: 14
version: 0.1
depends_on:
  - docs/arch/005-orca-style-sidebar.md
  - docs/prd/005-orca-style-sidebar.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-18
title: Rich worktree rows with folding
---

# F14 — Rich worktree rows with folding

Milestone M3 of `docs/prd/005-orca-style-sidebar.md` (FR-10, FR-11, FR-12,
FR-13, FR-14, FR-15, FR-16, FR-19; NFR-1..NFR-5, NFR-7), built as the
architecture `docs/arch/005-orca-style-sidebar.md` lays it out (components
C10 `worktreeRows` / `partitionWorktrees` / `withLastKnown`, C11
`hidingHint.ts`, C12 `SidebarRow` / `HidingRow` / `rovingRows.ts`; decisions
D6, D7, D9, D10, D14; *Work breakdown* F14). Under each project, after the
checkout row F13 added, every active task worktree gets a row with its
branch, its agents, its open pull requests and its last activity; inactive
worktrees fold into one "Hiding N worktrees" row; a row opens its folder,
highlights as the active root and is reachable from the keyboard; a server
that stops answering keeps its last-known rows, dimmed and labelled. Where
the PRD and the architecture differ (FR-5, FR-11 per D9; FR-12/FR-13's data
landing in M2), the architecture wins.

Rules every task here follows (the arch's *Interfaces* and *Work breakdown*):

- **Data.** No new read: rows are joined in the page from the overviews F12
  and F13 deliver (`useSidebarSnapshot`, `FolderOverview` with `HeadAt` and
  `PRs`) and the task data `useProjects` already polls (`Workspace.project`'s
  tasks) and the conversations the page holds (D1, NFR-1). No Go change and
  no binding change in F14.
- **Contracts.** The types and signatures of *Frontend contracts*
  (`sidebarModel.ts`, `hidingHint.ts`, `rovingRows.ts`, the component props)
  are fixed; F14.1 fills them as stubs and later packages fill bodies without
  changing them. `ACTIVE_WINDOW_MS` is the constant in `sidebarModel.ts`
  (D7): activity exactly 24 h old is active, older is not.
- **Persistence.** View state lives in `localStorage` under `orch.sidebar.*`
  (D2); every reader tolerates a missing, foreign or corrupt value (reads as
  the default) and never throws; storage is passed in (`Storage | null`) so
  tests use a fake.
- **Accessibility.** Every icon-only control has an accessible name and a
  tooltip; every state (working, attention, idle, stale) shows a shape or
  text beside colour (NFR-4).
- **Copy** in en, es and pt in the i18n part the arch assigns to the package;
  the typecheck that fails on a missing translation enforces NFR-7.
- **Tests.** Test-first (review checklist rule 24): write the *Done when*
  tests and see them fail before implementing. Logic in pure `src/*.ts` with
  sibling tests; components thin; jsdom per file (`// @vitest-environment
  jsdom`); time is passed in (`now`), never read from the wall clock in a
  pure function; no `setTimeout` waits.

Checks: `cd desktop/frontend && pnpm typecheck && pnpm test` (and `pnpm
lint`). F14 touches no Go, so the Go suites only need to stay green.

No browser E2E package (a Wails window, as in F1–F11): the jsdom component
tests that cross from the model to the rendered tree (F14.1.T2, F14.5) are
the integration tests.

Order: F14.1.T1 then F14.1.T2 (the skeleton, after every F13 package
task, F13.2.T1 through F13.5.T3, whose files or data F14 builds on); then
F14.2 (after F14.1.T1), F14.3, F14.4.T1, F14.4.T2 and F14.5 (after F14.1.T2)
run in parallel with disjoint files.

## F14.1 — Package: skeleton

### F14.1.T1 — Model skeleton: worktree rows, folding and last-known stubs in buildSidebar

Implements the model half of the F14 skeleton of
docs/arch/005-orca-style-sidebar.md (*Work breakdown* F14.1; C10; contracts
`worktreeRows`, `partitionWorktrees`, `withLastKnown`, `Dismissal`,
`Dismissals`, `hintDismissed`, `readDismissals`, `dismiss` in *Frontend
contracts*). F13 left `buildSidebar` (`src/sidebarModel.ts`) producing host
groups, project entries and checkout rows, with `ProjectEntry.worktrees`
and `hidden` empty and `showHint` false.

In `src/sidebarRows.ts`, add `worktreeRows(w, o, input)` with a minimal
body: one `SidebarRow` per `o.worktrees` entry, `kind: "worktree"`, `key`
unique per project and row, `root` the worktree's root (already qualified
for a remote one), `projectRoot` the project's root, `branch`, `repo: true`,
`taskId`, and empty `agents` / `prs`, `lastAt` "" and `idle` false; `[]`
when `o` is undefined or the folder is not an orch project. F14.2 replaces
the body. Create `src/folding.ts` with `partitionWorktrees` returning every
row visible, `hidden: []`, `showHint: false` (F14.3 fills it). Create
`src/hidingHint.ts` with the three functions of the contract and stub
bodies: `hintDismissed` false, `readDismissals` `{}`, `dismiss` returns `{}`
and writes nothing (F14.3 fills them; the key is
`orch.sidebar.hidingDismissed`). Create `src/staleHosts.ts` with
`withLastKnown` returning `model` unchanged (F14.5 fills it). In
`buildSidebar`, per project: call `worktreeRows`, pass the rows to
`partitionWorktrees` with `now`, whether `input.expanded` holds the
project's root, `input.dismissed[root]` and `input.hits?.get(root)`, and set
`worktrees`, `hidden` and `showHint` from its result; `withLastKnown` is not
called here (F14.5 applies it in `useSidebar`). Keep every F13 behaviour.

Done when: these tests pass in `desktop/frontend/src/sidebarModel.test.ts` —
an orch project whose overview lists worktree `T7` on branch `orch/T7` and
whose tasks hold `T7` in progress gives, under that project, one worktree
row reading `orch/T7` with `taskId` `T7` and T7's root; a plain folder
(overview with `orch` false) gets no worktree rows; a project with no
overview yet gets no worktree rows and keeps its checkout row; the F13
assertions of the file still pass; `pnpm typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Stubs and composition against contracts the arch fixes, in pure TS with one model test; standard tier.
- **Dependencies**: F13.2.T1, F13.2.T2, F13.3.T1, F13.3.T2, F13.4.T1, F13.5.T1, F13.5.T2, F13.5.T3
- **Files**:
  - `desktop/frontend/src/sidebarModel.ts`
  - `desktop/frontend/src/sidebarModel.test.ts`
  - `desktop/frontend/src/sidebarRows.ts`
  - `desktop/frontend/src/folding.ts`
  - `desktop/frontend/src/hidingHint.ts`
  - `desktop/frontend/src/staleHosts.ts`

### F14.1.T2 — Tree skeleton: worktree rows render and open, bare hiding row, roving hook, old list gone

Implements the UI half of the F14 skeleton of
docs/arch/005-orca-style-sidebar.md (*Work breakdown* F14.1; C12; props of
`shell/ProjectTree.tsx` and `shell/SidebarRow.tsx` in *Frontend contracts*;
`useRovingRows` signature; i18n part `parts/hiding.ts`).

In `src/shell/ProjectTree.tsx`, under each project's checkout row render
the project's visible worktree rows (`ProjectEntry.worktrees`) with
`SidebarRow`, then, when `showHint` is true, a bare `src/shell/HidingRow.tsx`
(props: `count`, `onExpand`, `onDismiss`; renders the count and two plain
buttons; F14.3 gives it its copy and names). `SidebarRow` receives
`active` (its `root` equals `activeRoot`), `onOpen` and `onOpenTerminal`:
`onOpen` for a worktree row calls `onOpenWorktree(projectRoot, {taskId,
root, branch, legacy})`, for a checkout row `onWorkspace(root)`, as the old
folder row did; `onOpenTerminal` calls `onOpenTerminal(root)`. In
`SidebarRow`, render the branch with the task id in the tooltip for a
worktree row, call `onOpen` on click and set `aria-current` when active
(F14.4 completes menu, keyboard and highlight).

The expanded set ("Hiding N" opened, session only) and the dismissals live
where `useSidebar` is called (`src/shell/Sidebar.tsx`), because they are
inputs of `buildSidebar` (`SidebarInput.expanded`, `.dismissed`): Sidebar
holds `expanded` in state and the dismissals from `readDismissals(
localStorage)` (guarded when storage is absent), passes both to
`useSidebar`, and gives `ProjectTree` `onExpandHidden(root)` (adds the root
to `expanded`) and `onDismissHint(root)` (sets the dismissals to `dismiss(
localStorage, root, allIds, hiddenIds)` with the project's worktree task
ids and its hidden rows' task ids).

Roving keyboard contract (create `src/rovingRows.ts` with `useRovingRows(
container)` as a no-op; F14.4.T2 fills it): every focusable row of the tree
— host header (`HostGroup.tsx`), project row (`ProjectRow.tsx`), checkout
and worktree rows (`SidebarRow.tsx`), the hiding row (`HidingRow.tsx`) —
carries `data-row="<key>"` and `tabIndex={-1}`; a row that folds carries
`aria-expanded` and a child button marked `data-row-toggle`; the row element
handles click as its open action and `contextmenu` as its menu.
`ProjectTree` calls `useRovingRows` on its container.

Remove the `Worktrees` list from the sidebar: `src/shell/Worktrees.tsx`
keeps exporting `useWorktrees` (the task page uses it,
`shell/TaskPage.tsx:73`) and loses the `Worktrees` component;
`Sidebar.tsx` no longer renders it. Keep `parts/worktrees.ts` keys (the
task page still reads some). Wire in `src/App.tsx` whatever the tree's new
callbacks need (`onOpenWorktree`, `onOpenTerminal` already exist,
`App.tsx:169-173`). Create `src/i18n/parts/hiding.ts` with empty en, es and
pt dictionaries and register it in `src/i18n/en.ts`, `es.ts`, `pt.ts`.

Done when: these tests pass — `desktop/frontend/src/shell/ProjectTree.worktrees.test.tsx`:
a model with worktree `T7` on `orch/T7` (task `T7` in progress) renders a
row reading `orch/T7` under its project whose tooltip names `T7`, and
clicking it calls `onOpenWorktree` with the project root and T7's root;
clicking the checkout row calls `onWorkspace` with the project root; the row
whose root equals `activeRoot` has `aria-current` and no other row does;
every host header, project, checkout, worktree and hiding row has a
`data-row` attribute; with `showHint` true the hiding row renders and its
two buttons call `onExpandHidden` / `onDismissHint` with the project root;
`desktop/frontend/src/shell/Sidebar.test.tsx`: the sidebar no longer renders
the old "Worktrees" list and its other assertions still pass; the existing
`TaskPage` tests (which use `useWorktrees`) still pass; `pnpm typecheck`
passes with `parts/hiding.ts` registered.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: UI wiring across shared shell files over fixed contracts; standard tier.
- **Dependencies**: F14.1.T1
- **Files**:
  - `desktop/frontend/src/shell/ProjectTree.tsx`
  - `desktop/frontend/src/shell/ProjectTree.worktrees.test.tsx`
  - `desktop/frontend/src/shell/HidingRow.tsx`
  - `desktop/frontend/src/shell/SidebarRow.tsx`
  - `desktop/frontend/src/shell/HostGroup.tsx`
  - `desktop/frontend/src/shell/ProjectRow.tsx`
  - `desktop/frontend/src/rovingRows.ts`
  - `desktop/frontend/src/shell/Worktrees.tsx`
  - `desktop/frontend/src/shell/Sidebar.tsx`
  - `desktop/frontend/src/shell/Sidebar.test.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/i18n/parts/hiding.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`

## F14.2 — Package: task agents and activity on worktree rows

### F14.2.T1 — worktreeRows: task agents, pull requests, last activity and idle

Implements `worktreeRows` of C10 in docs/arch/005-orca-style-sidebar.md
(*Frontend contracts*: `SidebarRow`, `AgentGlyph`, `RowPR`; decisions D9,
D10; *PRD tension* "FR-11 on a question") and the task-agent visuals of
C12's `AgentGlyphs`. Delivers FR-10, FR-11, FR-12 and FR-13 on worktree
rows. Replaces F14.1.T1's minimal body in `src/sidebarRows.ts`.

Per worktree of the overview, join by task id with the project's tasks
(`Workspace.project.tasks`; a worktree whose task is not there is a row with
git facts only). Agents: the task when `in-progress` (a glyph with `kind:
"task"`, `working: true`, `brand` from the task's `model` backend — the part
before `/`, through `brandFor` in `src/agentBrand.ts` — and `attention`
`"stalled"` when `stalled`) or `blocked` with a `question` (`working:
false`, `attention: "question"`; use `needsOperator` from `src/attention.ts`
for the attention value); plus one `kind: "chat"` glyph per busy
conversation whose `root` equals the worktree's root (`working: true`,
brand from the conversation's `agentId` / `agent`). PRs: the folder
listing's `PRs.open` whose `branch` equals the row's branch, `source:
"forge"`; when the listing's `state` is not `ok` and the task is neither
`done` nor `merged_locally` and has a `pr_url`, that URL as one PR with
`source: "task"` (number parsed from the URL's last path segment, 0 when
absent). Last activity (D10): the latest of the task's `last_updated`, the
row's conversations' last item `at`, and the worktree's `headAt`; `""` when
none is known. `idle` = no agent and (`lastAt` unknown or `now - lastAt >
ACTIVE_WINDOW_MS`). Also extend `checkoutRow` so a project's task that
needs a glyph (in progress, or blocked on a question) and has no worktree in
the overview shows its glyph on the checkout row (a project run with
worktrees off), without changing F13's other checkout behaviour.

In `src/shell/AgentGlyphs.tsx`, render a task glyph with the agent's logo
(`AgentLogo`, `shell/AgentPicker.tsx:15`), a spinning ring only while
`working`, and a `!` badge when `attention` is set, its accessible name
saying the agent and the state ("Claude working on T7", "Claude waiting:
question on T7", "Claude stalled on T7"). Copy in `parts/rows.ts`.

Done when: these tests pass — `desktop/frontend/src/sidebarRows.test.ts`:
task `T7` in progress in worktree `orch/T7` gives one working, not-attention
task glyph and `idle` false; the same task blocked with a question gives a
not-working glyph with `attention` "question"; in progress and stalled gives
`attention` "stalled"; a done task with no busy conversation gives no glyph;
a busy conversation rooted in the worktree adds a chat glyph, one rooted in
the project's checkout does not; a worktree untouched for two days with no
agent is `idle` with `lastAt` two days back; last activity exactly
`ACTIVE_WINDOW_MS` old is not idle and 1 ms older is; the latest of
`last_updated`, a conversation's last `at` and `headAt` wins; a branch with
two open PRs in an `ok` listing gives two forge PRs and a fork-free listing
without the branch gives none; a PR present in one listing and absent from
the next (merged) disappears from the row; a listing in `error` with the
task's `pr_url` gives one `task` PR, and none when the task is `done` or
`merged_locally`; a worktree whose task is not in `tasks.json` gives a row
with branch and `headAt` only; an in-progress task with no worktree shows
its glyph on the checkout row; `desktop/frontend/src/shell/AgentGlyphs.test.tsx`:
a working glyph has the spinner and no `!`, a question glyph has the `!`
and no spinner, each with its accessible name. `pnpm typecheck` passes with
the new keys in en, es and pt.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A pure join with explicit rules and many small cases plus a thin component; standard tier.
- **Dependencies**: F14.1.T1
- **Files**:
  - `desktop/frontend/src/sidebarRows.ts`
  - `desktop/frontend/src/sidebarRows.test.ts`
  - `desktop/frontend/src/shell/AgentGlyphs.tsx`
  - `desktop/frontend/src/shell/AgentGlyphs.test.tsx`
  - `desktop/frontend/src/i18n/parts/rows.ts`

## F14.3 — Package: folding and the hiding row

### F14.3.T1 — partitionWorktrees, the hiding-hint dismissal and the HidingRow

Implements `partitionWorktrees` (`src/folding.ts`) of C10, `hidingHint.ts`
of C11 and `HidingRow` of C12 in docs/arch/005-orca-style-sidebar.md
(decision D6; *Risks* "Search vs folding"). Delivers FR-14 and the folding
half of FR-4. Replaces F14.1.T1's stubs.

`partitionWorktrees(rows, {now, expanded, dismissal, hits})`: a row is
active when it has an agent or its `lastAt` is within `ACTIVE_WINDOW_MS` of
`now`; active rows and rows whose root is in `hits.worktrees` are visible,
in their original order; when `expanded`, every row is visible and
`hidden` is empty; otherwise the rest are `hidden`, and `showHint` is true
when `hidden` is not empty and `hintDismissed(dismissal, allIds,
hiddenIds)` is false (ids are the rows' task ids). `hintDismissed(d, all,
hidden)`: false when `d` is undefined; true only when every id of `all` is
in `d.seen` and every id of `hidden` is in `d.hidden` — so the hint
returns when a worktree appears that was not there at ×, or a worktree
becomes hidden that was not hidden then (D6). `readDismissals(s)` reads
`orch.sidebar.hidingDismissed` (JSON `Dismissals`), returning `{}` for a
missing, non-JSON or wrongly shaped value and dropping malformed entries;
`dismiss(s, root, all, hidden)` records `{seen: all, hidden}` for the root,
writes, and returns the new map (a null storage or a failing `setItem`
still returns it).

`src/shell/HidingRow.tsx`: "Hiding N worktrees" (plural), a › button named
"Show N hidden worktrees" and a × button named "Dismiss", each with a
tooltip, keeping F14.1.T2's `data-row` and callbacks. Copy in
`parts/hiding.ts` (en, es, pt).

Done when: these tests pass — `desktop/frontend/src/folding.test.ts`: two
active and six inactive rows give two visible, six hidden and `showHint`
true; `expanded` gives all eight visible and no hint; a row at exactly
`ACTIVE_WINDOW_MS` is visible and 1 ms older is hidden; a row with an agent
and old activity is visible; a hidden, dismissed row whose root is a search
hit is visible while the others stay hidden; a dismissal covering the
current ids gives `showHint` false with the rows still hidden;
`desktop/frontend/src/hidingHint.test.ts`: `hintDismissed` is false with no
dismissal; true after `dismiss` with the same ids; false when a new
worktree id appears; false when an id that was visible at × becomes hidden
(the hidden set grows); still true when a hidden worktree is removed;
`readDismissals` returns `{}` for a missing key, `"not json"`, `[]` and
`{"/p": 3}`; `dismiss` with a storage whose `setItem` throws returns the map
without throwing; `desktop/frontend/src/shell/HidingRow.test.tsx`: the row
reads "Hiding 6 worktrees", › and × have their accessible names and call
`onExpand` / `onDismiss`. `pnpm typecheck` passes with the keys in en, es
and pt.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Pure set logic with persisted state and a small component, all specified by D6; standard tier.
- **Dependencies**: F14.1.T2
- **Files**:
  - `desktop/frontend/src/folding.ts`
  - `desktop/frontend/src/folding.test.ts`
  - `desktop/frontend/src/hidingHint.ts`
  - `desktop/frontend/src/hidingHint.test.ts`
  - `desktop/frontend/src/shell/HidingRow.tsx`
  - `desktop/frontend/src/shell/HidingRow.test.tsx`
  - `desktop/frontend/src/i18n/parts/hiding.ts`

## F14.4 — Package: open, highlight, menu and keyboard

### F14.4.T1 — Row open, active highlight and context menu

Implements the open / highlight / menu part of C12's `SidebarRow` in
docs/arch/005-orca-style-sidebar.md (*Work breakdown* F14.4; *Risks* "Join
cost or rendering at 300 rows"). Delivers FR-15, FR-16 and the click half
of NFR-2, with NFR-4.

In `src/shell/SidebarRow.tsx`: a click calls `onOpen` (Enter reaches it as a click through F14.4.T2's keyboard, so the row adds no key handler of its own); the active row
(`active` true) gets the highlight class and `aria-current="true"`; a
`contextmenu` event (right click, or the one F14.4.T2's keyboard dispatches)
opens `shell/ContextMenu.tsx` at the row with Open (`onOpen`), Open terminal
(`onOpenTerminal`, PRD 001 FR-29) and, when the row has PRs, Open pull
request — one item opening the URL with `Browser.OpenExternal`
(`desktop/browser.go:373`) for one PR, one `#number title` item per PR for
several. Keep F14.1.T2's `data-row`, `tabIndex` and `aria-expanded`
markup. Add "Open pull request" to `parts/worktrees.ts` (en, es, pt). Extend
`src/sidebarScale.test.tsx` (F13.4.T1's 10 × 30 model, which measures build
and render only and leaves NFR-2's click bound to this task) with a click on
a row of the rendered 300-row tree whose `onOpen` runs within 100 ms, as a
regression guard in jsdom.

Done when: these tests pass — `desktop/frontend/src/shell/SidebarRow.test.tsx`:
clicking a worktree row calls `onOpen` once; with `active` the row has
`aria-current` and the highlight; the
context menu's Open terminal calls `onOpenTerminal` and the parent's handler
receives the worktree's root; a row without PRs has no "Open pull request"
item; a row with one PR opens its URL through `Browser.OpenExternal`; a row
with two PRs lists both as `#number title`; in a rendered `ProjectTree`
whose `activeRoot` follows the click, after clicking `orch/T7`'s row exactly
one row has `aria-current`, and opening the checkout moves it to the
checkout row; the F13 assertions of the file still pass;
`desktop/frontend/src/sidebarScale.test.tsx`: the 300-row click guard
passes. `pnpm typecheck` passes.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Component behaviour over existing menu and browser helpers; standard tier.
- **Dependencies**: F14.1.T2
- **Files**:
  - `desktop/frontend/src/shell/SidebarRow.tsx`
  - `desktop/frontend/src/shell/SidebarRow.test.tsx`
  - `desktop/frontend/src/sidebarScale.test.tsx`
  - `desktop/frontend/src/i18n/parts/worktrees.ts`

### F14.4.T2 — Roving keyboard focus across the project tree

Implements `useRovingRows` (`src/rovingRows.ts`) of C12 in
docs/arch/005-orca-style-sidebar.md (*Frontend contracts*; the roving
contract F14.1.T2 put in the markup). Delivers NFR-5 for the tree. Replaces
F14.1.T2's no-op.

One roving `tabIndex` over the container's `[data-row]` elements in
document order: exactly one has `tabIndex=0` — the one with
`aria-current`, else the first — and the rest `-1`, recomputed when rows
change (a `MutationObserver` on the container). Tab enters the tree on that
row and leaves it to the next control. ↑/↓ move focus to the previous/next
row, across project and host boundaries, stopping at the ends. → on a row
with `aria-expanded="false"` clicks its `[data-row-toggle]` (unfold); on an
expanded row moves to the next row. ← on an expanded row clicks its toggle
(fold); on any other row moves focus to the nearest preceding row that
folds (its parent). Enter clicks the row. Shift+F10 and the ContextMenu key
dispatch a `contextmenu` event on the row at its position. Keys with ⌘,
Ctrl or ⌥ are never handled or prevented, so ⌘B, ⌘K, ⌘O, ⌘P and ⇧⌘F reach
the window's handlers (`App.tsx` capture and bubble listeners). The focused
row shows a visible focus ring (`focus-visible` class). Add a short "Sidebar"
section to `desktop/README.md`: rows, folding, ×, opening, the keyboard and
last-known rows for an offline server.

Done when: these tests pass in `desktop/frontend/src/rovingRows.test.tsx` —
on a container with two host groups, each with a project, a checkout and
two worktree rows: only one row has `tabIndex` 0, and it is the
`aria-current` one when present; ↓ from the last row of the first host
focuses the second host's header; ↑ at the first row and ↓ at the last stay
put; → on a folded host clicks its toggle and ← on an unfolded one folds
it; ← on a worktree row focuses its project row; Enter clicks the focused
row; Shift+F10 dispatches one `contextmenu` on it; keydown events with
`metaKey` for `b`, `k`, `o`, `p` and with `metaKey`+`shiftKey` for `f` are
not `defaultPrevented` and reach a `window` listener; adding a row keeps a
single `tabIndex` 0. `pnpm typecheck` and `pnpm lint` pass.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A self-contained DOM hook with a precise key table; standard tier.
- **Dependencies**: F14.1.T2
- **Files**:
  - `desktop/frontend/src/rovingRows.ts`
  - `desktop/frontend/src/rovingRows.test.tsx`
  - `desktop/README.md`

## F14.5 — Package: remote rows when the server is away

### F14.5.T1 — Last-known groups for an offline or stale server

Implements `withLastKnown` (`src/staleHosts.ts`) of C10 and its use in
`useSidebar` (C12) in docs/arch/005-orca-style-sidebar.md (*Frontend
contracts*; C5 `staleSince`; C11 `lastKnown.ts` from F13.4). Delivers FR-19.
Replaces F14.1.T1's stub.

`withLastKnown(model, last, overviews, servers)`: for each host group whose
server is not connected (`servers`) or whose `overviews.hosts` entry is not
ok, take that host's group from `last` when it has one, with `stale: true`
and `since` = `overviews.staleSince` for the host (else the last model's
`savedAt` passed through `last`), keeping its projects and rows as saved;
with no last-known group, keep the live group with `stale: true` and the
same `since`. Connected hosts with an ok state are untouched, so
reconnecting replaces the stale rows with live ones on the next build. The
local group is never stale. In `src/useSidebar.ts`, apply `withLastKnown`
after `buildSidebar` with the last-known model F13.4 reads, and save the
result as before (the `stale` flag is recomputed on read, so a relaunch
with the server still offline shows the saved rows dimmed).

In `src/shell/HostGroup.tsx` a stale group is dimmed (rows included, by the
group container) and shows "Last known · <time>" (`ago(since)`), with
accessible text saying the rows are not current; in
`src/shell/ProjectRow.tsx` a stale project's warning tooltip says the
server is offline. Keep F14.1.T2's `data-row` markup. Copy in
`parts/projects.ts` (en, es, pt).

Done when: these tests pass — `desktop/frontend/src/staleHosts.test.ts`: a
connected, ok server keeps its live group; a disconnected server with a
last-known group gets that group, `stale` true and `since` from
`staleSince`; a server whose `HostState` is `remote.protocol` is treated the
same; a disconnected server with no last-known group keeps its live group
marked stale; the local group is never stale; reconnecting (ok state)
replaces the stale group with the live one; `desktop/frontend/src/useSidebar.stale.test.tsx`:
a running task in a worktree on `devbox` gives a row with the same branch,
glyph, PR count and time fields as the same data on the local host;
disconnecting `devbox` keeps those rows with `stale` true; a fresh hook
with a saved model and `devbox` offline renders the saved `devbox` rows on
first render; `desktop/frontend/src/shell/HostGroup.stale.test.tsx`: a
stale group renders dimmed with the "Last known" note and its accessible
text, a live one without them. `pnpm typecheck` passes with the keys in
en, es and pt.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A pure merge over existing state plus two thin components; standard tier.
- **Dependencies**: F14.1.T2
- **Files**:
  - `desktop/frontend/src/staleHosts.ts`
  - `desktop/frontend/src/staleHosts.test.ts`
  - `desktop/frontend/src/useSidebar.ts`
  - `desktop/frontend/src/useSidebar.stale.test.tsx`
  - `desktop/frontend/src/shell/HostGroup.tsx`
  - `desktop/frontend/src/shell/HostGroup.stale.test.tsx`
  - `desktop/frontend/src/shell/ProjectRow.tsx`
  - `desktop/frontend/src/i18n/parts/projects.ts`

## F14.6 — Package: lean rows at scale

### F14.6.T1 — Idle icon in CSS and the scale guard on full rows

NFR-2's scale guard (`src/sidebarScale.test.tsx`, run strict by
`pnpm test:perf` in the desktop-perf CI job) measured F14.2.T1's tree:

- The 10 × 30 model's warm render went from about 28–48 ms to 87 ms
  (median of 5, the file alone).
- That leaves 13 ms under the 100 ms bound.
- Inside the full suite, where vitest runs files in parallel, it read
  133–143 ms.

The cost is per worktree row. F14.2.T1 gave every idle row a lucide `<Moon>`
`<svg>` (all 300 rows of the scale model are idle), and #931 had already
measured an `<svg>` per row at a third of the tree's mount time; that is why
the row's leading icon is a CSS mask (`src/shell/rowIcons.ts`,
`[data-row-icon]` in `index.css`). This task does the same for the idle icon
and makes the guard measure rows as the app draws them. It adds no dependency
(NFR-6). It does not window the list: D14's windowing stays the next step if
this is not enough.

Idle icon:

- In `src/shell/rowIcons.ts`, add lucide's Moon shape at stroke 1.75 as
  `IDLE_ICON_SHAPES`, and a `--row-idle-icon` entry in `ROW_ICON_VARS` built
  with the same `maskImage`. `ProjectTree` already sets `ROW_ICON_VARS` on its
  container, so it does not change.
- In `src/shell/SidebarRow.tsx`, the idle marker stays a `span` with
  `role="img"`, `aria-label` and `title` of `rows.idle`, and gains
  `data-row-idle`. It holds no child element.
- In `src/index.css`, `[data-row-idle]::before` draws the mask at 12 px in
  `currentColor`, as `[data-row-icon]::before` does.
- Nothing else in the row changes: the time, the dimming, the agents and the
  PR badge.

Scale guard: the hand-built model of the second case in `sidebarScale.test.tsx`
gives every worktree row `idle: true` and a `lastAt`, so it measures the row
with its idle icon and its time. The bounds are unchanged.

Docs: in docs/arch/005-orca-style-sidebar.md, add to D14 one sentence:

- the measurement above;
- that rows stay lean (no per-row `<svg>` for state icons);
- that windowing remains the fallback if the strict guard fails.

Report the before/after medians of `pnpm test:perf` in the pull request
description.

Done when these tests pass:

- `desktop/frontend/src/shell/rowIcon.test.tsx`: the idle shape equals
  lucide's Moon at stroke 1.75, as the checkout and worktree shapes already
  do.
- `desktop/frontend/src/shell/SidebarRow.test.tsx`:
  - an idle worktree row has one `img` named "Idle" with `data-row-idle`;
  - that row contains no `<svg>` at all;
  - a row that is not idle has no `[data-row-idle]`.
- `desktop/frontend/src/sidebarScale.test.tsx`: both cases pass under
  `PERF_STRICT=1` (`pnpm test:perf`), with the second case's rows idle and
  timed.
- `pnpm typecheck` and `pnpm lint` pass.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: The pattern exists (rowIcons.ts and its guard test); a contained change in one row component, its CSS and two tests. Standard tier.
- **Dependencies**: F14.2.T1, F14.4.T1
- **Files**:
  - `desktop/frontend/src/shell/rowIcons.ts`
  - `desktop/frontend/src/shell/rowIcon.test.tsx`
  - `desktop/frontend/src/shell/SidebarRow.tsx`
  - `desktop/frontend/src/shell/SidebarRow.test.tsx`
  - `desktop/frontend/src/index.css`
  - `desktop/frontend/src/sidebarScale.test.tsx`
  - `docs/arch/005-orca-style-sidebar.md`
