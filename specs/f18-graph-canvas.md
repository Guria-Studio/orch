---
type: spec
project_id: orch
phase: 18
version: 0.1
depends_on:
  - docs/prd/007-workspace-interactions.md
  - docs/arch/007-workspace-interactions.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-18
title: Desktop workspace interactions — graph canvas
---

# F18 — Desktop workspace: graph canvas

Milestone M1 of `docs/prd/007-workspace-interactions.md` (FR-1..FR-9, FR-28;
NFR-1, NFR-2, NFR-3, NFR-4, NFR-5, NFR-8, NFR-9), built as
`docs/arch/007-workspace-interactions.md` lays it out (C1–C7, C21; decisions
D1–D6, D21, D22; *Work breakdown* F18). The task graph (Tasks › Graph) and
every workflow's jobs graph (Quality › CI) become a canvas: drag or swipe to
pan, wheel or pinch to zoom around the pointer, +, −, Fit and 100 %, a
minimap that navigates, the keyboard for all of it, and each graph's view
comes back when the operator returns.

Rules every task here follows (the arch's *Interfaces*):

- **Desktop only (D1).** Nothing under `web/` changes; the dashboard's
  `GraphPage.tsx` keeps its own zoom. The layout stays `board.ts`'s
  `drawing`/`drawGraph`.
- **No React per frame (D2, NFR-1).** Pan and zoom write the world layer's
  `transform` in a `requestAnimationFrame` through `CanvasApi.setView`; React
  state changes only when a gesture settles. `will-change: transform` only
  while a gesture runs.
- **The canvas seam.** `GraphCanvas` (F18.1.T1) builds one `CanvasApi`
  (`src/shell/graph/canvasApi.ts`) and hands it to `useCanvasGestures`,
  `useCanvasKeys`, `useViewMemory`, `CanvasControls` and `Minimap`. Later
  tasks fill those files and never edit `GraphCanvas.tsx`.
- **Lazy (D5, D21).** `TaskGraph` is a `lazy()` chunk from Tasks; the CI
  graphs are already in the lazy Quality chunk. The main entry stays within
  `desktop/frontend/scripts/chunk-budget.mjs`'s limit (maintainer,
  2026-12-18): a task that goes over moves code to a lazy chunk first; the
  limit is raised only in a PR that says why.
- **No new dependency (D22, NFR-2).** Plain DOM, SVG and pointer events.
- **Words** in en, es and pt in `src/i18n/parts/canvas.ts`, all added by
  F18.1.T1; later tasks only use them (NFR-5).
- **Tests.** Test-first (review checklist rule 24): each task's tests are
  written and seen failing before the code. Pure modules with sibling
  vitest tables; components in jsdom, `localStorage` and
  `requestAnimationFrame` faked, `vi.useFakeTimers` for every delay, never
  real waits. Every component test asserts accessible names (NFR-4).

Checks. Frontend: `cd desktop/frontend && pnpm typecheck && pnpm test &&
pnpm lint`. A task that touches the main entry (marked below) also passes
the CI budget step, `cd desktop/frontend && pnpm build && node
scripts/chunk-budget.mjs`, and states the main entry's delta in its PR.
Go is untouched in this phase.

No browser E2E package (a Wails window, as in F1–F17).

Order: F18.1.T1; then F18.2.T1, F18.3.T1, F18.4.T1 and F18.5.T1 in
parallel; F18.2.T2 after F18.2.T1.

## F18.1 — Package: skeleton

### F18.1.T1 — Canvas skeleton: both graphs on a pannable canvas

Create the canvas and put both graphs on it, with drag pan only (C1, C2,
C7; D1, D2, D5).

`src/canvasView.ts`: the types `View`, `Size`, `Rect`, `WheelInput`,
`WheelKind`, `Latch` and the constants `ZOOM_MAX` (3), `ZOOM_FLOOR` (0.25),
`ZOOM_STEP` (1.2) exactly as *Interfaces › C1* fixes them; implement
`fitView` (both axes, centred, 24 px padding), `panBy`, `toSaved` and
`fromSaved`. Create `src/canvasView.zoom.ts`, `src/canvasView.saved.ts` and
`src/canvasView.reveal.ts` as stubs with the signatures of *Interfaces › C1*
(`zoomAt` returns its input, `minZoom` returns `ZOOM_FLOOR`, `actualSize`
returns its input, `classifyWheel` returns `{ kind: "zoom", latch: null }`,
`wheelZoomFactor` returns 1, `anyVisible` returns true, `reveal` returns its
input), all re-exported by `canvasView.ts`.

