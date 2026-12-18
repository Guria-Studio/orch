// The browser tab's own back/forward list. The iframe's history is out of
// reach once a page is cross-origin, so the tab keeps the addresses it was
// sent to (typed, picked, or opened from the file tree). Pure, so it is
// tested without a window.

export type BrowserHistory = { stack: string[]; index: number };

export const MAX_HISTORY = 100;

export const start = (url: string): BrowserHistory => (url ? { stack: [url], index: 0 } : { stack: [], index: -1 });
export const current = (h: BrowserHistory): string => h.stack[h.index] ?? "";
export const canBack = (h: BrowserHistory) => h.index > 0;
export const canForward = (h: BrowserHistory) => h.index >= 0 && h.index < h.stack.length - 1;

// Goes to url: the entries after the current one are dropped, an address equal
// to the current one is not added again (the same object comes back), and the
// oldest entries go past MAX_HISTORY.
export function navigate(h: BrowserHistory, url: string): BrowserHistory {
  if (!url || url === current(h)) return h;
  const stack = [...h.stack.slice(0, h.index + 1), url].slice(-MAX_HISTORY);
  return { stack, index: stack.length - 1 };
}

export const back = (h: BrowserHistory): BrowserHistory => (canBack(h) ? { ...h, index: h.index - 1 } : h);
export const forward = (h: BrowserHistory): BrowserHistory => (canForward(h) ? { ...h, index: h.index + 1 } : h);

// A reload shows the current entry again: the list does not change.
export const reload = (h: BrowserHistory): BrowserHistory => h;

// The history of a tab, which an older tab (or a broken one) may not have:
// derived from its url unless what it carries agrees with it.
export function historyOf(tab: { url: string; history?: BrowserHistory }): BrowserHistory {
  const h = tab.history;
  if (h && Array.isArray(h.stack) && h.stack.length <= MAX_HISTORY && h.stack.every((s) => typeof s === "string") && Number.isInteger(h.index) && h.stack[h.index] === tab.url && tab.url) return h;
  return start(tab.url);
}
