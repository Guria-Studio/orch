// Loading a lazy chunk (the file editor's Monaco) ahead of need: one shared
// load for the prefetch and the lazy() that renders it, and the prefetch held
// until the window is idle after startup.

// One load shared by every caller. A failed one is forgotten, so the next
// call (a retry, or the real open after a failed prefetch) loads again.
export function onceLoader<T>(load: () => Promise<T>): () => Promise<T> {
  let pending: Promise<T> | null = null;
  return () => {
    if (!pending) {
      const p = load();
      pending = p;
      p.catch(() => {
        if (pending === p) pending = null;
      });
    }
    return pending;
  };
}

// What whenIdle needs from window; requestIdleCallback is missing in
// WKWebView (Safari), so it may be absent.
export type IdleHost = {
  requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number;
  cancelIdleCallback?: (id: number) => void;
  setTimeout: (cb: () => void, ms: number) => number;
  clearTimeout: (id: number) => void;
};

// Without an idle signal, this long after startup is taken as idle; with one,
// it is also the most it waits.
export const IDLE_DELAY_MS = 2000;

// Runs fn once the window is idle (or after IDLE_DELAY_MS where it cannot
// tell); returns what cancels it.
export function whenIdle(fn: () => void, host: IdleHost = window): () => void {
  if (host.requestIdleCallback) {
    const id = host.requestIdleCallback(() => fn(), { timeout: IDLE_DELAY_MS });
    return () => host.cancelIdleCallback?.(id);
  }
  const id = host.setTimeout(fn, IDLE_DELAY_MS);
  return () => host.clearTimeout(id);
}
