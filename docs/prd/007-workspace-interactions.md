---
type: prd
project_id: orch
version: 0.3
generated_by: orch-prd
generated_at: 2026-12-18
title: "Desktop workspace interactions: graph canvas, file drag and drop, split panes"
---

# Desktop workspace interactions: graph canvas, file drag and drop, split panes

## Problem

The desktop window (`desktop/`) draws two graphs and lets the operator do
nothing with them but scroll. The task graph (Tasks › Graph,
`desktop/frontend/src/shell/Tasks.tsx:283`) is laid out by `board.ts`, which
imports the dashboard's own layout (`web/src/lib/graphLayout`, `board.ts:5`)
so the window and the dashboard place tasks the same way. The CI jobs graph
of each workflow (Quality › CI, `shell/Delivery.tsx:193`, mounted by
`shell/Quality.tsx`) is drawn by the same code through `delivery.ts`'s
`jobGraph` (`delivery.ts:148`). Both are a fixed-size drawing inside an
`overflow-auto` box: a 200-task graph is reached with two scrollbars, never
seen whole, and a card cannot be brought closer to read. The web dashboard
already solved half of this: `web/src/pages/GraphPage.tsx` has zoom (buttons
and the wheel, 0.25–3, `GraphPage.tsx:50-51`), pan by dragging, a fit to the
drawing's width and a reset (`useZoomPan`, `GraphPage.tsx:61`). It has no
overview of where the view is and forgets the view when the page is left.

The file tree (`shell/Files.tsx`) takes files dropped from the Finder (the
Wails `files-dropped` event, `Files.tsx:136-160`, copied in by `Files.Import`)
and its rows are already draggable, but only to become an @-mention in the
chat composer (`dragPath`, `Files.tsx:25`). Reorganising a project means a
terminal `mv`. The bound file operations are Create, Rename (a new name in
the **same** folder, refusing a taken name), Duplicate, Paste (a copy into
another folder, "name copy.ext" on a taken name, refusing a folder into
itself) and Trash (`desktop/files_ops.go:89-136`); none moves an item to
another folder. Each goes to this Mac's disk or, for a folder on a server,
through the server daemon (`router.folder` → `h.Files()`), the seam
`internal/workspace/workspace.go:107-131` declares for any host; Trash is
this Mac's only (`localOnly`). The tree selects one row at a time, has no
Cut, and no keyboard shortcut for its menu. Nothing updates an open tab
when its file is renamed.

The middle of the window splits into at most two panes, left and right
(`panes.ts`: `Layout = { panes: Tabs[]; focus: Side }`, `Side = 0 | 1`). ⌘\
toggles it (`shortcuts.ts:27`, `App.tsx:190`): split moves the active tab to
a right pane, pressed again it closes the split and merges the tabs. A tab
dragged onto the other pane's strip moves there (`TAB_DRAG`,
`application/x-orch-tab`, `shell/TabBar.tsx:9`; `App.tsx:790`), its context
menu offers "Move to other side", a pane left empty folds the split, and the
divider's ratio is kept in localStorage `orch.split` (`useResize.ts:54`).
The tabs themselves start empty on every launch (`App.tsx:84`, `panes.EMPTY`);
only server terminals are reopened (`restoreTabs`, `App.tsx:451`).
`App.split.test.tsx` covers this. An operator watching two agents' terminals
while reading a diff and a task has no third pane, no top/bottom split, and
rebuilds the layout every morning. Orca and VS Code, the references the
desktop follows, do all three.

## Users

- **The operator planning a run** — reads a large task graph to see what is
  blocked behind what. Wants to see the whole graph, zoom into one branch,
  and find the same view again tomorrow.
- **The operator reviewing CI** — reads a workflow's jobs graph on the
  Quality page to see which job gates which. Wants the same navigation as on
  the task graph.
