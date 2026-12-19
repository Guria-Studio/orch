// What the graph canvas remembers per graph (docs/arch/007-workspace-interactions.md,
// C5; D3). One localStorage entry holds every graph's view, keyed by the
// graph's identity, capped at MAX_VIEWS with the least recently used dropped.
// Everything read is untrusted: a missing, foreign or corrupt entry, or a
// store that throws (private mode, a full quota), means "no view" and never
// an exception (NFR-8).

export type SavedView = { z: number; cx: number; cy: number };

export const taskGraphKey = (projectBase: string) => `tasks:${projectBase}`;
export const ciGraphKey = (projectBase: string, workflowFile: string) => `ci:${projectBase}:${workflowFile}`;

export const GRAPH_VIEWS_KEY = "orch.graphViews";
export const MAX_VIEWS = 200;

type Entry = SavedView & { t: number };
type Doc = { v: 1; views: Record<string, Entry> };

const isNum = (n: unknown): n is number => typeof n === "number" && Number.isFinite(n);

function validEntry(e: unknown): e is Entry {
  if (typeof e !== "object" || e === null) return false;
  const o = e as Record<string, unknown>;
  return isNum(o.z) && o.z > 0 && isNum(o.cx) && isNum(o.cy) && isNum(o.t);
}

function defaultStore(): Storage | null {
  try {
    return globalThis.localStorage ?? null;
  } catch {
    return null;
  }
}

// The document as stored, or an empty one when it cannot be trusted. Entries
// that fail validation are left out rather than failing the whole read.
function readDoc(store: Storage): Doc {
  const empty: Doc = { v: 1, views: {} };
  let raw: string | null;
  try {
    raw = store.getItem(GRAPH_VIEWS_KEY);
  } catch {
    return empty;
  }
  if (raw === null) return empty;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null) return empty;
    const p = parsed as { v?: unknown; views?: unknown };
    if (p.v !== 1 || typeof p.views !== "object" || p.views === null || Array.isArray(p.views)) return empty;
    const views: Record<string, Entry> = {};
    for (const [k, e] of Object.entries(p.views)) if (validEntry(e)) views[k] = { z: e.z, cx: e.cx, cy: e.cy, t: e.t };
    return { v: 1, views };
  } catch {
    return empty;
  }
}

function writeDoc(store: Storage, doc: Doc): void {
  try {
    store.setItem(GRAPH_VIEWS_KEY, JSON.stringify(doc));
  } catch {
    // quota or a blocked store: the view is simply not remembered
  }
}

const newest = (doc: Doc) => Object.values(doc.views).reduce((m, e) => Math.max(m, e.t), 0);

// A strictly increasing stamp: two saves in one millisecond still order.
const stamp = (doc: Doc) => Math.max(Date.now(), newest(doc) + 1);

export function loadView(key: string, store: Storage | null = defaultStore()): SavedView | null {
  if (!store || key === "") return null;
  try {
    const doc = readDoc(store);
    const e = doc.views[key];
    if (!e) return null;
    // Used, so it counts as recent: it must outlive views nobody opens.
    doc.views[key] = { ...e, t: stamp(doc) };
    writeDoc(store, doc);
    return { z: e.z, cx: e.cx, cy: e.cy };
  } catch {
    return null;
  }
}

export function saveView(key: string, v: SavedView, store: Storage | null = defaultStore()): void {
  if (!store || key === "") return;
  try {
    if (!isNum(v.z) || v.z <= 0 || !isNum(v.cx) || !isNum(v.cy)) return;
    const doc = readDoc(store);
    doc.views[key] = { z: v.z, cx: v.cx, cy: v.cy, t: stamp(doc) };
    const keys = Object.keys(doc.views);
    if (keys.length > MAX_VIEWS) {
      keys.sort((a, b) => doc.views[a].t - doc.views[b].t);
      for (const k of keys.slice(0, keys.length - MAX_VIEWS)) delete doc.views[k];
    }
    writeDoc(store, doc);
  } catch {
    // never throws (NFR-8)
  }
}
