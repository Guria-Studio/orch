---
type: arch
project_id: orch
version: 0.3
depends_on:
  - docs/prd/007-workspace-interactions.md
  - docs/arch/000-discovery.md
  - docs/arch/002-remote-workspace.md
generated_by: orch-arch
generated_at: 2026-12-18
title: "Desktop workspace interactions: graph canvas, file drag and drop, split panes — architecture"
---

# Desktop workspace interactions — architecture

**Accepted by the maintainer on 2026-12-18**: D1–D22 and the F18/F19/F20
split as written, F20 depending on F19.5; two further decisions of the same
day are recorded under *Closed points* and folded into D18 and D21.
Version 0.3 adds the skeleton seams the specs (`specs/f18-…`, `f19-…`,
`f20-…`) needed, under *Interfaces › Seams fixed by the specs*, and makes
same-axis splits equal as D15 says; no decision changed.

Three independent slices of the desktop window, one phase each: **F18**
graph canvas (PRD M1), **F19** file tree drag and drop (M2), **F20** split
panes (M3). F12–F14 are planned on another branch and F15–F17 are ARCH 006's,
so this document starts at F18. The PRD is version 0.2: its two open
questions were decided by the maintainer (a trackpad swipe pans; the layout
keeps its shape only), so nothing here waits on an answer.

## Context

**Graphs.** `board.ts` lays out any DAG with the dashboard's own
`layoutGraph` (`board.ts:5`, imported from `web/src/lib/graphLayout`) and
returns a `Drawing` — card positions, elbow paths, width and height
(`board.ts:45-50`, `drawGraph` at `:63`). Two views draw one: the task graph,
`Graph` in `shell/Tasks.tsx:283` (cards are `role="button"` divs, Enter/Space
select, an SVG of edges underneath), and each workflow's jobs graph,
`Workflow` in `shell/Delivery.tsx:193` (job cards are not clickable; their
steps are the tooltip), shown by `CIView`, which `shell/Quality.tsx` mounts
and `App.tsx:67` loads lazily. Both put the drawing in an `overflow-auto`
box at scale 1. Tasks is in the main entry; its active view (`tab` state)
resets to "list" whenever the Tasks tab remounts. The dashboard's
`GraphPage.tsx` has a page-local `useZoomPan` (`:61`): React state for zoom
and pan, wheel steps of 0.2 around the top-left (not the pointer), drag
pan, fit to width, bounds 0.25–3 (`:50-52`), nothing persisted.

**File tree.** `FileTree` (`shell/Files.tsx`, mounted by
`shell/RightSidebar.tsx:121`) reads each folder lazily (`Level`, one
`Files.List` per open folder, re-read when `dropped.n` bumps). Rows are
buttons; `selected` is the one open file's path. Every row is already
`draggable`, carrying the composer's path drag (`setPathDrag`,
`composer.ts:141`) for an @-mention; rows and the tree carry
`data-file-drop-target`/`data-drop-dir` so the Wails `files-dropped` event
(OS drops only) knows the folder under the pointer (`Files.tsx:128-160`).
The menu's mutating actions are refused while the root's server is offline
(`MUTATING`, `remoteGuard`, `:62`, `:171`). Bound operations
(`desktop/files_ops.go`): Create, Rename (same folder only, `:101`),
Duplicate, Paste (copy into a folder, "name copy.ext" on a clash, refuses a
folder into itself, `:125`), Trash (this Mac only, `localOnly`, `:136`).
Each routes a server folder through `router.folder` to the host's
`workspace.Files` (`internal/workspace/workspace.go:107-131`), which the
remote client sends over the wire (`remote/files.go`, `wire/methods.go:22-35`)
to the daemon (`daemon/handlers_files.go`, `filesCall`), which runs the
server's `local.Files` under `Admit` confinement. A wire handler's context is
cancelled when the connection closes (`wire/conn.go:703`, `:236`). A daemon
of another orch version is replaced on connect (`wire/hello.go:11`), so a new
method needs no version negotiation. Seam errors are `workspace.Coded`
(`coded.go`), and `TestSeamCodesAreTranslated` requires a `code.<code>`
string for each. Unsaved editor text lives in `editor.ts`'s `drafts` map,
keyed by tab key (`:88`); nothing keeps a Monaco view state (cursor,
scroll) across a remount, and a tab is remounted whenever it is switched
away from (`viewFor`, `App.tsx:570`).

**Panes.** `panes.ts` is `Layout = { panes: Tabs[]; focus: 0 | 1 }`: one
pane or two side by side. App renders `layout.panes` as flex sections whose
widths come from one ratio (`useSplitRatio("orch.split")`,
`useResize.ts:54`, minimum `SPLIT_MIN` 240 px, `:49`), a vertical separator
at that ratio, and — the load-bearing detail — **every terminal drawn once,
outside the panes, in an absolutely positioned box placed over the pane
that holds it** (`App.tsx:828-850`), so moving a terminal moves the box and
its shell never remounts. ⌘\ is a global capture shortcut (`shortcuts.ts:27`)
that toggles split/unsplit (`App.tsx:190`). Tabs are draggable only while
split (`TabBar.tsx:74`, `draggable={!!onDrop}`); a strip accepts a
`TAB_DRAG` from the other strip (`:43-55`). Tabs are not persisted; only
server terminals are reopened on launch (`restoreTabs`, `remoteTabs.ts:22`,
used at `App.tsx:451`, attaching each once its server is connected).
`App.split.test.tsx` covers ⌘\, Close split, one-tab split, and a terminal
keeping its shell across Move to other side and a drag back.

**Budget.** `scripts/chunk-budget.mjs`: the main entry may grow 10 KB gzipped
over `MAIN_BASELINE` (397,732 B, measured before F9). ARCH 006 (F15–F17)
draws on the same allowance.

## Components

### F18 — graph canvas

#### C1 — View math (TS, `src/canvasView.ts`, new, pure) — FR-3, FR-4, FR-6, FR-8, FR-28, NFR-1

The geometry of a pannable, zoomable view, with no DOM: clamp, zoom about a
point, fit, 100 %, pan by keys, bring a rect into view, visibility test of a
saved view, and the wheel classifier with its gesture latch (D4). Owns the
constants (`ZOOM_MAX` 3, `ZOOM_FLOOR` 0.25, button step ×1.2, key pan 48 px,
⇧ ×4). Calls nothing.

#### C2 — Graph canvas (TS, `src/shell/graph/GraphCanvas.tsx`, new; lazy) — FR-1, FR-2, FR-7, FR-9, NFR-1, NFR-4

A viewport (`overflow: hidden`, focusable, `role="group"` named by the
caller) holding one world layer — the caller's SVG and cards at their
`Drawing` coordinates — under a single CSS transform. Pointer drag pans
(D2: the transform is written to the layer's style in a `requestAnimationFrame`,
not through React state); a press that moves less than 4 px is left to the
card as a click. It owns the view state, the activation state of FR-9
(`wheel: "always" | "after-activate"`), and composes C3, C4, C5, C6.

#### C3 — Gestures (TS, `src/shell/graph/useCanvasGestures.ts`, new) — FR-2, FR-3, FR-9, FR-28

The non-passive `wheel` listener (classifies with C1, zooms around the
pointer or pans; ⌘/Ctrl always zoom), WebKit's `gesturestart`/`gesturechange`
when the webview sends them for a pinch (D4), and pointer capture for drag
pan. Reports view changes to C2 through one callback.

#### C4 — Controls and minimap (TS, `src/shell/graph/{CanvasControls,Minimap}.tsx`, new) — FR-4, FR-5, NFR-4