- **The operator tidying a project** — moves files and folders an agent
  created in the wrong place, in a local folder or in a folder on a server
  (PRD 002). Wants to do it in the tree without a terminal and without
  losing a file to a name clash.
- **The operator supervising agents** — keeps several terminals, a diff, a
  task and a chat in view at once. Wants to arrange them in a grid and find
  the arrangement after a restart.

## Goals

- **G1** — The task graph and every CI jobs graph can be panned, zoomed and
  overviewed, and the view of each comes back when the operator returns.
- **G2** — Files and folders are moved or copied inside a project's tree by
  drag and drop or by keyboard, in local and server folders, and no drop
  ever overwrites or loses a file silently.
- **G3** — The middle holds any number of panes in a grid of horizontal and
  vertical splits, built by dragging tabs to a pane's edges, resized by
  dividers, with its shape kept across restarts.
- **G4** — None of this needs the mouse alone, costs the window its
  smoothness, or pushes the main bundle over its budget.

## Non-goals

- **Editing the graph.** No dragging cards to new places, no drawing an edge
  to create a dependency, no deleting from the canvas. `tasks.json` is
  changed where it is today; the canvas is for reading.
- **A new graph layout.** Cards stay where `graphLayout` puts them, shared
  with the dashboard.
- **Minimap and remembered view on the web dashboard's Graph page.** It
  already pans and zooms; the dashboard is read in a browser by people who
  do not live in it all day, and its view is per visit by design. Its zoom
  bounds and controls are the reference the desktop aligns with (see
  *Assumptions*); its behaviour does not change.
- **Moving across folders or hosts.** A drop from one project's tree into
  another's, from a local folder to a server's or back, or between two
  servers is not offered — Paste already refuses another root
  (`clip.root === root`, `Files.tsx`). Copying from the Finder stays the
  existing import; dragging out of the tree to the Finder is not added.
- **Undo of a move.** The tree has no undo for any operation today (Rename,
  Paste, Duplicate, Trash), and the toasts carry no actions (`toasts.ts`).
  A move is undone by moving back, which the requirements make one drag or
  one Cut/Paste; a replaced item is recoverable from the Trash (FR-15). A
  real undo stack across all tree operations is its own feature.
- **Merging folders.** A folder dropped onto a folder of the same name
  replaces it or is kept beside it (FR-15); its contents are never merged.
- **`git mv`.** A move is a filesystem move (see *Assumptions*).
- **Tabs across windows.** No dragging a tab to another orch window, nor out
  of the window to open a new OS window.
