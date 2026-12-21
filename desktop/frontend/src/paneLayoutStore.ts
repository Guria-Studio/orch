// The panes' shape remembered across launches (arch 007 C19, D18): saved to
// localStorage "orch.layout" with the server terminals in it, loaded on launch,
// and the leaves waiting for their server terminals held as pending.
import { useEffect, useMemo, useRef, useState, type Dispatch, type SetStateAction } from "react";
import { EMPTY, leaves, open, prune, setSizes, type Axis, type Layout, type Leaf, type Node } from "./paneTree";
import { initialServers, type ServersState } from "./servers";
import { restoreTabs } from "./remoteTabs";
import { remoteLabel } from "./terminalView";
import type { RemoteTab } from "./models";
import type { Tab } from "./tabs";

const LAYOUT_KEY = "orch.layout";
const SPLIT_KEY = "orch.split";
const SAVE_DELAY_MS = 500; // the debounce of a save after a layout change
const MAX_DEPTH = 12; // a shape deeper or wider than this is not one this app wrote
const MAX_LEAVES = 64;

/** The shape on disk: a leaf is the `remote` ids ("<server>:<session>") of its server terminals. */
export type Shape = { leaf: string[] } | { axis: Axis; sizes: number[]; children: Shape[] };

/** Leaf id → the remote ids of the server terminals it still waits for. */
export type Waiting = Record<string, string[]>;

// localStorage, or undefined where touching it throws (NFR-8: never fail on storage).
function defaultStore(): Storage | undefined {
  try {
    return globalThis.localStorage ?? undefined;
  } catch {
    return undefined;
  }
}

// ---- save ------------------------------------------------------------------

function shapeOf(n: Node, waiting: Waiting): Shape {
  if (n.kind === "split") return { axis: n.axis, sizes: n.sizes, children: n.children.map((c) => shapeOf(c, waiting)) };
  const ids = n.tabs.flatMap((t) => (t.kind === "terminal" && t.remote ? [t.remote] : []));
  for (const id of waiting[n.id] ?? []) if (!ids.includes(id)) ids.push(id);
  return { leaf: ids };
}

/** Writes the shape of l (and the terminals its leaves still wait for) to orch.layout; never throws. */
export function saveShape(l: Layout, store: Storage | undefined = defaultStore(), waiting: Waiting = {}): void {
  try {
    store?.setItem(LAYOUT_KEY, JSON.stringify({ v: 1, root: shapeOf(l.root, waiting) }));
  } catch {
    // a full or blocked store loses the memory, not the window
  }
}

// ---- load ------------------------------------------------------------------

const isShape = (x: unknown, depth: number, count: { n: number }): x is Shape => {
  if (depth > MAX_DEPTH || typeof x !== "object" || x === null) return false;
  const s = x as Record<string, unknown>;
  if (Array.isArray(s.leaf)) {
    count.n++;
    return count.n <= MAX_LEAVES && s.leaf.every((id) => typeof id === "string");
  }
  if (s.axis !== "row" && s.axis !== "column") return false;
  if (!Array.isArray(s.children) || !Array.isArray(s.sizes)) return false;
  if (s.children.length < 2 || s.children.length !== s.sizes.length) return false;
  if (!s.sizes.every((n) => typeof n === "number" && Number.isFinite(n) && n > 0)) return false;
  return s.children.every((c) => isShape(c, depth + 1, count));
};

// A placeholder held by the leaves to keep while prune runs: prune removes empty leaves, and a pending one is empty.
const HOLD: Tab = { kind: "setup" };

// l with the leaves in keep held through prune (so only the others go when empty), then emptied again.
function pruneKeeping(l: Layout, keep: Set<string>): Layout {
  const hold = (n: Node): Node =>
    n.kind === "split" ? { ...n, children: n.children.map(hold) } : keep.has(n.id) && !n.tabs.length ? { ...n, tabs: [HOLD], active: "setup" } : n;
  const release = (n: Node): Node =>
    n.kind === "split" ? { ...n, children: n.children.map(release) } : keep.has(n.id) && n.tabs.length === 1 && n.tabs[0] === HOLD ? { ...n, tabs: [], active: "" } : n;
  const p = prune({ ...l, root: hold(l.root) });
  return { ...p, root: release(p.root) };
}