`src/shell/graph/canvasApi.ts`:

    export type CanvasApi = {
      viewport: RefObject<HTMLDivElement | null>;
      port(): Size;                    // the viewport's size now
      world: Size;                     // the drawing's size
      nodes: CanvasNode[];
      view(): View;                    // the current view (a ref, not state)
      setView(v: View, how?: { settle?: boolean }): void; // transform in rAF; settle → React state + listeners
      onSettle(fn: (v: View) => void): () => void;
      bounds(): { min: number; max: number }; // min = minZoom(world, port), max = ZOOM_MAX
      wheel: "always" | "after-activate";
      active(): boolean;               // FR-9: the canvas takes the wheel now
      setActive(on: boolean): void;
    };

`src/shell/graph/GraphCanvas.tsx` with the props of *Interfaces › C2*: a
focusable viewport (`tabIndex=0`, `role="group"`, `aria-label` = `label`,
`overflow: hidden`, `height` when given, else the parent's), the world layer
holding `children` under one transform, Fit on first show (until F18.4 fills
memory), pointer-drag pan from the background and from a card with pointer
capture, the grab/grabbing cursor, and a press that moves 4 px or more
swallowing the click that follows (capture-phase `click` listener) so a pan
never selects. It calls `useCanvasGestures(api)`, `useCanvasKeys(api)`,
`useViewMemory(api, viewKey)` and renders `<CanvasControls api={api} />` and
`<Minimap api={api} />`; create those five files as no-op stubs
(`src/shell/graph/{useCanvasGestures,useCanvasKeys,useViewMemory}.ts`,
`src/shell/graph/{CanvasControls,Minimap}.tsx`). Create
`src/graphViews.ts` with `SavedView`, `taskGraphKey`, `ciGraphKey`
implemented and `loadView`/`saveView` as stubs (*Interfaces › C5*), and
`src/shell/graph/minimapPref.ts` with `minimapHidden`/`setMinimapHidden` as
stubs (the minimap's own preference, kept apart from the views so F18.3 and
F18.4 own different files).

`src/shell/graph/TaskGraph.tsx`: today's `Graph` body from
`shell/Tasks.tsx:283` inside `GraphCanvas` (`viewKey =
taskGraphKey(projectBase(project))`, nodes from the drawing with each
task's status colour as `tone`, label "Task graph", every card carrying
`data-canvas-node="<id>"`); Tasks loads it with
`lazy()` in a `Suspense` and passes the project. `shell/Delivery.tsx`'s
`Workflow` draws its jobs inside `GraphCanvas` (`height` 360, `wheel:
"after-activate"`, `viewKey = ciGraphKey(projectBase(project),
workflow.file)`, neutral `tone`, cards carrying `data-canvas-node`);
`CIView` passes `project` to `Workflow`.

`src/i18n/parts/canvas.ts` with every string of the phase in en, es and pt
(viewport labels for the task graph and a workflow's jobs; zoom in, zoom
out, fit, 100 %, the zoom percentage announcement, minimap, show and hide
minimap, the FR-9 hint "Click to zoom with the wheel"), registered in
`src/i18n/{en,es,pt}.ts`. FR-1, FR-2, FR-7 (the view is state of its own);
NFR-1, NFR-5. Touches the main entry.

Done when: these tests pass —
in `src/canvasView.test.ts`: `fitView` of a 2000 × 1000 world in an
800 × 600 port gives zoom 0.376 (24 px padding) centred on both axes;
`panBy` adds to x and y; `fromSaved(toSaved(v, port), port)` returns `v`
for three views;
in `src/shell/graph/GraphCanvas.test.tsx`: a canvas shows no scrollbar
(`overflow: hidden`) and has the accessible name it was given; dragging the
background 200 px left moves the layer's `transform` x by −200 after the
frame; dragging from a card pans and the card's `onClick` is not called; a
press and release moving 2 px calls the card's `onClick`; a re-render with a
task's status changed leaves the transform as it was (FR-7);
in `src/shell/Tasks.graph.test.tsx`: the Graph view of a project with tasks
renders its cards inside the canvas (after the lazy chunk resolves) and a
click on a card calls `onSelect` with its id;
in `src/shell/Delivery.canvas.test.tsx`: a workflow with two jobs renders
both inside a 360 px canvas.
The CI budget step passes.

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: New component wiring across two views with a lazy split; standard tier with a fixed contract.
- **Dependencies**:
- **Files**:
  - `desktop/frontend/src/canvasView.ts`
  - `desktop/frontend/src/canvasView.zoom.ts`
  - `desktop/frontend/src/canvasView.saved.ts`
  - `desktop/frontend/src/canvasView.reveal.ts`
  - `desktop/frontend/src/canvasView.test.ts`
    - `desktop/frontend/src/graphViews.ts`
  - `desktop/frontend/src/shell/graph/minimapPref.ts`
  - `desktop/frontend/src/shell/graph/canvasApi.ts`
  - `desktop/frontend/src/shell/graph/GraphCanvas.tsx`
  - `desktop/frontend/src/shell/graph/GraphCanvas.test.tsx`
  - `desktop/frontend/src/shell/graph/TaskGraph.tsx`
  - `desktop/frontend/src/shell/graph/useCanvasGestures.ts`
  - `desktop/frontend/src/shell/graph/useCanvasKeys.ts`
  - `desktop/frontend/src/shell/graph/useViewMemory.ts`
  - `desktop/frontend/src/shell/graph/CanvasControls.tsx`
  - `desktop/frontend/src/shell/graph/Minimap.tsx`
  - `desktop/frontend/src/shell/Tasks.tsx`
  - `desktop/frontend/src/shell/Tasks.graph.test.tsx`
  - `desktop/frontend/src/shell/Delivery.tsx`
  - `desktop/frontend/src/shell/Delivery.canvas.test.tsx`
  - `desktop/frontend/src/i18n/parts/canvas.ts`
  - `desktop/frontend/src/i18n/en.ts`
  - `desktop/frontend/src/i18n/es.ts`
  - `desktop/frontend/src/i18n/pt.ts`

## F18.2 — Package: zoom, wheel and controls

### F18.2.T1 — Zoom math and the wheel classifier

Fill `src/canvasView.zoom.ts` (C1; D4): `zoomAt` keeps the world point
under `at` fixed and clamps to `bounds`; `minZoom(world, port)` is
`min(ZOOM_FLOOR, fitView(world, port).z)`; `actualSize` sets zoom 1 about the
viewport's centre; `wheelZoomFactor(e)` is `exp(-deltaY * 0.0025)`;
`classifyWheel(e, latch)` follows *Interfaces › C1* exactly — `ctrlKey` or
`metaKey` → zoom; `deltaMode ≠ 0` → zoom; inside an unexpired latch → the
latch's kind; `deltaX ≠ 0`, a fractional `deltaY` or `|deltaY| < 4` → pan;
otherwise zoom — and returns a latch that lasts 180 ms after the event's
`timeStamp`. Pure, no DOM. FR-3, FR-4, FR-28; D4.

Done when: these tests pass in `src/canvasView.zoom.test.ts` — `zoomAt` by
1.5 at (300, 200) leaves the world point under (300, 200) there; zooming
past 3 clamps to 3 and below `min` clamps to `min`; `minZoom` of a world
that fits at 0.4 is 0.25, of one that fits at 0.1 is 0.1; `actualSize`
gives zoom 1 with the port's centre unmoved; the classifier table: `ctrlKey`
pinch (`deltaY` 1.2) → zoom; `metaKey` with `deltaX` 3 → zoom; `deltaMode`
1, `deltaY` 3 → zoom; `deltaMode` 0, `deltaY` 1.5, `deltaX` 0.8 → pan;
`deltaMode` 0, `deltaY` 2 → pan; `deltaMode` 0, `deltaY` 100 → zoom; an
event with `deltaY` 100 50 ms after a pan → pan (latch); the same 250 ms
after → zoom; `wheelZoomFactor` of `deltaY` −100 is above 1 and of +100
below 1.

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Pure math with a table of cases; standard tier.
- **Dependencies**: F18.1.T1
- **Files**:
  - `desktop/frontend/src/canvasView.zoom.ts`
  - `desktop/frontend/src/canvasView.zoom.test.ts`

### F18.2.T2 — Wheel, pinch and the zoom controls

Fill `src/shell/graph/useCanvasGestures.ts` (C3; D4, D6): a non-passive
`wheel` listener on `api.viewport` that, when the canvas takes the wheel
(`api.wheel === "always"`, or `api.active()`, or the event has `ctrlKey` or
`metaKey`), calls `preventDefault`, classifies with `classifyWheel` (keeping
the latch in a ref), and either zooms by `wheelZoomFactor` around the
pointer (`zoomAt`, `api.bounds()`) or pans by `-deltaX, -deltaY`; when it
does not take the wheel, it leaves the event alone so the page scrolls.
WebKit's `gesturestart`/`gesturechange`/`gestureend` (when the webview sends
them) zoom by the event's scale around the pointer with `preventDefault`,
and a `ctrlKey` wheel inside an active gesture is ignored so a pinch is
counted once. FR-9's activation: `pointerdown` or `focusin` inside sets
`api.setActive(true)`; `pointerleave` and `focusout` to outside clear it;
while not active, a hint "Click to zoom with the wheel" shows on canvases
with `wheel: "after-activate"`. Each gesture settles 150 ms after its last
event (`setView(v, { settle: true })`).