Controls: +, −, Fit, 100 %, the zoom percentage (an `aria-live="polite"`
status, updated when a gesture settles). Minimap: an SVG of the drawing's
cards as rects (tone per node from the caller), memoised per `Drawing`, and
a viewport rect moved imperatively with the view; click centres, drag of the
rect pans; hidden while the whole graph is in view; a hide toggle stored in
localStorage `orch.minimap`.

#### C5 — View memory (TS, `src/graphViews.ts`, new) — FR-6, NFR-8

`load(key)` / `save(key, view)` over one localStorage entry `orch.graphViews`
(D3), written at most once per settled gesture (250 ms after the last
change) and on unmount.

#### C6 — Canvas keys (TS, `src/shell/graph/useCanvasKeys.ts`, new) — FR-8, NFR-4

Arrow keys, `+`/`=`, `-`, `0`, `F` on the focused viewport; `focusin` on a
card brings its rect into view (C1 `reveal`).

#### C7 — Graph views (TS, `src/shell/graph/TaskGraph.tsx` new; `shell/Tasks.tsx`; `shell/Delivery.tsx`) — FR-1, FR-6

`TaskGraph` is today's `Graph` body inside `GraphCanvas`, keyed
`tasks:<projectBase>`, loaded with `lazy()` from Tasks (D5). `Workflow`
draws its jobs inside `GraphCanvas` (fixed height 360 px, `wheel:
"after-activate"`), keyed `ci:<projectBase>:<workflow.file>`. `Tasks` gains
the `project` it already has (`workspace.project`) to build the key; `CIView`
passes its `project`.

### F19 — file tree drag and drop

#### C8 — Transfer seam (Go, `internal/workspace`) — FR-10, FR-11, FR-13, FR-14, FR-15, FR-18, NFR-6, NFR-7

`workspace.Files` gains `Transfer` (Interfaces). Types in `types_files.go`.
Implementations: `local.Files` (`local/files_transfer.go`, new), the remote
client (`remote/files.go`), `remote.unfilled`, and every test fake
implementing `workspace.Files`.

#### C9 — Local transfer (Go, `internal/workspace/local/files_transfer.go`, new) — FR-10, FR-11, FR-13, FR-15, FR-18, NFR-6, NFR-7

