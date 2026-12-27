import type { Terminal } from "@xterm/xterm";

/**
 * What keeps a terminal's selection there, and true, until it is copied:
 *
 *   - xterm.js drops it each time the program sets its mouse mode, even to the
 *     one it has, which full-screen programs do on every redraw or resize
 *     (SelectionService.disable, there for a drag that would be the program's:
 *     here a drag selects, terminalMouse.ts).
 *   - it is a range of cells, not their text: what is written over it would be
 *     what ⌘C copies. A selection whose text changes is dropped instead.
 */
export function keepSelection(t: Terminal): { all(): void; forget(): void; dispose(): void } {
  // Not public API: xterm.js has no option for it (5.5.0; the test fails if it moves).
  const service = (t as unknown as { _core?: { _selectionService?: { disable(): void; _enabled: boolean } } })._core?._selectionService;
  if (service) service.disable = () => void (service._enabled = false);

  let seen = ""; // the text as it was selected; "" while there is none to hold it to
  const hold = () => void (seen = t.getSelection());
  const changed = t.onSelectionChange(hold);
  // A drag fires that event only when its range differs from the last one it
  // fired: the release says it every time.
  window.addEventListener("mouseup", hold, true);
  const check = () => {
    if (!seen || !t.hasSelection() || t.getSelection() === seen) return;
    seen = "";
    t.clearSelection();
  };
  const parsed = t.onWriteParsed(check);
  const resized = t.onResize(check);
  return {
    // All of the terminal: it grows with the output, and that is what was asked.
    all() {
      t.selectAll();
      seen = "";
    },
    forget: () => void (seen = ""),
    dispose() {
      window.removeEventListener("mouseup", hold, true);
      changed.dispose();
      parsed.dispose();
      resized.dispose();
    },
  };
}
