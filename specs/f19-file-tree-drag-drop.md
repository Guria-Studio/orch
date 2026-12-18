---
type: spec
project_id: orch
phase: 19
version: 0.1
depends_on:
  - docs/prd/007-workspace-interactions.md
  - docs/arch/007-workspace-interactions.md
  - docs/arch/002-remote-workspace.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-18
title: Desktop workspace interactions — file tree drag and drop
---

# F19 — Desktop workspace: file tree drag and drop

Milestone M2 of `docs/prd/007-workspace-interactions.md` (FR-10..FR-19;
NFR-3, NFR-4, NFR-5, NFR-6, NFR-7, NFR-9), built as
`docs/arch/007-workspace-interactions.md` lays it out (C8–C15, C21;
decisions D7–D14, D21, D22; *Work breakdown* F19). In the file tree, a file
or folder dragged onto a folder moves there; ⌥ copies; ⌘-click and ⇧-click
select several; ⌘X/⌘C/⌘V do the same from the keyboard; a name clash asks
Keep both, Replace or Skip; it all works in a folder on a server; open tabs
follow what moved.

Rules every task here follows (the arch's *Interfaces*):

- **One batch call (D7).** Every move or copy goes through
  `Files.Transfer(root, req)` → `workspace.Files.Transfer` → on a server,
  `files.Transfer` over the wire. The types are *Interfaces › C8* exactly;
  never a per-item call from the page.
- **Conflicts are a preflight (D8).** A call with an unresolved conflict
  does nothing and returns every conflict; the page asks, then calls again
  with `Resolve`.
- **Nothing is lost (D9, NFR-6).** A move is one `Root.Rename` per item;
  copies and cross-device moves go through a staging name and remove the
  source last; Replace sends the existing entry to the Trash first. On a
  server folder Replace is not offered (no Trash binding there).
- **Confinement (NFR-7).** One `Admit` per batch, `CleanRel` on every path;
  a symlink is moved as a link and never followed.
- **Plain filesystem moves (D11)**, never `git mv`. No undo (PRD non-goal).
- **Codes.** Seam errors are `workspace.Coded` (`files.into_itself`,
  `files.not_a_folder`, `files.no_items`, `files.replace_unsupported`,
  `files.symlink_not_copied`, `files.vanished`, `files.same_folder`), each
  with a `code.files.*` string, all added by F19.1.T2;
  `TestSeamCodesAreTranslated` checks them.
- **Words** in en, es and pt in `src/i18n/parts/files.ts`, all added by
  F19.1.T2; later tasks only use them (NFR-5).
- **Bindings.** Regenerate with `wails3 generate bindings -clean=true -ts -i`
  from `desktop/` and commit `desktop/frontend/bindings/`; never by hand.
- **Budget (D21).** The tree and the transfer client are in the main entry;
  the conflict dialog is lazy. The main entry stays within
  `scripts/chunk-budget.mjs`'s limit (maintainer, 2026-12-18): a task that
  goes over moves code to a lazy chunk first; the limit is raised only in a
  PR that says why.
- **Tests.** Test-first (review checklist rule 24): each task's tests are
  written and seen failing before the code. Go: `t.TempDir()` roots; the
  server path through the daemon's test host as
  `internal/workspace/daemon/files_remote_test.go` does; no `time.Sleep`.
  TS: vitest with jsdom, bindings mocked, fake timers. Every component test
  asserts accessible names (NFR-4).

Checks. Go: `go test ./internal/workspace/... -race` and `cd desktop && go
test ./...`; `make lint`. Frontend: `cd desktop/frontend && pnpm typecheck
&& pnpm test && pnpm lint`. A task that touches the main entry (marked
below) also passes the CI budget step, `cd desktop/frontend && pnpm build &&
node scripts/chunk-budget.mjs`, and states the main entry's delta in its PR.

No browser E2E package (a Wails window, as in F1–F18).

Order: F19.1.T1, then F19.1.T2; then F19.2.T1, F19.3.T1, F19.4.T1,
F19.4.T2 and F19.5.T1 in parallel; F19.2.T2 after F19.2.T1, F19.3.T2 after
F19.3.T1.

## F19.1 — Package: skeleton

### F19.1.T1 — The Transfer seam end to end, one item at a time

Add `Transfer` to `workspace.Files` (`internal/workspace/workspace.go`) and
the types `Resolution`, `TransferRequest`, `TransferResult`,
`TransferConflict`, `TransferItem` to `internal/workspace/types_files.go`,
exactly as *Interfaces › C8* fixes them (C8; D7).

`local.Files.Transfer` in `internal/workspace/local/files_transfer.go`, for
now: one `Admit`; `CleanRel` the items and `Dir`; an empty `Items` is
`files.no_items`; a `Dir` that is not a folder is `files.not_a_folder
{path}`; an item that is `Dir` or above it is `files.into_itself {name}`;
then, for a request of **one item, a move, no clash**, `Root.Rename` into
`Dir` and an `Items` entry `{from, to, status: "moved"}`. Anything else
(several items, `Copy`, a clash) answers a plain, uncoded
`errors.New("transfer: not implemented yet")` until F19.2.T1 — say so in a
comment.

The wire: `wire.MethodFilesTransfer = "files.Transfer"` in `wire/methods.go`
(params `{root, req}`); the daemon handler through `filesCall` in
`daemon/handlers_files.go`, running `f.Transfer` with
`context.WithoutCancel(ctx)` (D10) and a comment saying why; the remote
client's `Transfer` in `remote/files.go`; `unfilled.Transfer` in
`remote/unfilled.go`. The desktop binding `Files.Transfer(root, req)` in
`desktop/files_ops.go`: a server folder → `h.Files().Transfer`, a local one
→ `f.localFiles(tdir).Transfer` with the same Trash directory `Files.Trash`
uses (`trashDir()`) (C11). Regenerate the bindings. FR-10, FR-14; NFR-7;
D7, D10.

Done when: these tests pass —
in `internal/workspace/local/files_transfer_test.go`: moving `a.txt` into
`docs/` leaves `docs/a.txt` and no `a.txt` and reports `moved`; `docs/`
into `docs/sub/` is `files.into_itself`; a `Dir` that is a file is
`files.not_a_folder`; `../x` as an item is refused by `CleanRel`;
in `internal/workspace/daemon/files_remote_test.go` (a new test function):
the same move on a server folder through the test host leaves the file
moved on the server's disk;
in `desktop/files_test.go` (a new test function): `Files.Transfer` on a
local root moves the file.
`TestSeamCodesAreTranslated` is not run green here (the strings come in
F19.1.T2); every other existing Go test passes.

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: A new method through the seam, the wire, the daemon, the client and a binding, following existing patterns; standard tier.
- **Dependencies**:
- **Files**:
  - `internal/workspace/workspace.go`
  - `internal/workspace/types_files.go`
  - `internal/workspace/local/files_transfer.go`
  - `internal/workspace/local/files_transfer_test.go`
  - `internal/workspace/wire/methods.go`
  - `internal/workspace/daemon/handlers_files.go`
  - `internal/workspace/daemon/files_remote_test.go`
  - `internal/workspace/remote/files.go`
  - `internal/workspace/remote/unfilled.go`
  - `desktop/files_ops.go`
  - `desktop/files_test.go`
  - `desktop/frontend/bindings/`

### F19.1.T2 — Drop a row on a folder: the page's thin path

The page side of the slice (C12, C13 groundwork, C15 groundwork; D7, D13).

`src/fileTransfer.ts` with the types and functions of *Interfaces › C12*:
`normalize` and `refusal` implemented; `moves` implemented;
`transfer(root, req, ask, remote)` calling the binding, calling `ask` when
the result has conflicts and calling again with its answers, and returning
`{ pending: req }` when the call fails with the connection's error
(`isOffline`-style check on the coded error the router returns for a lost
server; find it in `src/servers.ts`/`src/coded.ts`). `summary` and
`reconcile` live in `src/fileTransferReport.ts`, created here as stubs
together with the one call the tree makes after a transfer:

    export type ReportDeps = { list(root: string, rel: string): Promise<Entry[]>; refresh(): void };
    export function reportTransfer(
      root: string,
      outcome: { result: TransferResult } | { pending: TransferRequest },
      copy: boolean,
      deps: ReportDeps,
    ): (() => Promise<void>) | undefined; // a pending outcome returns its resume

whose stub toasts a plain success and returns `undefined`; F19.4.T2 fills
that file. FileTree keeps the resumes it gets in a ref and runs them (then
drops them) when its root's server is connected again — the effect on
`guard("save").ok` turning true. `src/shell/files/ConflictDialog.tsx` is created as a stub
exporting `askConflicts(conflicts, remote): Promise<Record<string,
Resolution>>` that answers `skip` for every conflict; F19.4.T1 fills it.

In `shell/Files.tsx`: rows' `dragstart` also sets `application/x-orch-files`
with `{ root, items: [path] }` (keeping the composer's path drag, FR-19) and
records the items in a tree-level ref; folder rows, file rows (their
folder) and the tree background accept a drop of that MIME from the same
root; the drop is refused while the server is offline (the existing
`remoteGuard`), and when `refusal` says so (no call, a warning toast for
`into_itself` and `root`, nothing for `same_folder`); otherwise
`transfer(root, { items, dir, copy: false }, askConflicts, remote)`, then
`reportTransfer`, then both folders re-read (`dropped` bump for the
destination, and the source's parent), the destination opened, and
`onMoved(root, moves(result))` called. `FileTree` gains
`onMoved?: (root: string, moves: Move[]) => void`; `RightSidebar` passes it
from App; App's handler is a no-op that F19.5.T1 fills.

Add every word of the phase to `src/i18n/parts/files.ts` in en, es and pt:
toasts (moved / copied one item, N items, M of N with failures, nothing to
do), the refusals, the conflict dialog (title, both names, Keep both,
Replace, Skip, Apply to all), Cut, the hover hint, the reconcile report,
the "row selected" announcement, and `code.files.*` for every code in the
rules above. FR-10, FR-13, FR-19; NFR-5; D13. Touches the main entry.

Done when: these tests pass —
in `src/fileTransfer.test.ts`: `normalize(["a", "a/b", "c", "c"])` is
`["a", "c"]`; `refusal(["docs"], "docs/sub")` is `into_itself`;
`refusal(["docs/a.txt"], "docs")` is `same_folder`; `refusal([""], "x")` is
`root`; `transfer` with a result holding conflicts calls `ask` and calls the
binding again with its answers; a binding rejecting with the lost-server
error returns `{ pending }`;
in `src/shell/Files.dnd.test.tsx`: dragging `notes.md` onto the `docs` row
calls `Files.Transfer(root, { items: ["notes.md"], dir: "docs", copy:
false })`, re-lists `docs` and calls `onMoved` with `notes.md → docs/notes.md`;
dropping `docs` on `docs/sub` calls nothing and shows the refusal; dropping
with the server offline calls nothing; a drop from the tree never calls `Files.Import`; dragging a row still sets
the composer's path drag; with `reportTransfer` mocked to return a resume
for a pending outcome, the resume runs once when the root's server turns
connected and not before.
`go test ./internal/workspace/...` passes, `TestSeamCodesAreTranslated`
included. The CI budget step passes.

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: The tree's drag and drop wiring plus the phase's words; standard tier with the contracts fixed.
- **Dependencies**: F19.1.T1
- **Files**:
  - `desktop/frontend/src/fileTransfer.ts`
  - `desktop/frontend/src/fileTransfer.test.ts`
  - `desktop/frontend/src/fileTransferReport.ts`
  - `desktop/frontend/src/shell/files/ConflictDialog.tsx`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/Files.dnd.test.tsx`
  - `desktop/frontend/src/shell/RightSidebar.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/i18n/parts/files.ts`

## F19.2 — Package: transfer engine

### F19.2.T1 — Batches, copies and conflicts

Complete `local.Files.Transfer` within one filesystem (C9; D8, D9):
normalise the items (an item inside another selected item is dropped,
duplicates once); an item already in `Dir` is `skipped` with
`files.same_folder`; the **preflight**: every item whose name exists in
`Dir` and has no `Resolve` entry becomes a `TransferConflict` (with both
kinds) and, if there is any, return them all and touch nothing. Then each
item in order: `skip` → `skipped`; `keep_both` → the first free name by
Paste's `copyName` ("name copy.ext", "name copy 2.ext"…); `replace` → the
existing entry to the Trash through the local Trash with
`Options.TrashDir` (`Replaced: true`), and with no `TrashDir` the item is
`failed` with `files.replace_unsupported`; a folder replaces a folder whole.
A move is `Root.Rename`. A copy (`Copy: true`) copies under a staging name
`.<name>.orch-partial-<8 hex>` in `Dir` with Paste's rules (symlinks inside
a folder left out and listed in `Skipped`, a symlink itself `failed` with
`files.symlink_not_copied`), then renames it to the final name; on any
failure the staging entry is removed. An item gone since the preflight is
`failed` with `files.vanished`. The context is checked between items only;
the items not reached are not in `Items`. Batches on one root are
serialised by a per-root mutex (`internal/workspace/local/transfer_lock.go`),
so a second batch on the daemon waits for the first. Remove the "not implemented yet" path. FR-11, FR-12, FR-15, FR-18; NFR-6, NFR-7; D8,
D9.

Done when: these tests pass in
`internal/workspace/local/files_transfer_test.go` (new test functions) —
three files move in one call and three `moved` items come back in order;
`a` and `a/b` selected move `a` once; a clash with no resolution returns
one conflict and leaves both files untouched; `keep_both` leaves `a.txt`
and `a copy.txt`, and with `a copy.txt` taken, `a copy 2.txt`; `replace`
puts the old `a.txt` in the trash directory and the dropped content at
`a.txt`; `replace` without `TrashDir` fails that item with
`files.replace_unsupported` and moves the others; `skip` leaves the item;
`Copy` of a folder copies it whole, leaves the source, and lists a symlink
inside it in `Skipped`; a symlink item copied fails with
`files.symlink_not_copied`, moved succeeds as a link; an item deleted
between preflight and its turn is `files.vanished`; two concurrent batches
on one root do not interleave (the second's preflight sees the first's
result).

- **Model**: claude/opus
- **Estimate**: 6h
- **Reason**: A data path where a mistake loses files; premium tier.
- **Dependencies**: F19.1.T2
- **Files**:
  - `internal/workspace/local/files_transfer.go`
  - `internal/workspace/local/files_transfer_test.go`
  - `internal/workspace/local/transfer_lock.go`

### F19.2.T2 — Cross-device moves and interruption safety

Make `local.Files.Transfer` safe where a rename cannot be atomic (C9; D9,
D10; NFR-6, NFR-7). A move whose `Root.Rename` fails with `EXDEV` (a mount
inside the folder) falls back to F19.2.T1's staged copy, then removes the
source only once the final rename succeeded; the rename is called through a
package-level function variable so tests can inject `EXDEV`. A copy (or a
staged move) whose context is cancelled mid-item, or whose writer fails,
removes its staging entry and leaves the source as it was. A symlink item
pointing outside the root is moved as a link and never followed; copying a
folder never follows a symlink inside it. Add a test on the daemon path
that a batch keeps running when its caller's context is cancelled (the
handler's `WithoutCancel`, D10).

Done when: these tests pass —
in `internal/workspace/local/files_transfer_exdev_test.go`: with the rename
injected to fail `EXDEV`, moving `big/` copies it, renames it into place and
removes the source, and the result says `moved`; with `EXDEV` and a writer
that fails half-way, the source is intact and neither `big` nor any
`.big.orch-partial-*` exists in `Dir`; a context cancelled during a copy
leaves no staging entry and the source intact; a symlink to `/etc` moved
into `links/` is a symlink at `links/` pointing at `/etc` and nothing under
`/etc` was read;
in `internal/workspace/daemon/files_remote_test.go` (a new test function):
cancelling the client's call after the handler started still leaves every
item moved on the server.

- **Model**: claude/opus
- **Estimate**: 4h
- **Reason**: Failure-path engineering on a file-moving data path; premium tier.
- **Dependencies**: F19.2.T1
- **Files**:
  - `internal/workspace/local/files_transfer.go`
  - `internal/workspace/local/files_transfer_exdev_test.go`
  - `internal/workspace/daemon/files_remote_test.go`

## F19.3 — Package: selection, keyboard and drag feedback

### F19.3.T1 — Multi-select and keyboard navigation in the tree

`src/shell/files/selection.ts` (C13; D12): `type Selection = { paths:
Set<string>; anchor: string }` and a pure reducer — `click(path)` selects
one and sets the anchor; `toggle(path)` (⌘-click) adds or removes and sets
the anchor; `range(path, order)` (⇧-click) selects every path of `order`
between the anchor and `path`; `clear()`. The visible order is the tree's
`[data-tree-row]` elements in document order (D12), read at click time.
In `shell/Files.tsx`: every row carries `data-tree-row` and `aria-selected`;
the tree is a `role="tree"` with rows `role="treeitem"` (folders with
`aria-expanded`); a plain click still opens a file (and selects it), a
⌘-click or ⇧-click does not open; ↑/↓ move a roving focus through the
visible rows, → opens a folder, ← closes it or moves to its parent, Enter
opens a file; the selection is announced as "N selected" in a polite live
region. `selected` (the open file) keeps its own highlight. A drag that
starts on a selected row carries the whole selection (normalised), else
just that row, which becomes the selection. FR-12, FR-17 groundwork; NFR-4;
D12. Touches the main entry.

Done when: these tests pass —
in `src/shell/files/selection.test.ts`: click, toggle on and off, a range
down and up from the anchor, a range after a toggle uses the new anchor;
in `src/shell/Files.select.test.tsx`: ⌘-click `a.go`, `b.go` and `lib/`
gives three `aria-selected` rows and does not open a file; ⇧-click from
`a.go` to `c.go` selects the four rows between; a plain click selects one
and opens it; dragging one of three selected rows sets
`application/x-orch-files` with the three paths; ↓ ↓ Enter opens the second
file below; → on a closed folder opens it.
The CI budget step passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Selection state and tree keyboard semantics; standard tier.
- **Dependencies**: F19.1.T2
- **Files**:
  - `desktop/frontend/src/shell/files/selection.ts`
  - `desktop/frontend/src/shell/files/selection.test.ts`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/Files.select.test.tsx`

### F19.3.T2 — Drag feedback, ⌥ copy, and Cut / Copy / Paste

`src/shell/files/treeDrag.ts` (C13; D13): the drop target under the
pointer (a folder row, a file row's folder, the background's root), the
effect (`copy` while `altKey`, else `move`, re-read on every `dragover` so
pressing or releasing ⌥ mid-drag switches it, shown as `dropEffect` and a
"+" badge on the drag), the refusal check with `refusal()` before
highlighting (a refused target gets no highlight and `dropEffect = "none"`),
the highlight (outline and background, `aria-dropeffect` on the hovered
row), and a closed folder opening after 1 s of hover. In
`shell/Files.tsx`: the drop passes `copy` from the effect; ⌘X, ⌘C and ⌘V
on the focused tree (a `keydown` on the tree, never global): `clip`
becomes `{ root; items; cut }`, Paste into the focused folder (or a focused
file's folder) calls `transfer` with `copy: !cut` and the same refusals,
reports and re-reads as a drop, then clears a cut; Escape forgets a pending
cut; cut rows are dimmed until pasted; the menu gains Cut beside Copy, and
Copy, Cut and Paste act on the whole selection; Paste stays refused offline
(`MUTATING`). FR-11, FR-13, FR-17; NFR-4; D13. Touches the main entry.

Done when: these tests pass —
in `src/shell/files/treeDrag.test.ts`: a file row's target is its folder;
the background's is `""`; `altKey` gives `copy`; `docs` over `docs/sub` is
refused;
in `src/shell/Files.keys.test.tsx`: ⌥-dropping `src/` on `backup/` calls
`Transfer` with `copy: true`; hovering a closed folder for 1 s (fake timers)
opens it; a refused target has no highlight; select `a.go`, ⌘X, focus
`pkg/`, ⌘V calls `Transfer` with `{ items: ["a.go"], dir: "pkg", copy:
false }` and `a.go` is no longer dimmed afterwards; ⌘C then ⌘V calls it with
`copy: true`; Escape after ⌘X un-dims the row and ⌘V does nothing; the menu
has Cut; ⌘V with the server offline calls nothing.
The CI budget step passes.

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: Drag feedback and keyboard clipboard over the tree; standard tier.
- **Dependencies**: F19.3.T1
- **Files**:
  - `desktop/frontend/src/shell/files/treeDrag.ts`
  - `desktop/frontend/src/shell/files/treeDrag.test.ts`
  - `desktop/frontend/src/shell/Files.tsx`
  - `desktop/frontend/src/shell/Files.keys.test.tsx`

## F19.4 — Package: conflicts, results and reconnect

### F19.4.T1 — The conflict dialog

Fill `src/shell/files/ConflictDialog.tsx` (C14; D8, D21):
`askConflicts(conflicts, remote)` mounts the dialog lazily (the dialog body
in `src/shell/files/ConflictDialogView.tsx`, loaded with `import()` on first
use) and resolves to `Record<string, Resolution>`. One conflict at a time:
both names, whether each is a file or a folder, and the buttons Keep both
(focused by default), Replace (absent when `remote`), Skip; "Apply to all"
(a checkbox shown when more conflicts remain) answers the rest the same way;
Escape or closing the dialog answers `skip` for every conflict not yet
answered. `role="alertdialog"`, its name the conflict's sentence, focus
trapped and returned to the tree on close. FR-15; NFR-4, NFR-5; D8, D21.

Done when: these tests pass in `src/shell/files/ConflictDialog.test.tsx` —
one conflict answered Keep both resolves `{ "a.txt": "keep_both" }`; Replace
is not offered when `remote`; three conflicts with "Apply to all" and Skip on
the first resolve all three to `skip`; Escape on the second of three
resolves the first as answered and the other two `skip`; Keep both has the
focus when the dialog opens; the dialog's accessible name names both items.
The CI budget step passes, and the dialog body is not in the main entry
(`dist/app/assets/ConflictDialogView-*.js` exists).

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A modal with a small decision flow and a lazy chunk; standard tier.
- **Dependencies**: F19.1.T2
- **Files**:
  - `desktop/frontend/src/shell/files/ConflictDialog.tsx`
  - `desktop/frontend/src/shell/files/ConflictDialogView.tsx`
  - `desktop/frontend/src/shell/files/ConflictDialog.test.tsx`

### F19.4.T2 — Result toasts and the report after a lost connection

Fill `src/fileTransferReport.ts` (C12; D10): `summary(result, copy)` → the
toast's level, key and params: "Moved notes.md to docs", "Copied 3 items to
backup", "Moved 2 of 3 items; 1 failed: permission denied (c.txt)" (a
warning listing the failed names with their coded or plain reason), a
replaced item mentioned ("replaced, the old one is in the Trash"), skipped
symlinks counted. `reconcile(req, listings)`: for each item, `old` when its
name is still in its source folder's listing, `new` when a name of it (or
its "copy" variant) is in the destination's and not in the source's, else
`unknown`. `reportTransfer(root, outcome, deps)`: a result → the summary
toast; a `{ pending }` → a warning "Connection lost during the move; the
tree will show where each item is when <server> is back", then, the first
return a `resume` that FileTree runs when the server is connected again
(F19.1.T2 wired that); `resume` lists the source folders and the
destination with `deps.list`, toasts the reconciled report and calls
`deps.refresh()`. FR-18; NFR-6; D10.

Done when: these tests pass in `src/fileTransferReport.test.ts` — a
three-item move summarises as "Moved 3 items to pkg"; a result with one
failed item is a warning naming it and its reason; a replaced item is
mentioned; `reconcile` says `new` for an item no longer in its source and
present in the destination, `old` for one still in its source; a pending
outcome toasts the warning at once and returns a `resume`; running it lists
both folders once, toasts the reconciled report and calls `refresh` once.

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Pure reporting plus one subscription; standard tier.
- **Dependencies**: F19.1.T2
- **Files**:
  - `desktop/frontend/src/fileTransferReport.ts`
  - `desktop/frontend/src/fileTransferReport.test.ts`

## F19.5 — Package: tabs follow and docs

### F19.5.T1 — Open tabs follow a move, and the README

Tabs follow by re-keying (C15; D14). `retargetTab(t, root, moves)` in
`src/tabs.ts`: a `file` or `diff` tab of `root` whose path is a moved item
or under a moved folder gets the new path (other tabs are returned as the
same object). `rekey(l, fn)` in `src/panes.ts` (today's two-pane `Layout`;
F20.1.T1 carries it into the pane tree): maps every tab, keys may change,
each pane's `active` follows its tab. `moveDraft(fromKey, toKey)` in
`src/editor.ts` moves an unsaved draft and keeps the dirty snapshot right.
In `shell/FileEditor.tsx`: save Monaco's view state (`saveViewState()`) on
unmount into a module map keyed by tab key and restore it on mount
(`restoreViewState`), with `moveViewState(fromKey, toKey)` exported from
`src/editor.ts`. App's `onMoved` (the no-op F19.1.T2 left) applies
`retargetTab` through `rekey` and moves each changed key's draft and view
state. A tab whose file a Replace sent to the Trash keeps its key and shows
the existing "file is gone" state. Add the tree's drag and drop, ⌥ copy,
multi-select, Cut/Copy/Paste, the conflict choices and "no undo; Replace
uses the Trash" to `desktop/README.md`. FR-16; D14. Touches the main entry.

Done when: these tests pass —
in `src/tabs.test.ts`: a file tab `src/a.go` with the move `src → pkg/src`
becomes `pkg/src/a.go`; a diff tab under it follows; a tab of another root
is the same object; a tab outside the moved folder is the same object;
in `src/App.follow.test.tsx`: with `src/a.go` open and edited but unsaved,
the tree reporting `src → pkg/src` retitles the tab `a.go` with path
`pkg/src/a.go`, keeps it dirty and active, and ⌘S writes `pkg/src/a.go`
(mocked `Files.Write` called with that path); a copy (no `moves`) changes no
tab; switching to another tab and back restores the editor's cursor line.
The CI budget step passes.

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: State re-keying across tabs, drafts and the editor; standard tier.
- **Dependencies**: F19.1.T2
- **Files**:
  - `desktop/frontend/src/tabs.ts`
  - `desktop/frontend/src/tabs.test.ts`
  - `desktop/frontend/src/panes.ts`
  - `desktop/frontend/src/editor.ts`
  - `desktop/frontend/src/shell/FileEditor.tsx`
  - `desktop/frontend/src/App.tsx`
  - `desktop/frontend/src/App.follow.test.tsx`
  - `desktop/README.md`
