// When the window was last visible, per project base (api.ts's projectBase),
// to tell that the person was away. One localStorage entry holds every base, so
// a removed project leaves no key behind: past LAST_SEEN_MAX the oldest go, and
// a listed project is never the oldest.

export const LAST_SEEN_KEY = "orch.lastSeen";
export const LAST_SEEN_MAX = 200;
const AWAY_MS = 10 * 60_000;
const EVERY_MS = 30_000;

type Store = Pick<Storage, "getItem" | "setItem">;

// What this run wrote, so a storage that refuses writes (full) does not keep an
// old time and announce an absence every time it is read.
const written = new WeakMap<Store, Map<string, number>>();

function defaultStore(): Store | null {
  try {
    return globalThis.localStorage ?? null;
  } catch {
    return null;
  }
}

function read(store: Store): Map<string, number> {
  try {
    const doc: unknown = JSON.parse(store.getItem(LAST_SEEN_KEY) ?? "{}");
    if (typeof doc !== "object" || doc === null || Array.isArray(doc)) return new Map();
    return new Map(Object.entries(doc).filter((e): e is [string, number] => Number.isFinite(e[1]) && (e[1] as number) > 0));
  } catch {
    return new Map();
  }
}

/**
 * Records that the window is visible now for these projects, and returns, for
 * each that was last seen 10 minutes ago or more, when that was. A project seen
 * for the first time, or with a time ahead of the clock, is not in it. Reading
 * and writing are one call, so no writer can lose an absence before it is read:
 * the caller must keep what it is given.
 */
export function seen(bases: readonly string[], now = Date.now(), store: Store | null = defaultStore()): Map<string, number> {
  const since = new Map<string, number>();
  if (!store) return since;
  const all = read(store);
  let mine = written.get(store);
  if (!mine) written.set(store, (mine = new Map()));
  for (const [base, at] of mine) all.set(base, at);
  for (const base of bases) {
    const last = all.get(base);
    if (last !== undefined && now - last >= AWAY_MS) since.set(base, last);
    all.set(base, now);
    mine.set(base, now);
  }
  const kept = [...all].sort((a, b) => b[1] - a[1]).slice(0, LAST_SEEN_MAX);
  try {
    store.setItem(LAST_SEEN_KEY, JSON.stringify(Object.fromEntries(kept)));
  } catch {
    // blocked or full: `written` still holds this run's times
  }
  return since;
}

type Doc = Pick<Document, "visibilityState" | "addEventListener" | "removeEventListener">;

/**
 * Keeps the times of these projects: now and every 30 s while the window is
 * visible, and as it is hidden or shown. onAway gets what seen() found, when it
 * found something. Returns the stop. Call again when the list of bases changes.
 */
export function watchLastSeen(
  bases: readonly string[],
  onAway: (since: Map<string, number>) => void,
  { doc = document, store = defaultStore() }: { doc?: Doc; store?: Store | null } = {},
): () => void {
  const tick = () => {
    const since = seen(bases, Date.now(), store);
    if (since.size > 0) onAway(since);
  };
  const visible = () => doc.visibilityState === "visible";
  if (visible()) tick();
  const timer = setInterval(() => visible() && tick(), EVERY_MS);
  doc.addEventListener("visibilitychange", tick);
  return () => {
    clearInterval(timer);
    doc.removeEventListener("visibilitychange", tick);
  };
}
