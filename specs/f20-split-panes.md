---
type: spec
project_id: orch
phase: 20
version: 0.1
depends_on:
  - docs/prd/007-workspace-interactions.md
  - docs/arch/007-workspace-interactions.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-18
title: Desktop workspace interactions — split panes
---

# F20 — Desktop workspace: split panes

Milestone M3 of `docs/prd/007-workspace-interactions.md` (FR-20..FR-27;
NFR-1, NFR-3, NFR-4, NFR-5, NFR-8, NFR-9), built as
`docs/arch/007-workspace-interactions.md` lays it out (C16–C21; decisions
D15–D22; *Work breakdown* F20). The middle holds any number of panes in a
grid of horizontal and vertical splits: a tab dragged onto a pane's edge
makes a new pane there, with a preview; dividers resize from the pointer
and the keyboard; an empty pane closes; ⌘\ and Close split work for N
panes; ⌘1–⌘9 and ⌃⌘ + arrows move the focus; the shape comes back after a
restart with the server terminals in it.

Rules every task here follows (the arch's *Interfaces*):

- **One model, pure.** The pane tree is `src/paneTree.ts` (*Interfaces ›
  C16*: `Leaf`, `Split`, `Layout = { root, focus, next }`, n-ary splits with
  fractional sizes, same-axis nesting flattened, D15); `src/panes.ts`
  re-exports it under the names App uses today. A tab lives in exactly one
  leaf; `tabKey` stays unique.
- **Geometry first (D16).** Panes, dividers, the drop layer and the
  terminal boxes are all absolutely positioned from `rects()`
  (`src/paneGeometry.ts`); terminals stay drawn once, outside the panes
  (`App.tsx:828-850` today), so a terminal never remounts (FR-27).
- **Seams the skeleton fixes.** F20.1.T2 mounts `PaneDropLayer`,
  `PaneDividers` and `useLayoutMemory`, and dispatches the new shortcut ids
  to `paneFocus.focusTarget`, all as stubs; F20.2–F20.5 fill those files and
  never edit `App.tsx`.
- **Words** in en, es and pt in `src/i18n/parts/shell.ts`, all added by
  F20.1.T2; later tasks only use them (NFR-5).
- **Budget (D21).** The pane tree, geometry, drop layer and dividers are in
  the main entry. The main entry stays within `scripts/chunk-budget.mjs`'s
  limit (maintainer, 2026-12-18): a task that goes over moves code to a lazy
  chunk first; the limit is raised only in a PR that says why.
- **No new dependency (D22).** HTML5 drag events, pointer events, plain DOM.
- **Tests.** Test-first (review checklist rule 24): each task's tests are
  written and seen failing before the code. Pure modules with sibling vitest
  tables; App in jsdom as `src/App.split.test.tsx` does (xterm mocked,
  bindings mocked), `localStorage` injected, fake timers. Every component
  test asserts accessible names (NFR-4).

Checks. Frontend: `cd desktop/frontend && pnpm typecheck && pnpm test &&
pnpm lint`. A task that touches the main entry (marked below) also passes
the CI budget step, `cd desktop/frontend && pnpm build && node
scripts/chunk-budget.mjs`, and states the main entry's delta in its PR.
Go is untouched in this phase.

No browser E2E package (a Wails window, as in F1–F19).

Order: F20.1.T1 (after F19.5.T1, which adds `rekey` to today's `panes.ts`),
then F20.1.T2; then F20.2.T1, F20.3.T1, F20.4.T1 and F20.5.T1 in parallel.

## F20.1 — Package: skeleton

### F20.1.T1 — The pane tree and its geometry, pure

Write `src/paneTree.ts` with every type and function of *Interfaces › C16*
(C16; D15, D19): `leaves` in reading order (top to bottom, left to right);
`open` (into the leaf holding the key, else the focused leaf); `close`
(prunes); `replace`; `activate`; `focusPane`; `splitAt(l, leaf, edge, key,
blank)` — the tab `key` moves to a new leaf on `edge` of `leaf`, focused;
when `key` is that leaf's only tab, the leaf keeps it and the new leaf opens
`blank`; a split toward an axis equal to the parent's inserts a sibling beside
`leaf` and makes that split's children equal (D15: ⌘\ twice gives three
equal panes), otherwise `leaf` becomes a new split of two at 50/50; `moveInto(l, leaf, key)`; `split(l, blank)` (⌘\: `splitAt(focus,
"right", active)`, nothing with no tab); `closeSplit(l, leaf)` (its tabs
join, after theirs, the leaf that inherits its space); `moveToNext(l, key,
blank)` (the next leaf in reading order, wrapping; one leaf → split right);
`cycle`; `mapTabs` (keys unchanged); `rekey` (keys may change, `active`
follows — the behaviour F19.5.T1 gave today's `panes.ts`); `setSizes`; and
`prune`: an empty leaf is removed and its share goes to its previous
sibling (the next when it is first); a split left with one child is
replaced by it; a split nested in one of the same axis is merged into it;
the last leaf is never removed. Leaf ids are `p<next>`.

Write `src/paneGeometry.ts` with `Rect`, `Divider`, `rects(root)`,
`dividers(root)` and `SPLIT_MIN` (240) (C17), and create `src/paneZones.ts`
(`zoneAt`, `canSplit`), `src/paneResize.ts` (`resize`, `minSize`) and
`src/paneFocus.ts` (`neighbour`, `focusTarget(l, which, rects)`) as stubs
with the signatures of *Interfaces › C16/C17*, re-exported by
`paneGeometry.ts` (zones, resize) and `paneTree.ts` (focus). Nothing imports
these files yet; `panes.ts` and App are untouched here. FR-20, FR-21,
FR-22, FR-25, FR-27 groundwork; D15.

Done when: these tests pass —
in `src/paneTree.test.ts`: `split` of one leaf with tabs A, B (B active)
gives a row of two leaves [A] [B] focused on the right; `split` of a leaf
with one tab keeps it and opens `blank` on the right; `split` twice gives one row of three leaves, each 1/3, never a nested row;
`splitAt(…, "bottom", …)` on a leaf in a row makes that leaf a column of
two; closing the only tab of the top-right leaf of a 2 × 2 grid leaves the
top row as one leaf spanning it; `closeSplit` on the right leaf of two
moves its tabs after the left's and leaves one leaf; `moveToNext` from the
last leaf wraps to the first; `open` of a key already open focuses it where
it is; `rekey` changing a key keeps it active; `leaves` of a 2 × 2 grid is
top-left, top-right, bottom-left, bottom-right; the last leaf survives
closing its last tab;
in `src/paneGeometry.test.ts`: `rects` of a row 0.3/0.7 gives x 0 / 0.3 and
widths 0.3 / 0.7; `rects` of a 2 × 2 grid gives four quarter rects;
`dividers` of a row of three gives two vertical dividers at the boundaries
and of a 2 × 2 grid three dividers.

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: A pure tree model with many small operations and a table of tests; standard tier.
- **Dependencies**: F19.5.T1
- **Files**:
  - `desktop/frontend/src/paneTree.ts`
  - `desktop/frontend/src/paneTree.test.ts`
  - `desktop/frontend/src/paneGeometry.ts`
  - `desktop/frontend/src/paneGeometry.test.ts`
  - `desktop/frontend/src/paneZones.ts`
  - `desktop/frontend/src/paneResize.ts`
  - `desktop/frontend/src/paneFocus.ts`

### F20.1.T2 — The middle renders the pane tree

Switch the window to the tree (C16, C18, C19 and C20 groundwork; D16, D19,
D20). `src/panes.ts` becomes a re-export of `paneTree.ts` (the two-pane
`Side`, `isSplit`, `unsplit` and `moveTab` go; `panes.test.ts` is replaced
by `paneTree.test.ts` — delete its cases that only test the two-pane model).
In `App.tsx`: every leaf is a `<section>` absolutely positioned from
`rects(layout.root)` (percentages of the middle), each with its own strip,
TabBar and view; the terminal boxes use the same rects; `focusSide`
becomes `focusPane(leafId)`; ⌘\ and every strip's split button call
`split`; every strip shows Close split (`closeSplit` of that leaf) when
there are two leaves or more; pane names per D20 (one leaf "Tabs"; two in a
row "Left pane"/"Right pane"; two in a column "Top pane"/"Bottom pane";
three or more "Pane n of N") on the section and its tablist. TabBar: every
tab is draggable (not only when split) and reports `onDragStart(key)` and
`onDragEnd()` to App, which keeps `draggingTab` in state; a strip's
`onDrop` calls `moveInto` for its leaf; the context menu offers Split
right, Split down (`splitAt` of the tab's leaf, `right`/`bottom`), Move to
next pane (`moveToNext`) and Close tab — "Move to other side" goes.

Mount the seams as stubs: `src/shell/panes/PaneDropLayer.tsx`
(`{ layout, draggingTab, onDropTab(leaf, zone) }`, renders nothing yet),
`src/shell/panes/PaneDividers.tsx` (`{ layout, setLayout, box }`, renders
one `role="separator"` per divider, named "Resize the panes", with
`aria-orientation` and `aria-valuenow`, no interaction yet),
`src/paneLayoutStore.ts` exporting `initialLayout(store?): Layout` (stub:
`EMPTY`) and `useLayoutMemory(layout, setLayout, { savedRemote, servers }):
{ pending: Record<string, string>; place(l: Layout, t: Tab): Layout }`
(stub: `{}` and `open`). App starts from `initialLayout()`, calls
`useLayoutMemory` once, routes the restore effect's terminal
(`App.tsx:449-457`) through `place`, and renders a leaf listed in `pending`
as the empty middle with "Waiting for <server>". `src/shortcuts.ts`'s
`GlobalShortcut` gains `focusPane1`…`focusPane9` and `focusLeft`,
`focusRight`, `focusUp`, `focusDown` (no keys mapped yet); App dispatches
them to `focusTarget(layout, which, rects)` and focuses the leaf it returns
(stub: `null`). `useSplitRatio` and `orch.split` are no longer used by App
(F20.4.T1 migrates the key). Add every word of the phase to
`src/i18n/parts/shell.ts` in en, es and pt: pane names, Split right, Split
down, Move to next pane, Close split, Waiting for <server>, the drop-zone
announcements (left, right, top, bottom, into this pane), the divider.
FR-22, FR-25, FR-26 (names), FR-27; NFR-4, NFR-5; D16, D19, D20. Touches
the main entry.

Done when: these tests pass in `src/App.split.test.tsx` (updated) — ⌘\
moves the active tab to a right pane, both draw their tabs, and Close split
on the right one merges them; with one tab, the split keeps it on the left
and opens a New Tab page on the right; a terminal moved with Move to next
pane keeps its view and shell (`terminalBox()` is the same element), and
dragged back onto the left strip folds the right pane; ⌘\ ⌘\ gives three
panes named "Pane 1 of 3"…"Pane 3 of 3"; Close split on the third returns
its tabs to the second; Split down on a tab gives "Top pane" and "Bottom
pane"; a terminal in the bottom pane is placed over the bottom half
(`style.top` at 50 %); two dividers' separators exist for three panes. The
divider-moves-with-arrows and `orch.split` assertions leave this file (they
belong to F20.3.T1 and F20.4.T1).
The CI budget step passes.

- **Model**: claude/opus
- **Estimate**: 6h
- **Reason**: A rewrite of the window's middle that must keep terminals alive and every existing behaviour; premium tier.
- **Dependencies**: F20.1.T1
- **Files**:
  - `desktop/frontend/src/panes.ts`
  - `desktop/frontend/src/panes.test.ts`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/App.split.test.tsx`
  - `desktop/frontend/src/shell/TabBar.tsx`
  - `desktop/frontend/src/shell/TabBar.test.tsx`
  - `desktop/frontend/src/shell/panes/PaneDropLayer.tsx`
  - `desktop/frontend/src/shell/panes/PaneDividers.tsx`
  - `desktop/frontend/src/paneLayoutStore.ts`
  - `desktop/frontend/src/shortcuts.ts`
  - `desktop/frontend/src/useResize.ts`
  - `desktop/frontend/src/i18n/parts/shell.ts`

## F20.2 — Package: drop zones

### F20.2.T1 — Drag a tab to any edge: zones and the preview

Fill `src/paneZones.ts` (C17): `zoneAt(rect, point, box, stripPx)` — over
the strip (`stripPx` from the leaf's top) → `center`; within the edge band
(25 % of the side, at most 120 px) → that edge, the nearest when two
overlap; else `center`. `canSplit(rect, edge, box, min = SPLIT_MIN)` —
false when either half would be narrower (left/right) or shorter
(top/bottom) than `min` px. Fill `src/shell/panes/PaneDropLayer.tsx` (C18;
D17): while `draggingTab` is set, a layer over the whole middle (above the
terminal boxes, `z-index` higher) that accepts `dragover` of
`application/x-orch-tab`, hit-tests `rects()`, and draws the preview — the
half of the pane on the zone's side, or the whole pane for `center`,
translucent with an outline — with `aria-live` text naming the target
("Split Pane 2 to the right"). Refused zones draw nothing and set
`dropEffect = "none"`: an edge `canSplit` refuses; an edge or the centre of
the tab's own leaf when it holds only that tab; the centre of the tab's own
leaf. On drop it calls `onDropTab(leaf, zone)`, which App (F20.1.T2) turns
into `splitAt` or `moveInto`. The layer unmounts on `dragend` or drop.
FR-20, FR-21; NFR-1, NFR-4; D17.

Done when: these tests pass —
in `src/paneZones.test.ts`: a point 10 px from a pane's bottom → `bottom`;
the centre → `center`; a point in the strip near the left edge → `center`;
a 400 px wide pane refuses a left/right split at `SPLIT_MIN` 240 and allows
top/bottom when 600 px high;
in `src/shell/panes/PaneDropLayer.test.tsx`: dragging a tab over a pane's
lower edge shows a preview covering its lower half and announces it;
dropping calls `onDropTab(leaf, "bottom")`; over the tab's own single-tab
pane no preview and no call; over its own pane with two tabs the edges
preview and the centre does not; the layer is gone after `dragend`;
in `src/App.drop.test.tsx`: dropping a terminal tab on a pane's bottom edge
leaves that pane above and a new pane below holding the terminal, focused,
with the same terminal element; four drops build a 2 × 2 grid and a fifth
splits the bottom-right pane down.
The CI budget step passes.

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: Drag hit-testing and an overlay above live terminals; standard tier with the model fixed.
- **Dependencies**: F20.1.T2
- **Files**:
  - `desktop/frontend/src/paneZones.ts`
  - `desktop/frontend/src/paneZones.test.ts`
  - `desktop/frontend/src/shell/panes/PaneDropLayer.tsx`
  - `desktop/frontend/src/shell/panes/PaneDropLayer.test.tsx`
  - `desktop/frontend/src/App.drop.test.tsx`

## F20.3 — Package: dividers

### F20.3.T1 — Resizable dividers, pointer and keyboard

Fill `src/paneResize.ts` (C17): `minSize(node, axis)` — a leaf is
`SPLIT_MIN`; a split along `axis` sums its children's, across `axis` takes
their maximum; `resize(l, divider, toFraction, box)` moves the boundary
between the divider's two children only (the others keep their sizes),
clamped so neither side falls under its `minSize` in px. Fill
`src/shell/panes/PaneDividers.tsx` (C18): each separator is focusable,
dragged with pointer capture (writing sizes through `setSizes` once per
frame), and moved by ← → (vertical dividers) or ↑ ↓ (horizontal) in 2 %
steps, Home/End to its bounds, with `aria-valuenow` (percent of its split)
and `aria-valuemin`/`aria-valuemax` from the bounds; a 6 px hit area, the
`col-resize`/`row-resize` cursor. FR-23; NFR-1, NFR-4.

Done when: these tests pass —
in `src/paneResize.test.ts`: moving the boundary of a 2 × 2 grid's top row
changes only the top two panes' sizes; a drag past the minimum stops at
240 px; `minSize` of a row of two leaves is 480 along the row and 240
across;
in `src/shell/panes/PaneDividers.test.tsx`: the focused vertical divider
moves left 2 % with ←, End takes it to its bound, `aria-valuenow` follows;
a pointer drag of 100 px in a 1000 px box moves it 10 %; a horizontal
divider answers ↑ ↓ and not ← →.
The CI budget step passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Clamped resizing over a tree plus an accessible control; standard tier.
- **Dependencies**: F20.1.T2
- **Files**:
  - `desktop/frontend/src/paneResize.ts`
  - `desktop/frontend/src/paneResize.test.ts`
  - `desktop/frontend/src/shell/panes/PaneDividers.tsx`
  - `desktop/frontend/src/shell/panes/PaneDividers.test.tsx`

## F20.4 — Package: layout memory

### F20.4.T1 — The shape comes back, with the server terminals in it

Fill `src/paneLayoutStore.ts` (C19; D18). Saving: on every layout change,
debounced 500 ms, write `orch.layout` = `{ v: 1, root: Shape }` where a
leaf is the `remote` ids (`"<server>:<session>"`) of its server terminals
(a restored terminal tab has a fresh tab id and keeps the session in
`remote`, `App.tsx:454`) and a split keeps `axis`, `sizes` and children.
`initialLayout()`: read `orch.layout` defensively (missing, another `v`,
unparsable or a throwing store → `EMPTY`, NFR-8); rebuild the shape with
empty leaves, dropping at once every leaf with no remote id (prune rules of
F20.1.T1). `useLayoutMemory`: `pending` maps each kept leaf to its server's
name until it holds a tab; when `savedRemote` and `servers` are known,
leaves whose ids `restoreTabs` does not yield (server removed) are dropped;
`place(l, tab)` puts a restored terminal into the leaf whose shape listed
its `remote` id (else `open`), and clears its pending mark; a leaf whose
server ends offline or failed before its terminals attach is closed (the
maintainer's exception to FR-22, PRD v0.3: a waiting pane stays, showing
"Waiting for <server>", until the server connects or fails). Migration: when
there is no `orch.layout` and `orch.split` holds a number in (0, 1), that
ratio becomes the sizes of the first split made from one leaf, then
`orch.split` is removed (D18). FR-22 (exception), FR-24; NFR-8; D18.

Done when: these tests pass —
in `src/paneLayoutStore.test.ts`: a 2 × 2 grid whose right column holds two
`devbox` terminals saves a shape that loads back as a column of two
pending leaves with their proportion; a shape with only local tabs loads as
one empty leaf; a corrupt entry and a `v: 2` entry load `EMPTY`; a
throwing store loads `EMPTY` and saving does not throw; `orch.split = 0.3`
with no `orch.layout` makes the first split 0.3/0.7 and removes the key;
in `src/App.restore.test.tsx`: three panes holding a file, a task and a
`devbox` terminal, saved and relaunched (fresh render with the same
storage), show one pane with "Waiting for devbox" while `devbox` connects
and the terminal in it once connected; with `devbox` turning offline
instead, the waiting pane closes; with no server terminal saved, one empty
pane.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Persistence with migration and an asynchronous restore; standard tier.
- **Dependencies**: F20.1.T2
- **Files**:
  - `desktop/frontend/src/paneLayoutStore.ts`
  - `desktop/frontend/src/paneLayoutStore.test.ts`
  - `desktop/frontend/src/App.restore.test.tsx`

## F20.5 — Package: keys and docs

### F20.5.T1 — Focus panes from the keyboard, and the README

Map the keys in `src/shortcuts.ts`'s `globalShortcut` (C20; D20): ⌘1…⌘9
(no other modifier) → `focusPane1`…`focusPane9`; ⌃⌘ + ← → ↑ ↓ →
`focusLeft`/`focusRight`/`focusUp`/`focusDown`, checked before the existing
`ctrlKey` branch (`shortcuts.ts:29`) so ⌃` still opens a terminal and ⌃\
keeps its meaning off a Mac. Fill `src/paneFocus.ts`: `neighbour(l, leaf,
edge, rects)` — the leaf across that edge whose span overlaps the current
leaf's the most, ties to the one nearest the top-left, `null` at the
window's edge; `focusTarget(l, which, rects)` — `focusPaneN` is the Nth
leaf in reading order (`null` past the last), `focusLeft`… its
`neighbour`. Rewrite item 15 of `desktop/README.md` for N panes: drag a tab
to an edge, Split right / Split down / Move to next pane, ⌘\ always splits,
Close split per pane, dividers, ⌘1–⌘9 and ⌃⌘ + arrows, the shape kept
across restarts with only server terminals restored. FR-26; NFR-4; D20.

Done when: these tests pass —
in `src/shortcuts.test.ts`: ⌘4 is `focusPane4`; ⌘⇧4 and ⌥⌘4 are not; ⌃⌘←
is `focusLeft`; ⌃` is still `newTerminal`; ⌘\ is still `splitEditor`;
in `src/paneFocus.test.ts`: in a 2 × 2 grid, `focusPane4` is the
bottom-right leaf, `focusLeft` from it is the bottom-left, `focusUp` the
top-right, `focusRight` from it `null`; `focusPane5` in a grid of four is
`null`; in a row [A] [column B/C], `focusRight` from A is B (the larger
overlap, ties to the top).

- **Model**: claude/haiku
- **Estimate**: 2h
- **Reason**: Key mapping and a small geometric lookup with a docs edit; cheap tier is enough.
- **Dependencies**: F20.1.T2
- **Files**:
  - `desktop/frontend/src/shortcuts.ts`
  - `desktop/frontend/src/shortcuts.test.ts`
  - `desktop/frontend/src/paneFocus.ts`
  - `desktop/frontend/src/paneFocus.test.ts`
  - `desktop/README.md`