type Loaded = { layout: Layout; waiting: Waiting };
const NOTHING: Loaded = { layout: EMPTY, waiting: {} };

/** The saved shape rebuilt with empty leaves; the leaves with no remote id are dropped at once. */
export function loadShape(store: Storage | undefined = defaultStore()): Loaded {
  let shape: unknown;
  try {
    const raw = store?.getItem(LAYOUT_KEY);
    if (!raw) return NOTHING;
    const saved = JSON.parse(raw) as { v?: unknown; root?: unknown };
    if (!saved || saved.v !== 1) return NOTHING;
    shape = saved.root;
  } catch {
    return NOTHING;
  }
  if (!isShape(shape, 0, { n: 0 })) return NOTHING;
  let next = 0;
  const waiting: Waiting = {};
  const build = (s: Shape): Node => {
    if ("leaf" in s) {
      const id = `p${next++}`;
      const ids = [...new Set(s.leaf)];
      if (ids.length) waiting[id] = ids;
      return { kind: "leaf", id, tabs: [], active: "" };
    }
    const id = `s${next++}`;
    const total = s.sizes.reduce((a, n) => a + n, 0);
    return { kind: "split", id, axis: s.axis, sizes: s.sizes.map((n) => n / total), children: s.children.map(build) };
  };
  const root = build(shape);
  const keep = Object.keys(waiting);
  if (!keep.length) return NOTHING;
  const first = leaves({ root, focus: "", next }).find((p) => waiting[p.id])!;
  const layout = pruneKeeping({ root, focus: first.id, next }, new Set(keep));
  const alive = new Set(leaves(layout).map((p) => p.id));
  for (const id of keep) if (!alive.has(id)) delete waiting[id];
  return { layout, waiting };
}

// The leaves that waiting belongs to, for the hook to pick up what initialLayout found.
const loadedWaiting = new WeakMap<Layout, Waiting>();

/** The layout the window starts from. */
export function initialLayout(store?: Storage): Layout {
  const { layout, waiting } = loadShape(store ?? defaultStore());
  if (Object.keys(waiting).length) loadedWaiting.set(layout, waiting);
  return layout;
}

// ---- orch.split ------------------------------------------------------------

/** The ratio today's layout saved in orch.split, when there is no orch.layout yet and it is in (0, 1); else null. */
export function legacyRatio(store: Storage | undefined = defaultStore()): number | null {
  try {
    if (!store || store.getItem(LAYOUT_KEY) !== null) return null;
    const raw = store.getItem(SPLIT_KEY);
    if (raw === null) return null;
    const n = Number(raw);
    return Number.isFinite(n) && n > 0 && n < 1 ? n : null;
  } catch {
    return null;
  }
}

/**
 * The first split made from one leaf takes ratio for its sizes, and orch.split
 * is removed (D18); any other change returns next as it is.
 */
export function migrateSplit(prev: Layout, next: Layout, ratio: number, store: Storage | undefined = defaultStore()): Layout {
  if (prev.root.kind !== "leaf" || next.root.kind !== "split" || next.root.children.length !== 2) return next;
  try {
    store?.removeItem(SPLIT_KEY);
  } catch {
    // the key stays; it is read again only while there is no orch.layout
  }
  return setSizes(next, next.root.id, [ratio, 1 - ratio]);
}

// ---- the hook --------------------------------------------------------------

export type LayoutMemory = {
  /** Leaf id → the name of the server whose terminals it waits for ("Waiting for <server>"). */
  pending: Record<string, string>;
  /** Where a restored server terminal goes: its saved pane, else where a tab opens. */
  place(l: Layout, t: Tab): Layout;
};

const idsOf = (l: Layout) => new Set(leaves(l).flatMap((p) => p.tabs.flatMap((t) => (t.kind === "terminal" && t.remote ? [t.remote] : []))));

const serverOf = (id: string) => (id.indexOf(":") > 0 ? id.slice(0, id.indexOf(":")) : id);

const LIVE = new Set(["connected", "connecting", "reconnecting"]);

