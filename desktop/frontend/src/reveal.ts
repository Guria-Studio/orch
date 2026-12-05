// One-shot "land on this line" for a tab (C10). A search result opens a file
// tab and asks it to reveal the match; the editor (or the instant-open preview)
// takes it. F3.5 completes this module (clamping, preview scroll) and tests it.

export type Reveal = { line: number; column?: number; length?: number };

const pending = new Map<string, Reveal>();
const listeners = new Map<string, Set<(r: Reveal) => void>>();

/** Asks the tab with `key` to reveal `r`: delivered to a subscriber now, else kept for the next peek/take. */
export function requestReveal(key: string, r: Reveal): void {
  const subs = listeners.get(key);
  if (subs && subs.size > 0) {
    for (const fn of [...subs]) fn(r);
    return;
  }
  pending.set(key, r);
}

/** The pending reveal, left in place. */
export function peekReveal(key: string): Reveal | undefined {
  return pending.get(key);
}

/** The pending reveal, consumed. */
export function takeReveal(key: string): Reveal | undefined {
  const r = pending.get(key);
  pending.delete(key);
  return r;
}

/** Subscribes to reveals requested from now on; returns the unsubscribe. */
export function onReveal(key: string, fn: (r: Reveal) => void): () => void {
  let subs = listeners.get(key);
  if (!subs) listeners.set(key, (subs = new Set()));
  subs.add(fn);
  return () => {
    subs.delete(fn);
    if (subs.size === 0 && listeners.get(key) === subs) listeners.delete(key);
  };
}

/** Where a reveal lands in a file of `lineCount` lines: lines and columns count from 1; a line past the end goes to the last line, a column past the line's end to its end (no error). */
export function clampReveal(pos: Reveal, lineCount: number, lineLength: (line: number) => number): Reveal {
  const line = Math.min(Math.max(1, Math.floor(pos.line)), Math.max(1, lineCount));
  const end = lineLength(line) + 1;
  const column = Math.min(Math.max(1, Math.floor(pos.column ?? 1)), end);
  const length = pos.length === undefined ? undefined : Math.min(Math.max(0, pos.length), end - column);
  return { line, column, length };
}

/** The scrollTop that centres `line` (from 1) in a viewport `viewport` px tall; `top` is the padding above the first line (Monaco's padding.top). */
export function previewScrollTop(line: number, lineHeight = 20, viewport: number, top = 0): number {
  return Math.max(0, top + (line - 1) * lineHeight + lineHeight / 2 - viewport / 2);
}
