// Text a chat code block sends to a terminal tab (Send to terminal, Run),
// held by the tab's id (Tab.id, the key tabs.ts already tracks terminals by)
// until its view writes it: the shell may still be opening, and only the view
// knows its pty id and whether the shell turned on bracketed paste.
export type CodeInput = { text: string; run: boolean };

const pending = new Map<string, CodeInput[]>();
const watchers = new Map<string, Set<() => void>>();

/** Queues input for the terminal tab tabId and wakes its view. */
export function post(tabId: string, input: CodeInput): void {
  pending.set(tabId, [...(pending.get(tabId) ?? []), input]);
  watchers.get(tabId)?.forEach((fn) => fn());
}

export function hasInput(tabId: string): boolean {
  return (pending.get(tabId)?.length ?? 0) > 0;
}

/** The tab's queued input, in order, removed from the queue. */
export function take(tabId: string): CodeInput[] {
  const out = pending.get(tabId) ?? [];
  pending.delete(tabId);
  return out;
}

/** Calls fn whenever input is posted to tabId; the returned function stops it and forgets what is still queued (the tab closed). */
export function watch(tabId: string, fn: () => void): () => void {
  const set = watchers.get(tabId) ?? new Set();
  set.add(fn);
  watchers.set(tabId, set);
  return () => {
    set.delete(fn);
    if (set.size === 0) {
      watchers.delete(tabId);
      pending.delete(tabId);
    }
  };
}