export function useLayoutMemory(layout: Layout, setLayout: Dispatch<SetStateAction<Layout>>, ctx: { savedRemote: RemoteTab[]; servers: ServersState }): LayoutMemory {
  const { savedRemote, servers } = ctx;
  const [waiting, setWaiting] = useState<Waiting>(() => loadedWaiting.get(layout) ?? {});
  const waitingRef = useRef(waiting);
  waitingRef.current = waiting;
  // What the first render held: savedRemote and servers are "known" once they are another object.
  const first = useRef({ layout, waiting, saved: savedRemote });
  const ratio = useRef<number | null | undefined>(undefined);
  if (ratio.current === undefined) ratio.current = legacyRatio();
  const before = useRef(layout);

  // Terminals that attached leave the waiting list; those that never will (their
  // server removed, offline or failed) too, and a leaf left with nothing to wait
  // for and no tab closes (the maintainer's exception to FR-22, PRD v0.3).
  useEffect(() => {
    if (!Object.keys(waiting).length) return;
    const present = leaves(layout).map((p) => p.id);
    const held = idsOf(layout);
    const savedKnown = savedRemote !== first.current.saved;
    const serversKnown = servers !== initialServers;
    const saved = new Set(savedRemote.filter((t) => t.kind === "terminal").map((t) => `${t.server}:${t.session}`));
    const restorable = new Map(restoreTabs(savedRemote, servers).filter((r) => r.kind === "terminal").map((r) => [r.id, r]));
    const stateOf = (id: string) => servers.servers.find((s) => s.id === serverOf(id))?.state ?? "";
    const next: Waiting = {};
    for (const [leaf, ids] of Object.entries(waiting)) {
      if (!present.includes(leaf)) continue;
      const left = ids.filter((id) => {
        if (held.has(id)) return false;
        if (!savedKnown) return true;
        if (!saved.has(id)) return false;
        if (!serversKnown) return true;
        return restorable.has(id) && LIVE.has(stateOf(id));
      });
      if (left.length) next[leaf] = left;
    }
    const same = Object.keys(next).length === Object.keys(waiting).length && Object.entries(next).every(([k, v]) => waiting[k]?.length === v.length);
    if (same) return;
    setWaiting(next);
    const empty = leaves(layout).filter((p) => !p.tabs.length);
    if (empty.some((p) => !next[p.id])) setLayout((l) => pruneKeeping(l, new Set(Object.keys(next))));
  }, [layout, waiting, savedRemote, servers, setLayout]);

  // The first split made from one pane takes today's saved ratio (D18).
  useEffect(() => {
    const prev = before.current;
    before.current = layout;
    if (ratio.current === null || ratio.current === undefined || prev === layout) return;
    if (prev.root.kind !== "leaf" || layout.root.kind !== "split") return;
    const r = ratio.current;
    ratio.current = null;
    setLayout((l) => migrateSplit(prev, l, r));
  }, [layout, setLayout]);

  // Saved on every change, 500 ms after it; not while the window is still the one it started with.
  const latest = useRef({ layout, waiting });
  latest.current = { layout, waiting };
  useEffect(() => {
    const flush = () => saveShape(latest.current.layout, undefined, latest.current.waiting);
    if (layout === first.current.layout && waiting === first.current.waiting) return;
    const timer = setTimeout(flush, SAVE_DELAY_MS);
    window.addEventListener("pagehide", flush);
    return () => {
      clearTimeout(timer);
      window.removeEventListener("pagehide", flush);
    };
  }, [layout, waiting]);

  const pending = useMemo(() => {
    const out: Record<string, string> = {};
    for (const p of leaves(layout) as Leaf[]) {
      const ids = waiting[p.id];
      if (ids?.length && !p.tabs.length) out[p.id] = remoteLabel(serverOf(ids[0]), servers);
    }
    return out;
  }, [layout, waiting, servers]);

  const place = (l: Layout, t: Tab): Layout => {
    const id = t.kind === "terminal" ? t.remote : undefined;
    const target = id ? Object.entries(waitingRef.current).find(([leaf, ids]) => ids.includes(id) && leaves(l).some((p) => p.id === leaf))?.[0] : undefined;
    if (!target) return open(l, t);
    const placed = open({ ...l, focus: target }, t);
    return { ...placed, focus: leaves(l).some((p) => p.id === l.focus) ? l.focus : target }; // a restore does not steal the focus
  };

  return { pending, place };
}
