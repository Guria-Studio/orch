// One-shot "land on this line" for a tab (C10). A search result opens a file
// tab and asks it to reveal the match; the editor (or the instant-open preview)
// takes it. F3.5 completes this module (clamping, preview scroll) and tests it.
//
// Every request counts, the last one wins, and one made before a view listens
// is kept for it. Monaco consumes them (takeReveal on mount, then onReveal);
// the preview only peeks, so it watches the pending one (watchReveal) and
// moves whenever its identity changes, leaving it for Monaco.

export type Reveal = { line: number; column?: number; length?: number };

/** A pending reveal with its identity: every request gets a new `seq`, so a
 * view that only peeks (the preview) tells a second request for the same line
 * from the one it already showed. */
export type PendingReveal = { readonly reveal: Reveal; readonly seq: number };

const pending = new Map<string, PendingReveal>();
const listeners = new Map<string, Set<(r: Reveal) => void>>();
const watchers = new Map<string, Set<() => void>>();
let seq = 0;

function subscribe<T>(map: Map<string, Set<T>>, key: string, fn: T): () => void {
  let subs = map.get(key);
  if (!subs) map.set(key, (subs = new Set()));
  subs.add(fn);
  return () => {
    subs.delete(fn);
    if (subs.size === 0 && map.get(key) === subs) map.delete(key);
  };
}

function changed(key: string): void {
  for (const fn of [...(watchers.get(key) ?? [])]) fn();
}

/** Asks the tab with `key` to reveal `r`: delivered to a subscriber now, else kept for the next peek/take (the last request wins). */
export function requestReveal(key: string, r: Reveal): void {
  seq++;
  const subs = listeners.get(key);
  if (subs && subs.size > 0) {
    for (const fn of [...subs]) fn(r);
    return;
  }
  pending.set(key, { reveal: r, seq });
  changed(key);
}

/** The pending reveal, left in place. */
export function peekReveal(key: string): Reveal | undefined {
  return pending.get(key)?.reveal;
}

/** The pending reveal with its identity, left in place: the same object until the next request or take. */
export function pendingReveal(key: string): PendingReveal | undefined {
  return pending.get(key);
}

/** The pending reveal, consumed. */
export function takeReveal(key: string): Reveal | undefined {
  const p = pending.get(key);
  if (!p) return undefined;
  pending.delete(key);
  changed(key);
  return p.reveal;
}

/** Subscribes to reveals requested from now on, consuming them; returns the unsubscribe. */
export function onReveal(key: string, fn: (r: Reveal) => void): () => void {
  return subscribe(listeners, key, fn);
}

/** Calls `fn` whenever the pending reveal of `key` changes (a new request is kept, or it is taken), without consuming it; returns the unsubscribe. */
export function watchReveal(key: string, fn: () => void): () => void {
  return subscribe(watchers, key, fn);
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