Fill `src/shell/graph/CanvasControls.tsx` (C4): a group in the canvas's
bottom-left corner with +, −, Fit and 100 % buttons (accessible names from
`canvas.ts`) and the zoom percentage in an `aria-live="polite"` status that
changes on settle; + and − zoom ×1.2 / ÷1.2 around the viewport's centre;
each is `disabled` at its bound. FR-3, FR-4, FR-9, FR-28; NFR-1, NFR-4; D4,
D6.

Done when: these tests pass in `src/shell/graph/gestures.test.tsx` (jsdom,
synthetic `WheelEvent`s, faked rAF and timers) — on an `always` canvas a
wheel `deltaMode` 1 `deltaY` −3 at (100, 100) raises the zoom and keeps the
world point under (100, 100); a `deltaX` 0.8 `deltaY` 1.5 event pans and
leaves the zoom; `ctrlKey` `deltaY` 2 zooms; an `after-activate` canvas
does not `preventDefault` a plain wheel and shows the hint, then after a
`pointerdown` inside zooms on a wheel `deltaMode` 1 and pans on a swipe, and
after `pointerleave` again lets the wheel through; `metaKey` wheel zooms an
inactive `after-activate` canvas; a `gesturechange` with scale 2 doubles the
zoom; Fit shows the whole world; 100 % gives zoom 1; at zoom 3 the + button
is disabled; the status reads "300 %" after settle, not before.
Manual check, recorded in the PR: on the real window, a MacBook trackpad's
two-finger swipe pans, its pinch zooms around the pointer, and a 500-task
graph (`testdata/` generator or a scratch `tasks.json`) pans with ≥ 95 % of
frames under 16.7 ms in Web Inspector's timeline (NFR-1).

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: Event plumbing with WebKit-specific gestures and an activation state; standard tier with the math already fixed.
- **Dependencies**: F18.2.T1
- **Files**:
  - `desktop/frontend/src/shell/graph/useCanvasGestures.ts`
  - `desktop/frontend/src/shell/graph/CanvasControls.tsx`
  - `desktop/frontend/src/shell/graph/gestures.test.tsx`