One `Admit` of the root for the whole batch. Validation first (D8):
`CleanRel` every item and the destination, the destination is a folder, no
item is the destination or above it (`files.into_itself`), items normalised
(an item inside another selected item is dropped). Then the conflict pass:
for each item whose name exists in the destination and has no resolution,
a `Conflict`; any → return them and do nothing. Then each item, in order:
`skip`; `keep_both` → the first free `copyName` (Paste's, `files_ops.go`);
`replace` → the existing entry to the Trash (`Options.TrashDir`; none →
`files.replace_unsupported` for that item), then as for a free name; move
→ `Root.Rename` (D9), on `EXDEV` a staged copy then removal of the source;
copy → staged copy (Paste's `copyInto` rules: symlinks inside a folder
skipped and listed, a symlink itself refused). The context is checked
between items only.

#### C10 — Transfer over the wire (Go, `internal/workspace/{wire/methods.go,daemon/handlers_files.go,remote/files.go}`) — FR-14, NFR-6

`files.Transfer` method constant; daemon handler through `filesCall`, run
with `context.WithoutCancel(ctx)` so a batch finishes when the Mac's
connection drops (D10); remote client call.

#### C11 — Desktop binding (Go, `desktop/files_ops.go`) — FR-10…FR-15

`Files.Transfer(root, req)`: a server folder → `h.Files().Transfer`; a local
one → `f.localFiles(trashDir()).Transfer` (the same Trash as `Files.Trash`).
Regenerated bindings under `desktop/frontend/bindings/`.

#### C12 — Transfer client (TS, `src/fileTransfer.ts`, new, pure + one runner) — FR-10, FR-11, FR-13, FR-15, FR-18, NFR-6

Pure: `normalize(items)`, `refusal(items, dir)` (into itself, root,
same-folder no-op), `summary(result)` (toast text keys and counts),
`moves(result)` (the `{from, to}` pairs C15 needs), `reconcile(before,
listings)` (D10). Runner: `transfer(root, req, ask)` calls the binding,
calls `ask(conflicts)` (C14) when the result has conflicts, calls again with
the answers, and on a lost connection returns `{pending: req}` for C13 to
reconcile when the server is connected again.

#### C13 — Tree drag, drop and selection (TS, `shell/Files.tsx`, `src/shell/files/{selection,treeDrag}.ts`, new) — FR-10, FR-11, FR-12, FR-13, FR-17, FR-19, NFR-4

`selection.ts`: `{ paths: Set<string>; anchor: string }` and its reducer —
plain click, ⌘-click toggle, ⇧-click range over the visible order (D12),
arrow-key roving. `treeDrag.ts`: the drag's state in a ref (D13), dragover's
target folder (row → its folder, background → root), the ⌥ copy effect,
1 s hover-open, the refusal check (C12) before highlighting. `Files.tsx`
wires both into `Level`/`Dir`/the tree container: `data-tree-row`,
`aria-selected`, `aria-dropeffect` on the hovered folder, `onDragStart`
adding `application/x-orch-files` beside the existing composer path drag,
`onDrop` calling C12. Cut/Copy/Paste: ⌘X/⌘C/⌘V on the tree (not global),
`clip` widened to `{ root; items; cut }`, Cut in the menu, cut rows dimmed.
The offline guard covers drops and Paste as today.

#### C14 — Conflict dialog (TS, `src/shell/files/ConflictDialog.tsx`, new; lazy) — FR-15, NFR-4, NFR-5

One conflict at a time: both names and kinds, Keep both (default focus),
Replace (absent when the root is on a server), Skip, "Apply to all" when
more remain; Escape = skip all remaining. Resolves to
`Record<string, Resolution>`.

#### C15 — Tabs follow (TS, `src/tabs.ts`, `src/panes.ts`, `src/editor.ts`, `shell/FileEditor.tsx`, `App.tsx`) — FR-16

`retargetTab(t, root, moves)` → the same tab with its new path (file and
diff tabs under a moved item); `panes.rekey(l, fn)` maps tabs whose key may
change and fixes `active`; `editor.moveDraft(fromKey, toKey)`; FileEditor
saves Monaco's view state on unmount into a per-key map and restores it on
mount, and that map moves with `moveViewState`. A Replace's victim: its tab
keeps its key and shows the existing "file is gone" state. FileTree gets
`onMoved(moves)` from RightSidebar from App.

### F20 — split panes

#### C16 — Pane tree (TS, `src/panes.ts`, rewritten, pure) — FR-20, FR-21, FR-22, FR-25, FR-26, FR-27

The tree of D15 and every operation on it: open, close, replace, activate,
focus, `splitAt(leaf, edge, tabKey)`, `split` (⌘\), `closeSplit(leaf)`,
`moveToNext`, `cycle`, `mapTabs`, `rekey`, `readingOrder`, `neighbour(leaf,
dir)`, `prune` (empty leaves collapse; one-child splits and same-direction
nesting flatten). A tab still lives in exactly one leaf.

#### C17 — Pane geometry (TS, `src/paneGeometry.ts`, new, pure) — FR-20, FR-21, FR-23, NFR-1

`rects(tree)` → each leaf's rect in fractions of the middle; `dividers(tree)`
→ each divider's position, orientation and the two siblings it separates;
`minSize(node, axis)`; `resize(tree, divider, px, box)` clamped so no leaf
falls under `SPLIT_MIN` (240 px) on either axis; `zoneAt(rect, point)` → `"left" |
"right" | "top" | "bottom" | "center"` (edge band: 25 % of the side, at most
120 px; the strip's height is always `center`); `canSplit(leaf, edge, box)`.

#### C18 — Middle renderer (TS, `App.tsx`, `src/shell/panes/{PaneDividers,PaneDropLayer}.tsx`, new) — FR-20…FR-23, FR-26, FR-27, NFR-4

App positions every leaf's `<section>` absolutely from C17's rects, and the
terminal boxes over them from the same rects (D16). `PaneDividers` draws one
`role="separator"` per divider (pointer and keys, `aria-valuenow`).
`PaneDropLayer` is mounted over the whole middle only while a tab is being
dragged (D17); it hit-tests the rects, draws the preview (a translucent half
or whole pane with an outline), and on drop calls `splitAt` or a move.
TabBar: every tab draggable; `onDragStart(key)`/`onDragEnd` up to App; the
menu gains Split right, Split down, Move to next pane.

#### C19 — Layout memory (TS, `src/paneLayoutStore.ts`, new) — FR-24, NFR-8

Saves the shape (D18) to localStorage `orch.layout` on every layout change
(debounced 500 ms), loads it on launch, migrates `orch.split`, and holds the
"pending" leaves until their server terminals attach or cannot.

#### C20 — Pane keys (TS, `src/shortcuts.ts`, `App.tsx`) — FR-25, FR-26, NFR-4

New global shortcuts (capture phase, so they work in Monaco and xterm):
`focusPane` ⌘1–⌘9, `focusNeighbour` ⌃⌘←/→/↑/↓. ⌘\ keeps its id
(`splitEditor`) with the new meaning (D19). Pane names for assistive
technology (D20).

### Shared

#### C21 — Words (`src/i18n/parts/canvas.ts` new; `parts/files.ts`, `parts/shell.ts`) — NFR-5

Every new string in en/es/pt, including `code.files.*` for the seam's codes.
`canvas.ts` is registered in `i18n/{en,es,pt}.ts`.

## Data model

No database, no `desktop.json` field. Three localStorage entries, all on this
Mac, all read defensively (NFR-8: missing, older or unparsable → default):

| Key | Shape | Writer | Default |
| --- | --- | --- | --- |
| `orch.graphViews` | `{ v: 1, views: { [key]: { z: number; cx: number; cy: number; t: number } } }`, at most 200 entries, least recently used dropped | C5 | absent → Fit |
| `orch.minimap` | `"off"` or absent | C4 | shown |
| `orch.layout` | `{ v: 1, root: Shape }` (Interfaces) | C19 | one pane |

`orch.split` (a number in (0, 1)) is read once by C19 and removed (D18).
`cx, cy` is the world point at the viewport's centre, so a resized window
keeps what was in the middle; `t` is the last use, for the LRU.

## Interfaces

### C1 — `src/canvasView.ts`

```ts
export type View = { z: number; x: number; y: number };            // screen = world * z + (x, y)
export type Size = { w: number; h: number };
export type Rect = { x: number; y: number; w: number; h: number };
export const ZOOM_MAX = 3, ZOOM_FLOOR = 0.25, ZOOM_STEP = 1.2;
export function fitView(world: Size, port: Size, pad?: number): View; // both axes, centred
export function minZoom(world: Size, port: Size): number;           // min(ZOOM_FLOOR, fitView(...).z)
export function zoomAt(v: View, factor: number, at: { x: number; y: number }, bounds: { min: number; max: number }): View;
export function actualSize(v: View, port: Size): View;              // z = 1 about the viewport centre
export function panBy(v: View, dx: number, dy: number): View;
export function reveal(v: View, r: Rect, port: Size, margin?: number): View; // smallest pan showing r
export function toSaved(v: View, port: Size): { z: number; cx: number; cy: number };
export function fromSaved(s: { z: number; cx: number; cy: number }, port: Size): View;
export function anyVisible(v: View, port: Size, rects: Iterable<Rect>): boolean; // FR-6 fallback
export type WheelInput = Pick<WheelEvent, "deltaX" | "deltaY" | "deltaMode" | "ctrlKey" | "metaKey"> & { timeStamp: number };
export type WheelKind = "zoom" | "pan";
export type Latch = { kind: WheelKind; until: number } | null;
/** ctrl/meta → zoom; deltaMode ≠ 0 → zoom; within a latch → its kind;
 *  deltaX ≠ 0, a fractional delta or |deltaY| < 4 → pan; else zoom.
 *  The latch lasts 180 ms after each event (momentum). */
export function classifyWheel(e: WheelInput, latch: Latch): { kind: WheelKind; latch: Latch };
export function wheelZoomFactor(e: WheelInput): number;             // exp(-deltaY * 0.0025), pinch and wheel alike
```

### C2 — `GraphCanvas`

```ts
export type CanvasNode = { id: string; rect: Rect; tone: string };  // tone: a CSS colour for the minimap
export function GraphCanvas(props: {
  drawing: { width: number; height: number };
  nodes: CanvasNode[];               // the minimap and FR-6's visibility test
  viewKey: string;                   // C5 key; "" = not remembered
  label: string;                     // accessible name of the viewport
  wheel?: "always" | "after-activate"; // FR-9, default "always"
  height?: number;                   // fixed height (CI); default fills the parent
  children: ReactNode;               // the SVG and the cards, in world coordinates
}): JSX.Element;
```

Cards stay the caller's; a click on a card reaches it unless the press moved
4 px or more (C2 cancels that click in the capture phase).

### C5 — `src/graphViews.ts`

```ts
export type SavedView = { z: number; cx: number; cy: number };
export const taskGraphKey = (projectBase: string) => `tasks:${projectBase}`;
export const ciGraphKey = (projectBase: string, workflowFile: string) => `ci:${projectBase}:${workflowFile}`;
export function loadView(key: string, store?: Storage): SavedView | null;
export function saveView(key: string, v: SavedView, store?: Storage): void; // LRU 200, never throws
export function minimapHidden(store?: Storage): boolean;
export function setMinimapHidden(hidden: boolean, store?: Storage): void;
```

### C8 — Go seam (`internal/workspace/types_files.go`, `workspace.go`)

```go
// Files gains:
//   Transfer moves (or, with Copy, copies) Items into Dir of root.
Transfer(ctx context.Context, root string, req TransferRequest) (TransferResult, error)

type Resolution string // "keep_both" | "replace" | "skip"

type TransferRequest struct {
	Items   []string              `json:"items"`             // rel paths, at least one
	Dir     string                `json:"dir"`               // destination folder, "" = the root
	Copy    bool                  `json:"copy"`
	Resolve map[string]Resolution `json:"resolve,omitempty"` // by item rel path
}

type TransferResult struct {
	// Conflicts non-empty means nothing was done: ask, then call again with Resolve.
	Conflicts []TransferConflict `json:"conflicts,omitempty"`
	Items     []TransferItem     `json:"items,omitempty"` // one per normalised item, in order
}

type TransferConflict struct {
	Item        string `json:"item"`        // the dropped item's rel path
	Existing    string `json:"existing"`    // the destination entry's rel path
	ItemDir     bool   `json:"itemDir"`
	ExistingDir bool   `json:"existingDir"`
}

type TransferItem struct {
	From     string            `json:"from"`
	To       string            `json:"to,omitempty"`      // set when moved or copied
	Status   string            `json:"status"`            // "moved" | "copied" | "skipped" | "failed"
	Replaced bool              `json:"replaced,omitempty"` // an existing entry went to the Trash
	Skipped  []string          `json:"skipped,omitempty"`  // symlinks left out of a copied folder
	Code     string            `json:"code,omitempty"`     // failed: CodeOf the cause
	Params   map[string]string `json:"params,omitempty"`
	Error    string            `json:"error,omitempty"`    // failed: the English sentence
}
```

Whole-call errors (nothing done, a `*Coded`): `files.into_itself {name}`,
`files.not_a_folder {path}` (destination), `files.no_items`, plus what
`Admit`/`CleanRel` already return. Per-item failure codes:
`files.replace_unsupported`, `files.symlink_not_copied {path}`,
`files.vanished {path}` (the item disappeared between the preflight and its
turn), and OS errors as text. An item that is already in `Dir` is
`skipped` with code `files.same_folder` (the client never sends one; the
server does not trust that). A replaced folder is replaced whole.

### C10 — wire

`wire.MethodFilesTransfer = "files.Transfer" // {root, req} → TransferResult`;
params `{ "root": string, "req": TransferRequest }`.

### C11 — binding

```go
func (f *Files) Transfer(root string, req workspace.TransferRequest) (workspace.TransferResult, error)
```

### C12 — `src/fileTransfer.ts`

```ts
export type Resolution = "keep_both" | "replace" | "skip";
export type Move = { from: string; to: string };
export function normalize(items: string[]): string[];                       // drop descendants of selected folders, dedupe
export function refusal(items: string[], dir: string): "into_itself" | "root" | "same_folder" | null; // same_folder: every item already in dir
export function moves(r: TransferResult): Move[];                           // status "moved" only
export function summary(r: TransferResult, copy: boolean): { level: "success" | "warning"; key: MessageKey; params: Record<string, string | number> };
export function reconcile(req: TransferRequest, listings: Record<string, string[]>): { at: "old" | "new" | "unknown"; item: string }[];
export function transfer(
  root: string,
  req: TransferRequest,
  ask: (c: TransferConflict[], remote: boolean) => Promise<Record<string, Resolution>>,
  remote: boolean,
): Promise<{ result: TransferResult } | { pending: TransferRequest }>;
```

Drag payload: MIME `application/x-orch-files`, value
`JSON.stringify({ root, items })`; the existing composer path drag of the
row under the pointer is set beside it (FR-19).

### C15 — tabs follow

```ts
// tabs.ts
export function retargetTab(t: Tab, root: string, moves: Move[]): Tab;      // same object when untouched
// panes.ts (kept by the F20 rewrite)
export function rekey(l: Layout, fn: (t: Tab) => Tab): Layout;              // keys may change; active follows
// editor.ts
export function moveDraft(fromKey: string, toKey: string): void;
export function moveViewState(fromKey: string, toKey: string): void;
// FileTree / RightSidebar
onMoved?: (root: string, moves: Move[]) => void;
```

### C16 — `src/panes.ts`

```ts
export type Axis = "row" | "column";                 // row: side by side; column: stacked
export type Edge = "left" | "right" | "top" | "bottom";
export type Leaf = { kind: "leaf"; id: string; tabs: Tab[]; active: string };
export type Split = { kind: "split"; id: string; axis: Axis; sizes: number[]; children: Node[] }; // sizes sum to 1, ≥ 2 children
export type Node = Leaf | Split;
export type Layout = { root: Node; focus: string; next: number }; // focus: a leaf id; next: id counter ("p<n>")
export const EMPTY: Layout;                           // one empty leaf "p0"
export function leaves(l: Layout): Leaf[];            // reading order: top to bottom, left to right
export const focusedPane: (l: Layout) => Leaf;
export const allTabs: (l: Layout) => Tab[];
export function paneOf(l: Layout, key: string): string | null;              // leaf id
export function open(l: Layout, t: Tab): Layout;
export function close(l: Layout, key: string): Layout;                      // prunes
export function replace(l: Layout, key: string, t: Tab): Layout;
export function activate(l: Layout, leaf: string, key: string): Layout;
export function focusPane(l: Layout, leaf: string): Layout;
export function splitAt(l: Layout, leaf: string, edge: Edge, key: string, blank: Tab): Layout; // key moves to a new leaf on edge
export function moveInto(l: Layout, leaf: string, key: string): Layout;     // centre drop
export function split(l: Layout, blank: Tab): Layout;                       // ⌘\: splitAt(focus, "right", active)
export function closeSplit(l: Layout, leaf: string): Layout;                // tabs join the neighbour (D19)
export function moveToNext(l: Layout, key: string, blank: Tab): Layout;     // one leaf: split right
export function neighbour(l: Layout, leaf: string, edge: Edge, rects: Record<string, Rect>): string | null;
export function cycle(l: Layout, dir: 1 | -1): Layout;
export function mapTabs(l: Layout, fn: (t: Tab) => Tab): Layout;            // key unchanged
export function rekey(l: Layout, fn: (t: Tab) => Tab): Layout;
export function setSizes(l: Layout, split: string, sizes: number[]): Layout;
```

Splitting a leaf toward an edge whose axis equals its parent's inserts a
sibling beside it and makes that split's children equal (D15); otherwise the leaf becomes a
new split of two. Closing a leaf gives its share to the previous sibling
(the next when it is first); a split left with one child is replaced by it;
a split nested in one of the same axis is merged into it.

### C17 — `src/paneGeometry.ts`

```ts
export type Rect = { x: number; y: number; w: number; h: number };          // fractions of the middle
export type Divider = { split: string; index: number; axis: Axis; at: number; from: number; to: number }; // between children index and index+1
export function rects(root: Node): Record<string, Rect>;
export function dividers(root: Node): Divider[];
export function resize(l: Layout, d: Divider, toFraction: number, box: { w: number; h: number }): Layout;
export type Zone = Edge | "center";
export function zoneAt(r: Rect, p: { x: number; y: number }, box: { w: number; h: number }, stripPx: number): Zone;
export function canSplit(r: Rect, edge: Edge, box: { w: number; h: number }, min?: number): boolean;
export const SPLIT_MIN = 240;
```

### C19 — `orch.layout`

```ts
type Shape = { leaf: string[] } | { axis: Axis; sizes: number[]; children: Shape[] }; // leaf: its server terminals' `remote` ids ("<server>:<session>")
export function saveShape(l: Layout, store?: Storage): void;
export function loadShape(restorable: Set<string>, store?: Storage): { layout: Layout; pending: Record<string, string[]> }; // leaves with no restorable key pruned
export function placeRestored(l: Layout, pending: Record<string, string[]>, t: Tab): { layout: Layout; pending: Record<string, string[]> };
export function giveUp(l: Layout, pending: Record<string, string[]>, keys: string[]): { layout: Layout; pending: Record<string, string[]> }; // their server went offline/failed or was removed
```

`restorable` is the set of `id`s (`"<server>:<session>"`) that
`restoreTabs(savedRemote, servers)` yields. A restored terminal tab gets a
fresh tab id (`crypto.randomUUID()`) and keeps the session in its `remote`
field (`App.tsx:454`), so the shape stores `remote`, never the tab key. App's
existing restore effect (`App.tsx:449-457`) routes each opened terminal
through `placeRestored` instead of `open`.

### C20 — shortcuts

`GlobalShortcut` gains `"focusPane1"…"focusPane9"` and `"focusLeft" |
"focusRight" | "focusUp" | "focusDown"`: ⌘<digit> without other modifiers;
⌃⌘ + arrow. Checked before the existing `ctrlKey` branch of
`globalShortcut` (`shortcuts.ts:29`).

### Seams fixed by the specs (v0.3)

So that each package after a skeleton owns its own files, the skeletons
create these seams; nothing here changes a decision.

- **F18 — `CanvasApi`** (`src/shell/graph/canvasApi.ts`): the object
  `GraphCanvas` builds and passes to `useCanvasGestures`, `useCanvasKeys`,
  `useViewMemory` (new, `src/shell/graph/useViewMemory.ts`, C5's hook),
  `CanvasControls` and `Minimap`: `viewport`, `port()`, `world`, `nodes`,
  `view()`, `setView(v, { settle })`, `onSettle`, `bounds()`, `wheel`,
  `active()`, `setActive()`. The minimap's preference moves from
  `graphViews.ts` to `src/shell/graph/minimapPref.ts`. Cards carry
  `data-canvas-node="<id>"`.
- **F19 — report and dialog seams**: `reportTransfer(root, outcome, copy,
  deps): (() => Promise<void>) | undefined` in `src/fileTransferReport.ts`
  (a pending outcome returns a `resume` that FileTree runs when its server
  is connected again), and `askConflicts(conflicts, remote)` exported by
  `src/shell/files/ConflictDialog.tsx`, which lazily loads
  `ConflictDialogView.tsx`. F19.1's interim "not implemented" path is a
  plain error, not a `Coded`.
- **F20 — `paneTree.ts`**: C16 is written in `src/paneTree.ts`;
  `src/panes.ts` re-exports it under today's names, so the rewrite lands
  as a pure module first (F20.1.T1) and the window switches in F20.1.T2.
  C19's surface for App is `initialLayout(store?)` and
  `useLayoutMemory(layout, setLayout, { savedRemote, servers }) → {
  pending: Record<leafId, serverName>; place(l, tab) }`; `saveShape`,
  `loadShape`, `placeRestored` and `giveUp` are its internals. The new
  shortcut ids are dispatched by App to `focusTarget(l, which, rects)` in
  `src/paneFocus.ts`.

## Decisions

- **D1 — The canvas is the desktop's; the dashboard is untouched.** Chosen:
  `canvasView.ts` and `shell/graph/` in `desktop/frontend`, used by both
  desktop graphs. Rejected: a hook shared with `GraphPage.tsx` under
  `web/src/lib` (as `graphLayout` is), because the PRD leaves the dashboard's
  behaviour unchanged (its zoom anchors at the top-left and steps by 0.2; a
  shared hook would change both), and a module only one side uses is dead
  code on the other. C1 has no imports, so moving it to `web/src/lib` later
  is mechanical.
- **D2 — DOM cards under one transform, moved outside React.** Chosen: the
  cards stay React elements at layout coordinates; pan and zoom write
  `transform: translate() scale()` to one layer's style in a
  `requestAnimationFrame`, and React state (the zoom label, the saved view)
  updates when a gesture settles. `will-change: transform` only while a
  gesture runs, so text is re-rasterised sharp at rest. Rejected: React state
  per frame (re-renders 500 cards per frame, NFR-1); drawing the cards in a
  `<canvas>` or as SVG text (loses the focusable cards of FR-8 and duplicates
  their styling).
- **D3 — Views in one capped localStorage entry.** Chosen:
  `orch.graphViews`, LRU 200, saved per settled gesture. Rejected:
  `desktop.json` (`Prefs` is saved whole through Go; a view is
  per-machine UI state like `orch.split`); one key per view (unbounded growth
  as projects and workflows come and go).
- **D4 — A wheel heuristic with a latch; ⌘/Ctrl always zoom.** Chosen:
  `classifyWheel` (Interfaces). WebKit gives a two-finger swipe and a mouse
  wheel the same `wheel` event; a pinch arrives as `wheel` with `ctrlKey`,
  and WebKit may also fire its `gesturechange` (scale) events, which C3 uses
  when present and `preventDefault`s so the page never zooms. A mouse wheel
  on macOS has `deltaMode` 0 too, so the integer-and-large rule decides; a
  latch keeps a swipe's momentum from turning into zoom mid-gesture. The
  failure mode is the PRD's: a misread mouse wheel pans vertically; ⌘+wheel
  zooms. Rejected: every wheel zooms (the maintainer decided swipe pans);
  a setting "my device is a mouse" (asks the operator to configure what a
  latch handles).
- **D5 — The canvas loads lazily.** Chosen: `TaskGraph` is a `lazy()` chunk
  from Tasks, and the CI graphs are already inside the lazy Quality chunk;
  Vite emits the canvas once, shared by both. The main entry gains only the
  `lazy()` stub. Rejected: canvas in the main entry (C1–C6 are several KB
  gzipped of the 10 KB that F15–F20 share).
- **D6 — A CI graph takes the wheel only once activated.** Chosen: FR-9's
  click/focus activation, cleared on `pointerleave` or `focusout`; pinch and
  ⌘/Ctrl+wheel always act. Rejected: CI graphs always take the wheel (a page
  of stacked graphs becomes a scroll trap).
- **D7 — One batch operation for move and copy.** Chosen: `Files.Transfer`
  (Interfaces), one call per drop or paste, over the wire as one method.
  Rejected: a `Move(rel, dir)` per item from the page (N round trips to a
  server, no whole-batch preflight, outcomes spread over N errors);
  widening `Rename` to take a path (changes an existing binding's and wire
  method's meaning).
- **D8 — Conflicts are a preflight: ask before anything moves.** Chosen: a
  call with an unresolved conflict does nothing and returns all conflicts;
  the page asks, then calls again with `Resolve`. A conflict that appears
  between the two calls comes back the same way. Rejected: doing the free
  items first and asking about the rest (the tree is half-moved while a
  dialog is open, and Cancel has a different meaning per item); a
  server-to-client prompt mid-call (the wire has none, and a dropped
  connection would leave the daemon waiting).
- **D9 — Each item is atomic; the source goes last.** Chosen: a move is
  `Root.Rename` (atomic within a filesystem). On `EXDEV` (a mount inside the
  folder) and for every copy, the item is copied under a staging name
  `.<name>.orch-partial-<8 hex>` in the destination, renamed to its final
  name, and only then (move) the source removed; a failure or cancellation
  removes the staging entry. Replace sends the existing entry to the Trash
  before the rename, so a rename that then fails leaves both recoverable.
  Rejected: `os.Rename` without staging for copies (a half-copied folder
  under its final name, NFR-6); removing the existing entry instead of
  trashing it (data loss on a mistaken Replace).
- **D10 — A server batch outlives the connection; the page reconciles.**
  Chosen: the daemon runs `files.Transfer` with `context.WithoutCancel`, so
  a dropped connection never stops a batch mid-way; the page, which got a
  connection error instead of a result, keeps the request, and when the
  server is connected again lists the source folders and the destination and
  reports each item as at its old or new place (`reconcile`), then refreshes
  the tree (FR-18, NFR-6). Rejected: cancelling with the connection, as other
  handlers do (stops between items, which is safe, but leaves a copy's
  staging to clean and the operator with a half-done drop for no reason);
  a result journal on the daemon keyed by batch id (state and garbage
  collection for what two listings answer).
- **D11 — Plain filesystem moves.** Chosen per PRD: `Rename`, never `git
  mv`. Rejected: `git mv` (stages the change; fails outside a repository).
- **D12 — The visible order is the DOM order.** Chosen: ⇧-click ranges and
  arrow keys walk `[data-tree-row]` elements of the tree in document order.
  Rejected: a flattened tree model in state (rewrites the lazily read
  `Level`/`Dir` structure for an order the DOM already has).
- **D13 — The drag's items are held in a ref, the MIME is for the drop.**
  Chosen: `dragstart` stores `{ root, items }` in the tree's ref (dragover
  cannot read `dataTransfer` data, only its types) and sets
  `application/x-orch-files` for the drop, plus the composer's path drag.
  `dropEffect` is `copy` while `altKey`, else `move`. Rejected: reading the
  payload on dragover (browsers hide it until drop).
- **D14 — Tabs follow by re-keying.** Chosen: file and diff tabs, their
  drafts and their editor view state take the new key (C15). Rejected:
  closing and reopening the moved files' tabs (loses unsaved edits and the
  tab's place).
- **D15 — An n-ary split tree.** Chosen: `Split` nodes with any number of
  children and fractional sizes, flattened when an axis repeats (C16).
  ⌘\ twice gives three equal-width panes side by side, as in VS Code.
  Rejected: a binary tree (⌘\ twice gives 50/25/25 and nested dividers that
  move together); a fixed grid (cannot express "this pane split down").
- **D16 — Geometry first: everything is placed from `rects()`.** Chosen:
  panes, dividers, the drop layer and the terminal boxes are absolutely
  positioned from C17's fractions. This keeps today's design of terminals
  drawn once outside the panes (`App.tsx:828-850`), so a terminal never
  remounts whatever the tree does (FR-27). Rejected: nested flex containers
  (a terminal would either be inside a pane's DOM and remount on every tree
  change, or need its pane measured from the DOM each frame).
- **D17 — One drop layer during a tab drag.** Chosen: App knows the dragged
  tab from TabBar's `onDragStart` and mounts `PaneDropLayer` over the middle
  until `dragend`; it receives every `dragover`, hit-tests the rects and
  draws the preview. TabBar's strip `onDrop` stays as the centre drop.
  Rejected: drop handlers on each pane (an xterm, a Monaco editor or a
  browser tab's frame under the pointer swallows or never sees the drag
  events).
- **D18 — The shape is saved, with the server terminals in it.** Chosen:
  `orch.layout` keeps the split tree, its sizes, and per leaf the `remote`
  ids of the server terminals it held (PRD FR-24). On launch the shape is rebuilt
  with only the leaves that hold a terminal `restoreTabs` will reopen; those
  leaves are *pending* — kept while empty — until their terminals attach
  (`placeRestored`) or their server is removed, goes offline or fails
  (`giveUp`); then the usual prune applies. A pending leaf shows the empty
  middle with "Waiting for <server>" until the server connects (its terminal
  fills it) or fails — offline, failed or removed — and then closes: the
  one accepted exception to FR-22 *(maintainer, 2026-12-18)*. `orch.split` is read once: when there
  is no `orch.layout`, its ratio becomes the sizes of the first split made
  from one pane, then the key is removed. Rejected: saving every tab
  (the maintainer made it a non-goal); dropping `orch.split` silently (the
  operator's chosen ratio is the one thing today's layout remembers).
- **D19 — ⌘\ always splits; Close split belongs to each pane.** Chosen: ⌘\
  (and the strip's split button, now on every pane) splits the focused pane
  to the right with its active tab; every pane's strip shows Close split
  when there are two panes or more, and it moves that pane's tabs into the
  neighbour it would give its space to (D15's rule) and closes it. "Move to
  other side" becomes "Move to next pane" (reading order, wrapping; one pane
  → split right). With two panes all three behave as today. Rejected: ⌘\
  keeps toggling (a toggle has no meaning with three panes; VS Code does
  not toggle either).
- **D20 — Focus keys and pane names.** Chosen: ⌘1–⌘9 (unbound in the window
  today) and ⌃⌘ + arrows, both in the global capture table so Monaco and
  xterm do not take them. Pane names: one pane "Tabs", two side by side
  "Left pane"/"Right pane", two stacked "Top pane"/"Bottom pane", three or
  more "Pane n of N" — the first three keep today's names and the existing
  tests. Rejected: ⌥⌘ + arrows (Monaco's add-cursor-above/below); ⌘K chords
  (⌘K is the window's search).
- **D21 — What is lazy.** Chosen: the canvas (D5) and the conflict dialog
  (C14) load lazily; the pane tree, geometry, drop layer, dividers, the
  tree's selection and drag, and the transfer client are in the main entry,
  because the middle and the file tree are on screen at launch. Each PR
  states its main-entry delta. The limit in `scripts/chunk-budget.mjs`
  stays *(maintainer, 2026-12-18)*: a task that goes over moves code to a
  lazy chunk first; the limit is raised only in a PR that says why; every
  task touching the main entry has the chunk-budget check in its
  acceptance. Rejected: lazy drop layer (its first drag
  would wait on a network-less but visible chunk load mid-gesture).
- **D22 — No new dependency.** Chosen: plain DOM/SVG and the HTML5 drag
  events the tree and the strips already use. Rejected: a pan-zoom library,
  a split-layout library, a drag-and-drop toolkit — each would replace a few
  hundred lines of pure, tested code and cost bundle the budget does not
  have (NFR-2, NFR-3).

### Assumptions (no alternative worth a decision)

- The 4 px click threshold, 180 ms latch, 0.0025 zoom factor per delta unit,
  25 % / 120 px edge band and 500 ms layout save debounce are starting
  values; tests pin behaviour, not the numbers, except the latch and the
  classifier table.
- Wails' native `files-dropped` only fires for OS drops carrying files; an
  in-page drag carries none. F19.1's test asserts a tree-to-tree drop does
  not call `Files.Import`.
- Job cards stay unclickable (FR-1 keeps "current click behaviour").

## Risks

- **The wheel heuristic misreads a device** (a high-resolution mouse sending
  small fractional deltas pans instead of zooming). *Mitigation:* the PRD's
  fallback (⌘+wheel, buttons, keys); `classifyWheel` is a pure table-tested
  function, so a reported device becomes one test row and a threshold change.
- **Pinch on WKWebView** may send `gesturechange` without a `ctrlKey` wheel,
  or both. *Mitigation:* C3 handles both and de-duplicates within a gesture;
  F18.2 includes a manual check on the real window (docs/UI-CHECKS.md).
- **500 DOM cards under a scaled layer** may stutter on zoom.
  *Mitigation:* D2 (no React per frame, `will-change` only while moving);
  NFR-1's trace is part of F18.2's acceptance; the fallback within D2 is to
  hide card text below 40 % zoom.
- **The shared 10 KB allowance runs out** (F15–F17 and F19–F20 all add to the
  main entry). *Mitigation:* D5/D21; each PR states its delta; if the sum
  passes the budget, the baseline moves in a PR that says why, as
  `chunk-budget.mjs` prescribes.
- **Rewriting `panes.ts` touches most of App's middle.** *Mitigation:* F20.1
  keeps every exported name App uses today (`open`, `close`, `replace`,
  `activate`, `focusPane`, `cycle`, `mapTabs`, `focusedPane`, `allTabs`,
  `paneOf`) with leaf ids instead of sides, and `App.split.test.tsx` passes
  before anything new is added.
- **A daemon batch outliving the connection** could surprise an operator who
  reconnects and drops again before the first batch ends. *Mitigation:* the
  second batch's preflight sees the first's results (conflicts or a vanished
  source) and reports them; batches on one root are serialised by a
  per-root mutex in `local.Files.Transfer`, which the daemon runs.
- **`EXDEV` handling is new code on a data path.** *Mitigation:* F19.2 tests
  it with an injected rename that returns `EXDEV`, and kills the copy midway
  to prove the source and no final-named partial (NFR-6).

## Requirement coverage

| Requirement | Component(s) |
| --- | --- |
| FR-1 | C2, C7 |
| FR-2 | C2, C3 |
| FR-3 | C1, C3 |
| FR-4 | C1, C4 |
| FR-5 | C4 |
| FR-6 | C1, C5, C7 |
| FR-7 | C2 (the view is state of its own, never derived from the drawing) |
| FR-8 | C1, C6 |
| FR-9 | C2, C3, C7 (D6) |
| FR-10 | C9, C11, C12, C13 |
| FR-11 | C9, C12, C13 |
| FR-12 | C12, C13 |
| FR-13 | C9, C12, C13 |
| FR-14 | C8, C10, C11 |
| FR-15 | C9, C12, C14 |
| FR-16 | C15 |
| FR-17 | C13 |
| FR-18 | C9, C12 |
| FR-19 | C13 |
| FR-20 | C16, C17, C18 |
| FR-21 | C16, C17 |
| FR-22 | C16, C19 |
| FR-23 | C17, C18 |
| FR-24 | C19 |
| FR-25 | C16, C18, C20 |
| FR-26 | C16, C20 |
| FR-27 | C16, C18 (D16) |
| FR-28 | C1, C3 |
| NFR-1 | C2, C3 (D2), C17 |
| NFR-2 | D22 |
| NFR-3 | D5, D21 |
| NFR-4 | C2, C4, C6, C13, C14, C18, C20 |
| NFR-5 | C21 |
| NFR-6 | C9, C10, C12 (D9, D10) |
| NFR-7 | C9 (one `Admit`, `CleanRel`, symlinks moved as links, never followed) |
| NFR-8 | C5, C19 |
| NFR-9 | every package (*Testing strategy*) |

## Work breakdown

Phases continue after F17 (F12–F14 are planned on another branch, F15–F17
are ARCH 006's). Each is one PRD milestone; within a phase, packages after
the skeleton own disjoint files and run in parallel.

### F18 — Graph canvas (M1: FR-1..FR-9, FR-28)

- **F18.1 — skeleton**: every module the later packages fill, created as
  a stub and re-exported where *Interfaces* names one module (as
  `canvasView.ts` re-exports `canvasView.{zoom,saved,reveal}.ts`); C1 with `fitView`, `panBy`, `toSaved`/`fromSaved`
  and their tests; `GraphCanvas` with drag pan, the transform layer, Fit on
  first show, and stub imports of `useCanvasGestures`, `CanvasControls`,
  `Minimap`, `useCanvasKeys`, `graphViews` (each a no-op); `TaskGraph` lazy
  from Tasks; `Workflow` inside `GraphCanvas`; `i18n/parts/canvas.ts`
  registered. A test crosses the path: a project's graph mounts in the
  canvas, a drag of the background moves the layer's transform, a click on a
  card still selects it. Files/dirs: `desktop/frontend/src/canvasView.ts`,
  `desktop/frontend/src/canvasView.{zoom,saved,reveal}.ts` (stubs),
  `desktop/frontend/src/canvasView.test.ts`,
  `desktop/frontend/src/shell/graph/` (all files, stubs included),
  `desktop/frontend/src/graphViews.ts`, `desktop/frontend/src/shell/Tasks.tsx`,
  `desktop/frontend/src/shell/Delivery.tsx`,
  `desktop/frontend/src/i18n/parts/canvas.ts`,
  `desktop/frontend/src/i18n/{en,es,pt}.ts`.
- **F18.2 — zoom, wheel and controls**: `zoomAt`, `minZoom`, `actualSize`,
  `classifyWheel` (table test of D4), `wheelZoomFactor`; `useCanvasGestures`
  (wheel, pinch, latch, FR-9 activation); `CanvasControls`; the NFR-1 trace
  and the manual pinch check. Files/dirs:
  `desktop/frontend/src/canvasView.zoom.ts` (re-exported by `canvasView.ts`,
  created in F18.1), `desktop/frontend/src/canvasView.zoom.test.ts`,
  `desktop/frontend/src/shell/graph/useCanvasGestures.ts`,
  `desktop/frontend/src/shell/graph/CanvasControls.tsx`,
  `desktop/frontend/src/shell/graph/gestures.test.tsx`. Depends on: F18.1.
- **F18.3 — minimap**: `Minimap` (nodes, viewport rect, click, drag, auto
  hide, toggle). Files/dirs: `desktop/frontend/src/shell/graph/Minimap.tsx`,
  `desktop/frontend/src/shell/graph/Minimap.test.tsx`. Depends on: F18.1.
- **F18.4 — view memory**: `graphViews.ts` (LRU, defensive read), restore
  with `anyVisible` fallback, save on settle and unmount; the FR-6 test
  across projects, workflows and a remount. Files/dirs:
  `desktop/frontend/src/graphViews.ts`, `desktop/frontend/src/graphViews.test.ts`,
  `desktop/frontend/src/canvasView.saved.ts` (`anyVisible`),
  `desktop/frontend/src/shell/graph/memory.test.tsx`. Depends on: F18.1.
- **F18.5 — keyboard and docs**: `useCanvasKeys`, `reveal`, accessible names
  and the zoom live region; README entry for the canvas. Files/dirs:
  `desktop/frontend/src/shell/graph/useCanvasKeys.ts`,
  `desktop/frontend/src/canvasView.reveal.ts`,
  `desktop/frontend/src/shell/graph/keys.test.tsx`, `desktop/README.md`.
  Depends on: F18.1.

### F19 — File tree drag and drop (M2: FR-10..FR-19)

- **F19.1 — skeleton**: C8's types and the `Transfer` method on the seam,
  `local.Files.Transfer` moving one item with no conflict handling (others
  return `files.not_implemented`), `unfilled` and every test fake;
  `files.Transfer` on the wire, daemon (with `WithoutCancel`) and remote
  client; the desktop binding and regenerated bindings; `fileTransfer.ts`
  with `normalize`, `refusal`, `transfer` (no `ask` yet) and a stub
  `fileTransferReport.ts` it re-exports; Files.tsx: drag a
  row onto a folder → `transfer` → refresh both folders; `onMoved` wired
  from FileTree through RightSidebar to App (a no-op there); the new
  `code.files.*` strings. Tests crossing the path: Go — a local move and the
  same move through the daemon's test host (`files_remote_test.go`); TS — a
  row dropped on a folder calls the binding and re-lists; a tree-to-tree drop
  never calls `Files.Import`. Files/dirs: `internal/workspace/types_files.go`,
  `internal/workspace/workspace.go`, `internal/workspace/local/files_transfer.go`,
  `internal/workspace/local/files_test.go`, `internal/workspace/remote/files.go`,
  `internal/workspace/remote/unfilled.go`, `internal/workspace/wire/methods.go`,
  `internal/workspace/daemon/handlers_files.go`,
  `internal/workspace/daemon/files_remote_test.go`, `desktop/files_ops.go`,
  `desktop/files_test.go`, `desktop/frontend/bindings/`,
  `desktop/frontend/src/fileTransfer.ts`, `desktop/frontend/src/fileTransfer.test.ts`,
  `desktop/frontend/src/fileTransferReport.ts` (stub),
  `desktop/frontend/src/shell/Files.tsx`, `desktop/frontend/src/shell/RightSidebar.tsx`,
  `desktop/frontend/src/App.tsx`, `desktop/frontend/src/i18n/parts/files.ts`.
- **F19.2 — transfer engine**: the full C9 — batch, normalisation,
  preflight conflicts, `keep_both`/`replace`/`skip`, copy, `EXDEV` staging,
  per-item results, a per-root mutex inside `local.Files.Transfer` (so the
  daemon, which runs it, serialises batches on one root too); tests including a
  killed copy and an injected `EXDEV` (NFR-6) and a symlink pointing out of
  the root (NFR-7). Files/dirs:
  `internal/workspace/local/files_transfer.go`,
  `internal/workspace/local/files_transfer_test.go`,
  `internal/workspace/local/transfer_lock.go`. Depends on: F19.1.
- **F19.3 — selection, keyboard and drag feedback**: `selection.ts`,
  `treeDrag.ts` (target, ⌥ copy, hover-open, refusal highlight), rows'
  `aria-*`, ⌘X/⌘C/⌘V and the Cut menu item, cut rows dimmed. Files/dirs:
  `desktop/frontend/src/shell/files/selection.ts`,
  `desktop/frontend/src/shell/files/treeDrag.ts`,
  `desktop/frontend/src/shell/files/*.test.ts`,
  `desktop/frontend/src/shell/Files.tsx`,
  `desktop/frontend/src/shell/Files.dnd.test.tsx`. Depends on: F19.1.
- **F19.4 — conflicts, results and reconnect**: `ConflictDialog` (lazy),
  `ask` wired into `transfer`, `summary` toasts, `reconcile` after a lost
  connection. Files/dirs: `desktop/frontend/src/shell/files/ConflictDialog.tsx`,
  `desktop/frontend/src/shell/files/ConflictDialog.test.tsx`,
  `desktop/frontend/src/fileTransferReport.ts` (`summary`, `reconcile`,
  re-exported by `fileTransfer.ts`), `desktop/frontend/src/fileTransferReport.test.ts`.
  Depends on: F19.1.
- **F19.5 — tabs follow and docs**: `retargetTab`, `panes.rekey`,
  `moveDraft`, Monaco view state and `moveViewState`, App's `onMoved`;
  README entry for the tree. Files/dirs: `desktop/frontend/src/tabs.ts`,
  `desktop/frontend/src/tabs.test.ts`, `desktop/frontend/src/panes.ts`,
  `desktop/frontend/src/editor.ts`, `desktop/frontend/src/shell/FileEditor.tsx`,
  `desktop/frontend/src/App.follow.test.tsx`, `desktop/README.md`.
  Depends on: F19.1. (Its `App.tsx` edit is the `onMoved` body only; F19.1
  owns the prop's wiring.)

F19.3 and F19.4 both render through `Files.tsx`; F19.4 touches it only
through the `ask` callback F19.1 already passes, so its files stay its own.

### F20 — Split panes (M3: FR-20..FR-27)

- **F20.1 — skeleton**: the stub modules later packages fill
  (`paneZones.ts`, `paneResize.ts`, `paneFocus.ts`, re-exported by
  `paneGeometry.ts`/`panes.ts`); C16's tree with every function App uses today, plus
  `split`/`closeSplit`/`moveToNext`/`setSizes`; C17's `rects` and
  `dividers`; App rendering leaves, terminal boxes and dividers from `rects`
  (row splits only through ⌘\, as today); stub `PaneDropLayer` and
  `paneLayoutStore` mounted; D20's names; `panes.test.ts` rewritten;
  `App.split.test.tsx` passing with "Move to next pane", plus one test that
  ⌘\ ⌘\ gives three panes and Close split returns the right one's tabs.
  Files/dirs: `desktop/frontend/src/panes.ts`, `desktop/frontend/src/panes.test.ts`,
  `desktop/frontend/src/paneGeometry.ts`, `desktop/frontend/src/paneGeometry.test.ts`,
  `desktop/frontend/src/App.tsx`, `desktop/frontend/src/App.split.test.tsx`,
  `desktop/frontend/src/shell/TabBar.tsx`, `desktop/frontend/src/shell/panes/`
  (stubs), `desktop/frontend/src/paneLayoutStore.ts` (stub),
  `desktop/frontend/src/{paneZones,paneResize,paneFocus}.ts` (stubs),
  `desktop/frontend/src/useResize.ts`, `desktop/frontend/src/i18n/parts/shell.ts`.
  Depends on: F19 (F19.5 adds `rekey` to the old `panes.ts`; F20.1 carries
  it over).
- **F20.2 — drop zones**: `zoneAt`, `canSplit`, `splitAt`, `moveInto`;
  `PaneDropLayer` (preview, outline, `aria` state); tabs always draggable;
  2 × 2 and 5-pane tests. Files/dirs:
  `desktop/frontend/src/shell/panes/PaneDropLayer.tsx`,
  `desktop/frontend/src/shell/panes/PaneDropLayer.test.tsx`,
  `desktop/frontend/src/paneZones.ts` (re-exported by `paneGeometry.ts`),
  `desktop/frontend/src/paneZones.test.ts`. Depends on: F20.1.
- **F20.3 — dividers**: `resize`, `minSize`; `PaneDividers` with pointer and
  keys. Files/dirs: `desktop/frontend/src/shell/panes/PaneDividers.tsx`,
  `desktop/frontend/src/shell/panes/PaneDividers.test.tsx`,
  `desktop/frontend/src/paneResize.ts`, `desktop/frontend/src/paneResize.test.ts`.
  Depends on: F20.1.
- **F20.4 — layout memory**: `paneLayoutStore` (save, load, pending leaves,
  `orch.split` migration), the restore effect routed through it. Files/dirs:
  `desktop/frontend/src/paneLayoutStore.ts`,
  `desktop/frontend/src/paneLayoutStore.test.ts`,
  `desktop/frontend/src/App.restore.test.tsx`. Depends on: F20.1. (Its edit
  of App's restore effect is the one call F20.1 leaves as a stub.)
- **F20.5 — keys, menus and docs**: ⌘1–⌘9 and ⌃⌘ + arrows in
  `shortcuts.ts`, `neighbour`, Split right / Split down / Move to next pane
  in TabBar's menu; README item 15 rewritten for N panes. Files/dirs:
  `desktop/frontend/src/shortcuts.ts`, `desktop/frontend/src/shortcuts.test.ts`,
  `desktop/frontend/src/paneFocus.ts` (`neighbour`, re-exported by
  `panes.ts`), `desktop/frontend/src/paneFocus.test.ts`,
  `desktop/README.md`. Depends on: F20.1. (TabBar's menu items were added
  by F20.1 with their handlers; this package adds none to TabBar.)

### Testing strategy (all phases)

Test-first (review checklist rule 24). Pure modules (`canvasView*`,
`fileTransfer*`, `panes`, `pane*`, `shortcuts`, `selection`) with sibling
vitest tables; components in jsdom with mocked bindings, as
`App.split.test.tsx` and `StatusBar.remote.test.tsx` do; `localStorage`
injected. Go: `local` transfer tests on `t.TempDir()` roots, the daemon path
through `files_remote_test.go`'s test host, an injected `EXDEV` and a
cancelled copy. Accessible names asserted in each component test (NFR-4);
one string per new part checked in all three languages (NFR-5);
`TestSeamCodesAreTranslated` covers the `files.*` codes. `make test`, `make
lint`, and `chunk-budget.mjs` in CI (NFR-3). No `time.Sleep`; timers faked.

## Closed points

Decided by the maintainer on 2026-12-18, with the acceptance of D1–D22:

- **The waiting pane** *(maintainer)*: a pane waiting for a server terminal
  at launch stays, showing "Waiting for <server>", until the server connects
  or fails; if it fails, the pane closes. An accepted exception to FR-22,
  added to FR-22's acceptance in PRD 007 v0.3 (D18, F20.4).
- **The bundle budget** *(maintainer)*: the main-entry limit in
  `scripts/chunk-budget.mjs` is kept. A task that goes over moves code to
  lazy chunks first; raising the limit happens only in a PR that explains
  why; every task touching the main entry carries the chunk-budget check in
  its acceptance (D21).