- **Reordering tabs within one strip**, and per-project layouts (the middle
  is shared by every folder's tabs; see *Assumptions*).
- **Restoring every tab kind after a restart.** F20 keeps the split shape
  and proportions only (FR-24); files, diffs, tasks, chats, browsers and
  local terminals do not come back, as today. Only server terminals, which
  already return (`restoreTabs`), go back to their pane. Restoring the rest
  is its own feature.

## Functional requirements

### Graph canvas (M1)

- **FR-1** — The task graph (Tasks › Graph) and each workflow's jobs graph
  (Quality › CI) are drawn on a canvas: a viewport of fixed size in which
  the drawing is moved and scaled, with no scrollbars. Cards keep their
  current look, colours and click behaviour (selecting a task, a job's
  details). *Acceptance:* a 200-task project's graph shows no scrollbar;
  clicking a card selects that task as today.
- **FR-2** — Dragging on the canvas pans it: on the background, and also
  when the drag starts on a card (cards cannot be moved; see *Non-goals*). A
  press and release that moves less than a few pixels is a click, not a
  pan. The pointer shows a grab hand over the background and a grabbing
  hand while panning. *Acceptance:* dragging the background 200 px left
  moves every card 200 px left; dragging from a card pans without selecting
  it; a plain click on a card still selects it.
- **FR-3** — A mouse wheel, a trackpad pinch and ⌘/Ctrl + any wheel or
  swipe zoom the canvas around the point under the pointer: that point stays
  under the pointer while the scale changes. A two-finger trackpad swipe
  does not zoom; it pans (FR-28). Zoom is bounded (see *Assumptions*: 3× at
  most; at least the lower of 25 % and the Fit zoom). *Acceptance:* with the
  pointer over a card's corner, three mouse-wheel notches in, then three
  out, leave that corner under the pointer each time; pinching out on a
  trackpad zooms in around the pointer; ⌘ + a two-finger swipe zooms.
- **FR-4** — A control group in a corner of the canvas has: zoom in (+),
  zoom out (−), Fit (the whole graph, both dimensions, centred) and 100 %
  (scale 1, centred on the current view's centre), and shows the current
  zoom as a percentage. Buttons zoom around the viewport's centre and are
  disabled at their bound. *Acceptance:* Fit on a graph wider and taller
  than the view shows every card; 100 % shows cards at their natural size;
  at 300 % the + button is disabled.
- **FR-5** — A minimap in the opposite corner shows the whole graph in
  miniature (cards as small blocks in their status colour, edges optional)
  and the visible part as a rectangle. Clicking the minimap centres the view
  on that point; dragging the rectangle pans the view live. It is hidden
  while the whole graph is in view, and a button hides or shows it; that
  choice is remembered. *Acceptance:* zoomed to 200 % on a corner, the
  minimap's rectangle covers that corner; clicking the minimap's opposite
  corner brings those cards into view; at Fit the minimap is not shown.
- **FR-6** — The view (zoom and position) is remembered per project and per
  graph — the task graph of a project, and each workflow file's jobs graph
  of a project — and restored when the operator comes back to it: another
  view of Tasks and back, another tab and back, another project and back,
  and after quitting and relaunching. A local project and a server's project
  with the same id are kept apart. A graph seen for the first time opens at
  Fit. A saved view in which no card would be visible (the graph changed)
  opens at Fit instead. *Acceptance:* zoom project A's graph to 150 % on its
  right half, switch to project B, then back: A is at 150 % on its right
  half; quit and relaunch: still; B's graph is at its own view; two
  workflows of A keep two views.
- **FR-7** — The graph updating while it is open (a task changing status, a
  job finishing, a task added) does not move the view; only Fit, 100 % and
  the operator's own gestures do. *Acceptance:* during a run, with the view
  zoomed on one phase, status changes recolour cards without the view
  moving.
- **FR-8** — The canvas works from the keyboard: it is focusable; arrow
  keys pan (a larger step with ⇧); `+` / `=` and `−` zoom around the centre;
  `0` sets 100 % and `F` fits. Tab moves through the cards in the order the
  graph lists them, and a card receiving focus outside the view is brought
  into view. *Acceptance:* with the canvas focused and no mouse, the
  operator fits, zooms to 200 %, pans right and Tabs to a card off-screen,
  which scrolls into view with a visible focus ring.
- **FR-9** — On the Quality › CI page, where several workflow graphs are
  stacked in a page that scrolls, the wheel scrolls the page until a graph
  is clicked or focused; from then until the pointer leaves it or the focus
  moves out, the wheel zooms that graph and a two-finger swipe pans it
  (FR-3, FR-28). A pinch and ⌘/Ctrl + wheel always zoom the graph under the
  pointer. A hint on the canvas says so while it does not take the wheel.
  The task graph fills its view and always takes the wheel and the swipe.
  *Acceptance:* scrolling the CI page with the wheel or a swipe over a graph
  scrolls the page; after a click on that graph, the mouse wheel zooms it
  and a swipe pans it; moving the pointer out and back scrolls the page
  again.
- **FR-28** — A two-finger trackpad swipe pans the canvas in the direction
  of the swipe, horizontally and vertically, as in Miro and Figma. WebKit
  delivers a swipe and a mouse wheel as the same `wheel` event (a pinch
  arrives as `wheel` with `ctrlKey` set), so the canvas tells them apart by
  a heuristic over the event (`deltaMode`, fractional or small deltas, a
  `deltaX` present). When the heuristic misreads a mouse wheel as a swipe,
  the wheel pans vertically instead of zooming; ⌘/Ctrl + wheel always zooms,
  whatever the heuristic says, and the zoom buttons and keys (FR-4, FR-8)
  are unaffected. *Acceptance:* on a MacBook trackpad, a two-finger swipe
  up-left moves the cards up-left and the zoom percentage does not change;
  with an external mouse, wheel notches change the zoom percentage; a
  synthetic `wheel` event with `deltaMode` = 0, `deltaY` = 1.5 and
  `deltaX` = 0.8 pans, one with `deltaMode` = 1 and `deltaY` = 3 zooms, and
  one with `ctrlKey` zooms.

### File tree drag and drop (M2)

- **FR-10** — Dragging a file or folder row onto a folder row moves it into
  that folder, without a confirmation; dropping on a file row moves into that
  file's folder, and on the tree's background into the project's root — the
  same targets as a Finder drop. While dragging, the target folder is
  highlighted, and a closed folder hovered for about a second opens. After
  the drop the tree shows the target folder open with the moved item
  selected, and a toast says what moved where. *Acceptance:* dragging
  `notes.md` onto `docs/` leaves `docs/notes.md`, no `notes.md` at the root,
  `docs/` open with `notes.md` selected, and a toast "Moved notes.md to
  docs".
- **FR-11** — Holding ⌥ when dropping copies instead of moving: the source
  stays, the copy takes the same name in the target or, on a clash, the
  rules of FR-15. The drag shows a copy badge while ⌥ is held, and pressing
  or releasing ⌥ during the drag switches it. *Acceptance:* ⌥-dropping
  `src/` onto `backup/` leaves `src/` untouched and a complete
  `backup/src/`; the toast says "Copied".
- **FR-12** — Rows can be multi-selected: ⌘-click adds or removes a row,
  ⇧-click selects the visible rows between the last clicked row and this
  one, a plain click selects one row (and opens a file, as today). Dragging
  any selected row drags the whole selection; a selected folder and its own
  descendants count once (the folder). A drop moves or copies every item and
  the toast sums them. *Acceptance:* ⌘-click `a.go`, `b.go` and `lib/`, drag
  them onto `pkg/`: all three are under `pkg/`, and the toast reads "Moved 3
  items to pkg".
- **FR-13** — Drops that cannot be done are refused before anything changes,
  with the target not highlighted and, on drop, a warning saying why: a
  folder onto itself or into one of its descendants; the project's root
  folder itself (it cannot be dragged); an item onto the folder it is
  already in (no change, no toast); any drop while the folder's server is
  not connected (the existing offline guard, as Rename and Paste are
  refused). *Acceptance:* dragging `docs/` onto `docs/guides/` shows no
  highlight and changes nothing; with `devbox` offline, a drop in a
  `devbox` folder shows the offline warning and nothing is sent.
- **FR-14** — The same moves, copies, selections and refusals work in a
  folder on a server: the operation runs on that server through its daemon,
  file contents do not travel through this Mac, and the tree shows the
  result as for a local folder. *Acceptance:* in a `devbox` folder, moving
  `a.txt` into `old/` leaves `old/a.txt` on `devbox` (`ls` on the server),
  and the tree shows it there.
- **FR-15** — A name clash never overwrites silently. When an item dropped
  into a folder meets an item of the same name there, a dialog names both
  and offers: **Keep both** (the dropped item takes the "name copy.ext"
  name Paste already uses; the default button), **Replace** (the existing
  item goes to the Trash, then the dropped one takes its place; a folder
  replaces a folder whole), and **Skip** (that item is left where it was).
  With several clashes in one drop, "Apply to all" answers the rest.
  Cancelling the dialog skips every clashing item and does the others. In a
  folder on a server, which has no Trash binding today, Replace is not
  offered. *Acceptance:* dropping `a.txt` onto a folder holding another
  `a.txt` shows the dialog; Keep both leaves `a.txt` and `a copy.txt`;
  Replace leaves the dropped content and the old file in the macOS Trash; on
  `devbox` the dialog offers only Keep both and Skip.
- **FR-16** — Open tabs follow a move: a file tab or a diff tab whose file
  (or any folder above it) moved shows the new path and keeps its scroll,
  cursor and unsaved edits, which save to the new path. A copy changes no
  tab. A tab whose file a move replaced (FR-15 Replace) says the file is
  gone, as for a deleted file. *Acceptance:* with `src/a.go` open and
  edited but unsaved, moving `src/` into `pkg/` retitles the tab
  `pkg/src/a.go`; ⌘S writes `pkg/src/a.go` and no `src/a.go` appears.
- **FR-17** — Every drag has a keyboard path: the tree's rows are reachable
  with the arrow keys; ⌘C copies and ⌘X cuts the selection, ⌘V in a focused
  folder (or a file's folder) pastes it, moving what was cut and copying
  what was copied, under the same rules as FR-10 to FR-16; Escape forgets a
  pending cut. The context menu gains Cut next to Copy, and Copy and Paste
  take a multi-selection. A cut row is shown dimmed until pasted.
  *Acceptance:* without the mouse, select `a.go`, ⌘X, move to `pkg/`, ⌘V:
  `pkg/a.go` exists and `a.go` does not.
- **FR-18** — A drop of several items reports each one: items that moved or
  copied are done; an item that failed (permissions, a symlink a copy
  refuses as Paste does, a connection lost) stays where it was, and the
  toast says how many failed and why, listing them. *Acceptance:* moving
  three files, one of them (`c.txt`) in a folder the user cannot write to,
  leaves two moved, `c.txt` in place, and a warning "Moved 2 of 3 items; 1
  failed: permission denied (c.txt)".
- **FR-19** — What dragging does today keeps working: a Finder drop onto
  the tree imports a copy as now; a row dragged onto the chat composer
  becomes an @-mention as now (a drag onto the composer never moves a
  file). *Acceptance:* the existing Finder-import and composer-mention tests
  pass unchanged; dragging a row onto the composer leaves the file in place.

### Split panes (M3)

- **FR-20** — Dragging a tab over any pane shows a drop overlay previewing
  where it will go: the pane's left, right, top or bottom half when the
  pointer is near that edge (a new pane on that side), or the whole pane
  when it is near the centre or over the strip (the tab joins this pane).
  Dropping does what the overlay showed; the tab becomes active and its pane
  focused. A drag over the tab's own pane offers the edges only if the pane
  has another tab. *Acceptance:* dragging a terminal tab to the bottom edge
  of a pane highlights its lower half; dropping leaves that pane above and
  a new pane below holding the terminal, focused.
- **FR-21** — There is no fixed number of panes: any pane can be split
  again, horizontally or vertically, nesting into a grid. A split is refused
  (its edge is not offered) when either resulting pane would be smaller
  than the minimum pane size. *Acceptance:* the operator builds four panes
  in a 2 × 2 grid and then splits the bottom-right pane down into a fifth;
  each pane keeps its tabs.
- **FR-22** — A pane left without tabs (its last tab closed or dragged out)
  closes itself, and the space it took goes to its neighbour in the same
  split. The last pane never closes; with no tab it shows the existing empty
  middle. One exception *(maintainer, 2026-12-18)*: at launch, a pane
  waiting for a server terminal (FR-24) stays, empty, showing "Waiting for
  <server>", until that server connects (the terminal fills it) or fails
  (the pane closes). *Acceptance:* in a 2 × 2 grid, closing the only tab of
  the top right pane leaves the top left pane spanning the top row; at a
  launch whose saved shape has a pane holding a `devbox` terminal, that pane
  shows "Waiting for devbox" while `devbox` connects, holds the terminal once
  it is connected, and closes if `devbox` goes offline or fails instead.
- **FR-23** — Every divider between panes can be dragged to resize the panes
  on each side, within the minimum size, and is a keyboard control: focusable,
  arrow keys move it, Home/End to its bounds, with its position announced.
  *Acceptance:* dragging the vertical divider of a 2 × 2 grid's top row
  resizes only the top two panes; with the divider focused, ← moves it left.
- **FR-24** — The layout's shape — the tree of horizontal and vertical
  splits and their proportions — is kept across restarts; the tabs are not.
  On launch the saved shape is rebuilt, the tabs that already come back
  today (server terminals, `restoreTabs`) go back to the pane they were in,
  every other tab is dropped, and every pane left empty collapses (FR-22).
  With no server terminal to restore, the window starts with one pane, as
  today. *Acceptance:* with three panes side by side holding a file, a
  task and a `devbox` terminal, quitting and relaunching shows one pane
  holding the `devbox` terminal; with a 2 × 2 grid whose right column holds
  two `devbox` terminals, relaunching shows those two terminals stacked
  with the proportion they had between them; with only local tabs,
  relaunching shows one empty pane.
- **FR-25** — The existing commands keep working, defined for N panes:
  ⌘\ (and the strip's split button) splits the focused pane to the right,
  moving its active tab there (a pane with one tab keeps it and the new pane
  opens a New Tab page, as today). "Close split" on a pane's strip merges
  that pane's tabs into the neighbour it was split from and closes it; with
  two panes this is today's behaviour. A tab's context menu offers Split
  right, Split down and Move to next pane, which replaces "Move to other
  side" (with two panes it does the same). *Acceptance:* from one pane, ⌘\
  then ⌘\ gives three panes side by side; Close split on the rightmost
  returns its tabs to the middle one; the existing `App.split.test.tsx`
  scenarios pass with "Move to next pane".
- **FR-26** — Focus moves between panes from the keyboard: ⌘1 to ⌘9 focus
  the first nine panes in reading order (top to bottom, left to right), and
  a shortcut moves to the neighbouring pane left, right, up or down. The
  focused pane keeps its accent line and is announced by name ("Pane 2 of
  4") to assistive technology. *Acceptance:* in a 2 × 2 grid, ⌘4 focuses the
  bottom right pane and typing goes into its active tab; the neighbour
  shortcut to the left focuses the bottom left one.
- **FR-27** — A tab keeps its live state when it moves between panes or a
  split is made or closed: a terminal keeps its shell and scrollback, an
  editor its unsaved edits and cursor, a browser its page, a chat its draft.
  *Acceptance:* the existing terminal-keeps-its-shell test passes in a three-
  pane layout; an edited file moved to a new bottom pane still shows its
  unsaved change.

## Non-functional requirements

- **NFR-1 — Smoothness.** Panning and zooming a 500-task graph, and dragging
  the minimap's rectangle, run at 60 frames per second on an Apple-silicon
  Mac: in a performance trace of a 5-second pan, at least 95 % of frames
  take under 16.7 ms. Pan and zoom do not re-run the layout. Dragging a
  divider or a tab over panes is equally smooth with six panes open,
  including terminals.
- **NFR-2 — No silent dependency.** No new third-party dependency, in the
  frontend or in Go, unless its PR names it and says why (the project's rule
  for `go.mod` applies to `package.json` too). None is expected: the layout
  is in-house (`graphLayout`) and the dashboard's pan/zoom is ~60 lines.
- **NFR-3 — Bundle budget.** The desktop's main entry stays within
  `desktop/frontend/scripts/chunk-budget.mjs` (at most 10 KB gzipped over its
  baseline). If the canvas, the minimap or the pane grid need more, they load
  lazily with the page that uses them, as the Quality page does (#893), and
  the PR states the cost.
- **NFR-4 — Accessibility.** Every control has an accessible name (zoom in,
  zoom out, fit, 100 %, minimap, hide minimap, each divider); the canvas
  says its zoom level when it changes; the minimap is not the only way to
  navigate (FR-8). Drop targets — tree folders and pane zones — carry their
  state for assistive technology while a drag is over them, and a drop's
  outcome is announced (the toast is a live region). Nothing is told by
  colour alone (the drop highlight also has an outline). Every drag in this
  PRD has a keyboard equivalent (FR-8, FR-17, FR-23, FR-25, FR-26).
- **NFR-5 — Languages.** Every string added — controls, hints, toasts, the
  conflict dialog, menu items, announcements — exists in English, Spanish
  and Portuguese (`desktop/frontend/src/i18n/parts/`), and counts and
  percentages follow the window's language.
- **NFR-6 — No data lost by a move.** A move never removes the source before
  the destination is complete: within one filesystem it is a rename; across
  filesystems inside a folder (a mount) it is a full copy, then the source
  is removed. If the app quits or the server connection drops in the middle
  of a drop, every item is either at its old path or at its new one, never
  at neither, and never half at the target in place of a complete original;
  when the connection comes back the tree re-reads and the outcome of each
  item is shown (FR-18). A copy interrupted mid-way leaves the source intact
  and no partial item under the final name.
- **NFR-7 — Confinement.** A move or copy stays inside the project's folder,
  under the same confinement as the existing operations (`Admit`,
  `CleanRel`): no path outside the root, no following a symlink out of it.
- **NFR-8 — Saved state never breaks the window.** A saved graph view or
  pane layout that is missing, from an older version or unreadable is
  ignored (Fit; one pane) — never an error or an empty window. Saved state
  stays on this Mac.
- **NFR-9 — Tests.** Each FR has a test that fails without it (review
  checklist rule 24): vitest for the canvas, the tree and the panes in
  `desktop/frontend`; Go tests for the move and its conflict handling in the
  local and remote workspace. `make test`, `make lint` and the desktop CI job
  stay green.

## Assumptions

Decisions taken in this PRD, each open to challenge. Those marked
*(maintainer)* are the user's, of 2026-12-18; the rest are this PRD's.

- **Miro-like canvas** — drag to pan, wheel and pinch to zoom, +, −, Fit,
  100 %, a minimap that navigates. *(maintainer)*
- **Both graphs** — the task graph and the CI jobs graph get the canvas.
  *(maintainer)*
- **View remembered per project and per graph**, restored on return.
  *(maintainer)* Kept on this Mac across restarts; the CI view is per
  workflow file, since each workflow is its own graph.
- **Zoom bounds** align with the dashboard (`GraphPage.tsx`: 0.25–3) with one
  difference: the lower bound drops below 25 % when Fit needs it, so Fit
  always shows the whole of a large graph.
- **Fit fits both dimensions**, unlike the dashboard's fit-to-width, because
  the canvas has no scrollbar to reach what is left out.
- **A drag starting on a card pans** (cards cannot be moved, editing is a
  non-goal); a click without movement still selects.
- **Two-finger swipe pans, pinch and mouse wheel zoom** *(maintainer,
  resolving 0.1's open question 1)*, as in Miro and Figma (FR-3, FR-28).
  WebKit gives no field that says "trackpad", so the split between a swipe
  and a mouse wheel is a heuristic; its failure mode is a mouse wheel that
  pans vertically, and ⌘/Ctrl + wheel is the zoom that always works.
- **Conflicts, undo and moves as written** *(maintainer)*: Keep both,
  Replace (to the Trash; not on server folders) and Skip; no undo; plain
  filesystem moves, not `git mv`.
- **CI page wheel** (FR-9): wheel zooms a CI graph only once it is clicked or
  focused, so a page of stacked graphs still scrolls; the task graph fills
  its view and takes the wheel at once.
- **Drag to move, no confirmation, ⌥ copies, ⌘/⇧-click multi-select, works
  on server folders.** *(maintainer)*
- **Conflict rule** (FR-15): ask, Keep both by default with Paste's naming,
  Replace sends the old item to the Trash, Skip; Replace is not offered on a
  server folder because the Trash binding is this Mac's only
  (`files_ops.go:136`).
- **Folder into itself or a descendant is refused** before anything changes.
- **Plain filesystem move, not `git mv`.** Git tracks content, not moves;
  Source Control shows the old path deleted and the new one untracked until
  both are staged, exactly as after a Finder move or a terminal `mv`, and
  folders outside a repository work the same way. `git mv` would also stage
  the change, which the operator did not ask for.
- **Undo is a non-goal** (see *Non-goals*); moving back is one drag or one
  Cut/Paste, a replaced item is in the Trash.
- **Keyboard alternative is in scope** as Cut/Copy/Paste (FR-17), the
  pattern Finder and VS Code use.
- **Moves stay within one folder's tree**; across projects or hosts is a
  non-goal, consistent with Paste.
- **Tab drop zones on four edges with an overlay, unlimited nested panes,
  empty panes close, resizable dividers, layout persisted, ⌘\ and Close
  split keep working, keyboard focus between panes.** *(maintainer)*
- **The layout is global, not per project**: the middle is one set of tabs
  from every folder (a tab carries its own root), so it is kept for the
  window as a whole, like today's `orch.split` ratio.
- **Layout persistence is the shape only** *(maintainer, resolving 0.1's
  open question 2)*: the split tree and its proportions are kept; on
  restart only server terminals return to their pane, other tabs are
  dropped and empty panes collapse (FR-24). Restoring every tab kind is a
  non-goal. A consequence, stated so it is not a surprise: without server
  terminals the saved shape collapses to one pane.
- **A pane waiting for a server terminal stays until the server connects
  or fails** *(maintainer, 2026-12-18)*: the one exception to FR-22 (ARCH
  007 D18).
- **⌘\ always splits** (FR-25): with N panes it no longer toggles; closing
  is the strip's Close split, as in VS Code.
- **Focus shortcuts**: ⌘1–⌘9 (unused in the window today) for pane N; the
  neighbour-pane chord is the architecture's to pick, avoiding the
  window's, Monaco's and the terminal's existing bindings.
- **Minimum pane size** is today's `SPLIT_MIN` (240 px) in each direction
  the split divides.

## Open questions

None. The two questions of version 0.1 were decided by the maintainer on
2026-12-18 and are recorded under *Assumptions* (trackpad swipe pans; the
layout keeps its shape only).

## Milestones

Each milestone becomes one phase in `orch-spec`: M1 → **F18**, M2 → **F19**,
M3 → **F20** (F12–F14 exist on another branch, F15–F17 are PRD 006's).

- **M1 — Graph canvas**: FR-1, FR-2, FR-3, FR-4, FR-5, FR-6, FR-7, FR-8,
  FR-9, FR-28. The task graph and each CI jobs graph pan, zoom, fit and
  show a minimap, by mouse, trackpad and keyboard, and each comes back where
  the operator left it.
- **M2 — File tree drag and drop**: FR-10, FR-11, FR-12, FR-13, FR-14,
  FR-15, FR-16, FR-17, FR-18, FR-19. Files and folders move (or copy with
  ⌥) by drag or Cut/Paste, one or many, locally and on servers, with clashes
  asked about and open tabs following.
- **M3 — Split panes**: FR-20, FR-21, FR-22, FR-23, FR-24, FR-25, FR-26,
  FR-27. Tabs dropped on any edge build a grid of panes that resize, close
  when empty and keep their tabs alive; the shape, with the server terminals
  in it, comes back after a restart.
