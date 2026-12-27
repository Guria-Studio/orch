// The mouse in a terminal whose program has asked for it (claude, codex,
// opencode, vim, tmux). xterm.js would give it every press, so a drag selected
// nothing unless ⌥ was held, which nothing said. Here a press is held until it
// is known what it is, and then replayed to xterm:
//
//   - a drag selects, as with no program in the way (⌘C copies it);
//   - a click goes to the program, press and release together, on release;
//   - a double or triple click selects the word or the line (its first click
//     has already gone to the program);
//   - with ⌥ held, everything goes to the program, without the ⌥.
//
// The wheel and the other buttons are not touched. A held press the program
// never saw leaves no half click behind.

/** How far a press moves before it is a drag, in px. */
export const DRAG_PX = 4;

export type MouseTerm = {
  modes: { mouseTrackingMode: string };
  hasSelection(): boolean;
  focus(): void;
};

export function installTerminalMouse(box: HTMLElement, term: MouseTerm, mac = navigator.platform.startsWith("Mac")): () => void {
  const win = box.ownerDocument.defaultView!;
  const replayed = new WeakSet<Event>();
  let held: { down: MouseEvent; target: EventTarget } | null = null;
  let option: EventTarget | null = null; // ⌥ held at the press: where its events go
  const tracked = () => term.modes.mouseTrackingMode !== "none";

  const replay = (type: string, from: MouseEvent, target: EventTarget, forced: boolean) => {
    const e = new win.MouseEvent(type, {
      bubbles: true,
      cancelable: true,
      composed: true,
      detail: from.detail,
      screenX: from.screenX,
      screenY: from.screenY,
      clientX: from.clientX,
      clientY: from.clientY,
      button: from.button,
      buttons: type === "mouseup" ? 0 : 1,
      ctrlKey: from.ctrlKey,
      metaKey: from.metaKey,
      // What xterm takes as "select, whatever the program asked": ⌥ on a Mac
      // (macOptionClickForcesSelection), ⇧ elsewhere.
      altKey: forced && mac,
      shiftKey: forced && !mac,
    });
    replayed.add(e);
    target.dispatchEvent(e);
  };
  const swallow = (e: MouseEvent) => {
    e.stopPropagation();
    e.preventDefault();
  };

  const move = (e: MouseEvent) => {
    if (replayed.has(e)) return;
    // The button is up and its release never came (let go outside the window,
    // over a system dialog, in another app): a held press is dropped, and the
    // program, which did get an ⌥ one, gets its release.
    if (e.buttons === 0) {
      if (option) replay("mouseup", e, option, false);
      return release();
    }
    if (option) {
      swallow(e);
      replay("mousemove", e, option, false);
    } else if (held) {
      if (Math.hypot(e.clientX - held.down.clientX, e.clientY - held.down.clientY) < DRAG_PX) return swallow(e);
      const { down, target } = held;
      release();
      replay("mousedown", down, target, true); // this move goes on, and extends the selection
    }
  };
  const up = (e: MouseEvent) => {
    if (replayed.has(e) || e.button !== 0) return;
    if (option) {
      const target = option;
      swallow(e);
      release();
      replay("mouseup", e, target, false);
    } else if (held) {
      const { down, target } = held;
      release();
      replay("mousedown", down, target, false); // this release goes on, to the program
    }
  };
  const release = () => {
    held = null;
    option = null;
    win.removeEventListener("mousemove", move, true);
    win.removeEventListener("mouseup", up, true);
  };

  const down = (e: MouseEvent) => {
    if (replayed.has(e) || e.button !== 0 || !tracked() || !e.target) return;
    release();
    swallow(e);
    term.focus();
    if (e.altKey) {
      option = e.target;
      replay("mousedown", e, e.target, false);
    } else if (e.detail >= 2) {
      replay("mousedown", e, e.target, true);
      return;
    } else {
      held = { down: e, target: e.target };
    }
    win.addEventListener("mousemove", move, true);
    win.addEventListener("mouseup", up, true);
  };
  // A program that follows the pointer (any-event tracking) is told of every
  // move, which xterm.js counts as input and drops the selection for.
  const hover = (e: MouseEvent) => {
    if (e.buttons === 0 && term.modes.mouseTrackingMode === "any" && term.hasSelection()) e.stopPropagation();
  };

  box.addEventListener("mousedown", down, true);
  box.addEventListener("mousemove", hover, true);
  return () => {
    release();
    box.removeEventListener("mousedown", down, true);
    box.removeEventListener("mousemove", hover, true);
  };
}