## F18.3 — Package: minimap

### F18.3.T1 — The minimap

Fill `src/shell/graph/Minimap.tsx` (C4): in the canvas's bottom-right
corner, an SVG at most 180 × 120 px scaling `api.world` to fit, one `rect`
per `api.nodes` entry filled with its `tone` (memoised per nodes array), and
a viewport rectangle placed from `api.view()` and `api.port()`, moved
imperatively on every view change (subscribe through `api.setView`'s frame —
read `api.view()` in a rAF loop only while visible) and never through React
state per frame. Clicking the minimap centres the view on that world point;
dragging the rectangle pans the view live (pointer capture). The minimap is
not rendered while the whole world is inside the port; a small toggle button
(accessible name "Hide minimap" / "Show minimap") hides or shows it, stored
with `minimapHidden`/`setMinimapHidden` from
`src/shell/graph/minimapPref.ts` — this task implements those two functions
(`orch.minimap`, `"off"` or absent, never throwing). The minimap itself is `aria-hidden` and its toggle is a button:
navigation never depends on it (NFR-4). FR-5; NFR-1, NFR-4.

Done when: these tests pass in `src/shell/graph/Minimap.test.tsx` — a
2000 × 1000 world zoomed to 2 on its top-left corner draws the viewport
rectangle in the minimap's top-left quarter; clicking the minimap's
bottom-right corner centres the view near the world's bottom-right;
dragging the rectangle 20 px right pans the view right by 20 × the
minimap's scale; at Fit the minimap is not rendered; Hide removes it and
writes `orch.minimap = "off"`, and a remount stays hidden; a broken
`localStorage` (throws) shows the minimap and does not throw.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: An SVG overview with imperative updates and pointer capture; standard tier.
- **Dependencies**: F18.1.T1
- **Files**:
  - `desktop/frontend/src/shell/graph/Minimap.tsx`
    - `desktop/frontend/src/shell/graph/Minimap.test.tsx`
  - `desktop/frontend/src/shell/graph/minimapPref.ts`

