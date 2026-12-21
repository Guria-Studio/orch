import { useSyncExternalStore } from "react";
import { Projects } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { projectBase } from "./api";
import type { CLISpend, CLIUsage } from "./models";
import type { Quota } from "./shell/Usage";

// The window's one source of quota and spend: the CLIs' usage (CLIUsage), the
// pay-per-token spend (UsageSpend) and every local project's /api/quota. The
// Usage panel and the status bar subscribe; neither reads by itself. The store
// polls only while someone is subscribed. Loaders are injected so tests need
// no Go side (the way remoteFolders.ts does it).

// Settings tells the store to reread after a ring is switched on or off.
export const USAGE_PREFS_EVENT = "orch:usage-prefs";

const EVERY = 60_000;

export type UsageSnapshot = {
  local: CLIUsage[]; // Projects.CLIUsage, as is
  spend: CLISpend[]; // Projects.UsageSpend, as is
  quotas: Quota[]; // mergeQuotas of every project's /api/quota
  readAt: number; // ms; 0 before the first read
  reading: boolean; // a read is in flight
};

export type UsageLoaders = {
  cliUsage: () => Promise<CLIUsage[] | null>;
  usageSpend: () => Promise<CLISpend[] | null>;
  quota: (projectId: string) => Promise<Quota[]>; // [] on any failure
};

export type UsageStore = {
  get(): UsageSnapshot;
  subscribe(listener: () => void): () => void; // first subscriber starts the 60 s timer, last one stops it
  setProjects(ids: readonly string[]): void; // a changed set triggers a read
  refresh(): Promise<void>; // coalesced; one in flight at most
  reveal(cli: string): void; // asks the Usage panel to show this CLI
  pendingReveal(): string | null;
  takeReveal(): string | null; // returns and clears
};

// The newest report per backend across projects; a window whose reset has
// passed since it was reported is empty again.
export function mergeQuotas(lists: Quota[][], now: number): Quota[] {
  const latest = new Map<string, Quota>();
  for (const q of lists.flat()) {
    const prev = latest.get(q.backend);
    if (!prev || (Date.parse(q.seen_at) || 0) > (Date.parse(prev.seen_at) || 0)) latest.set(q.backend, { ...q, disabled: q.disabled || !!prev?.disabled });
    else if (q.disabled) prev.disabled = true;
  }
  return [...latest.values()]
    .map((q) => ({ ...q, windows: q.windows.map((w) => (w.resets_at && w.resets_at * 1000 < now ? { ...w, utilization: 0 } : w)) }))
    .sort((a, b) => a.backend.localeCompare(b.backend));
}

const EMPTY: UsageSnapshot = { local: [], spend: [], quotas: [], readAt: 0, reading: false };

// Each loader is caught on its own: one failing leaves the others.
const safe = async <T>(load: () => Promise<T[] | null>): Promise<T[]> => {
  try {
    return (await load()) ?? [];
  } catch {
    return [];
  }
};

export function createUsageStore(load: UsageLoaders, opts: { every?: number; now?: () => number } = {}): UsageStore {
  const every = opts.every ?? EVERY;
  const now = opts.now ?? Date.now;
  const listeners = new Set<() => void>();
  let snap: UsageSnapshot = EMPTY;
  let ids: string[] = [];
  let timer: ReturnType<typeof setInterval> | null = null;
  let lastRead: number | null = null;
  let inflight: Promise<void> | null = null;
  let again = false; // the project set changed while a read was in flight
  let pending: string | null = null;

  const emit = () => listeners.forEach((l) => l());
  const set = (patch: Partial<UsageSnapshot>) => {
    snap = { ...snap, ...patch };
    emit();
  };

  const read = async () => {
    do {
      again = false;
      const mine = ids;
      set({ reading: true });
      const [local, spend, lists] = await Promise.all([safe(load.cliUsage), safe(load.usageSpend), Promise.all(mine.map((id) => safe(() => load.quota(id))))]);
      const at = now();
      lastRead = at;
      set({ local, spend, quotas: mergeQuotas(lists, at), readAt: at, reading: false });
    } while (again);
  };

  const refresh = () => {
    inflight ??= read().finally(() => {
      inflight = null;
    });
    return inflight;
  };

  if (typeof globalThis.addEventListener === "function") globalThis.addEventListener(USAGE_PREFS_EVENT, () => void refresh());

  return {
    get: () => snap,
    subscribe(listener) {
      listeners.add(listener);
      if (listeners.size === 1) {
        timer = setInterval(() => void refresh(), every);
        if (lastRead === null || now() - lastRead >= every) void refresh();
      }
      return () => {
        listeners.delete(listener);
        if (listeners.size === 0 && timer !== null) {
          clearInterval(timer);
          timer = null;
        }
      };
    },
    setProjects(next) {
      const sorted = [...new Set(next)].sort();
      if (sorted.length === ids.length && sorted.every((id, i) => id === ids[i])) return;
      ids = sorted;
      if (inflight) again = true;
      else void refresh();
    },
    refresh,
    reveal(cli) {
      pending = cli;
      emit();
    },
    pendingReveal: () => pending,
    takeReveal() {
      const p = pending;
      pending = null;
      return p;
    },
  };
}

const quota = (id: string): Promise<Quota[]> =>
  fetch(`${projectBase({ project_id: id })}/api/quota`)
    .then((r) => (r.ok ? (r.json() as Promise<{ providers?: Quota[] }>) : null))
    .then((b) => b?.providers ?? [])
    .catch(() => [] as Quota[]);

export const usageStore = createUsageStore({ cliUsage: () => Projects.CLIUsage(), usageSpend: () => Projects.UsageSpend(), quota });

const noSubscription = () => () => {};
const empty = () => EMPTY;

/** The shared usage snapshot. enabled=false subscribes to nothing and reads EMPTY. */
export function useUsage(enabled = true, store: UsageStore = usageStore): UsageSnapshot {
  return useSyncExternalStore(enabled ? store.subscribe : noSubscription, enabled ? store.get : empty);
}