## F18.4 — Package: view memory

### F18.4.T1 — Each graph's view comes back

Implement `loadView`/`saveView` in `src/graphViews.ts` (C5; D3): one
localStorage entry `orch.graphViews`, `{ v: 1, views: { [key]: { z, cx, cy,
t } } }`, at most 200 views (the least recently used dropped), read
defensively — missing, another `v`, unparsable or a throwing store → `null`
and no throw (NFR-8). Implement `anyVisible` in `src/canvasView.saved.ts`.
Fill `src/shell/graph/useViewMemory.ts`: on mount, `loadView(viewKey)`;
when there is a saved view and `anyVisible(fromSaved(saved, port), port,
nodes' rects)`, show it, else Fit; on every settle, save after 250 ms of
quiet; save on unmount; `viewKey === ""` remembers nothing.
FR-6; NFR-8; D3.

Done when: these tests pass —
in `src/graphViews.test.ts`: a saved view loads back; 201 saves keep 200,
dropping the least recently used; a corrupt entry and a `v: 2` entry load
`null`; a throwing store neither loads nor throws;
in `src/shell/graph/memory.test.tsx`: project A's graph zoomed to 1.5 on its
right half, unmounted, project B's mounted, then A's again → A at 1.5 on its
right half, B at Fit; two workflows of A keep two views; a saved view whose
area holds no card (the graph changed) opens at Fit; a key `""` saves
nothing.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A small defensive store and a hook; standard tier.
- **Dependencies**: F18.1.T1
- **Files**:
  - `desktop/frontend/src/graphViews.ts`
  - `desktop/frontend/src/graphViews.test.ts`
  - `desktop/frontend/src/canvasView.saved.ts`
  - `desktop/frontend/src/shell/graph/useViewMemory.ts`
  - `desktop/frontend/src/shell/graph/memory.test.tsx`

## F18.5 — Package: keyboard and docs

### F18.5.T1 — The canvas from the keyboard, and the README

Implement `reveal` in `src/canvasView.reveal.ts`: the smallest pan that
brings a rect (with a 24 px margin) inside the port, zoom unchanged. Fill
`src/shell/graph/useCanvasKeys.ts` (C6): on the focused viewport, ← → ↑ ↓
pan 48 px (⇧: 192 px), `+`/`=` and `-` zoom ×1.2 / ÷1.2 about the centre,
`0` sets 100 %, `F` fits, each settling at once; a `focusin` on a card whose rect is outside the port calls `reveal` (cards are found by
`data-canvas-node="<id>"`, which F18.1.T1 put on TaskGraph's and Workflow's
cards; their rects come from `api.nodes`). Keys typed in an input inside the canvas are
ignored. Add the canvas to `desktop/README.md`'s features list: pan, zoom,
Fit, 100 %, minimap, keys, the swipe/wheel rule with ⌘+wheel as the zoom
that always works, and the remembered view. FR-8; NFR-4; D4.

Done when: these tests pass in `src/shell/graph/keys.test.tsx` — with the
viewport focused, F fits, `+` twice gives 1.44 × the start, `0` gives 1,
→ pans 48 px and ⇧→ 192 px; Tab onto a card off to the right pans until it
is fully in view with the zoom unchanged; a key typed in an input inside the
canvas does not pan; and in `src/canvasView.reveal.test.ts` — a rect already
inside returns the same view; a rect off the right edge pans just enough
for it and its margin.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Keyboard handling and a reveal helper; standard tier.
- **Dependencies**: F18.1.T1
- **Files**:
  - `desktop/frontend/src/canvasView.reveal.ts`
  - `desktop/frontend/src/canvasView.reveal.test.ts`
  - `desktop/frontend/src/shell/graph/useCanvasKeys.ts`
    - `desktop/frontend/src/shell/graph/keys.test.tsx`
  - `desktop/README.md`
