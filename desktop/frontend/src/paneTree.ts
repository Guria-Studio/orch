// The middle of the window as a tree of panes (arch 007 C16, D15, D19): a leaf
// holds tabs, a split lays its children out in a row (side by side) or a column
// (stacked) with fractional sizes. A tab lives in exactly one leaf, so tabKey
// stays unique across the tree. Pure: every function returns a new Layout.
import { closeTab, openTab, replaceTab, tabKey, type Tab } from "./tabs";

export type Axis = "row" | "column"; // row: side by side; column: stacked
export type Edge = "left" | "right" | "top" | "bottom";
export type Leaf = { kind: "leaf"; id: string; tabs: Tab[]; active: string };
export type Split = { kind: "split"; id: string; axis: Axis; sizes: number[]; children: Node[] }; // sizes sum to 1, at least 2 children
export type Node = Leaf | Split;
export type Layout = { root: Node; focus: string; next: number }; // focus: a leaf id; next: id counter ("p<n>")

export { neighbour, focusTarget } from "./paneFocus";

export const EMPTY: Layout = { root: { kind: "leaf", id: "p0", tabs: [], active: "" }, focus: "p0", next: 1 };

/** Every leaf, in reading order: top to bottom, left to right. */
export function leaves(l: Layout): Leaf[] {
  return leavesOf(l.root);
}

function leavesOf(n: Node): Leaf[] {
  return n.kind === "leaf" ? [n] : n.children.flatMap(leavesOf);
}

export const focusedPane = (l: Layout): Leaf => {
  const all = leaves(l);
  return all.find((p) => p.id === l.focus) ?? all[0];
};
export const allTabs = (l: Layout): Tab[] => leaves(l).flatMap((p) => p.tabs);

/** The id of the leaf holding the tab with key, or null. */
export function paneOf(l: Layout, key: string): string | null {
  return leaves(l).find((p) => p.tabs.some((t) => tabKey(t) === key))?.id ?? null;
}

// ---- helpers ---------------------------------------------------------------

// n with the node whose id is id replaced by fn(it) (null removes nothing: fn must return a node).
function mapNode(n: Node, id: string, fn: (x: Node) => Node): Node {
  if (n.id === id) return fn(n);
  if (n.kind === "leaf") return n;
  let changed = false;
  const children = n.children.map((c) => {
    const m = mapNode(c, id, fn);
    if (m !== c) changed = true;
    return m;
  });
  return changed ? { ...n, children } : n;
}

const mapLeaf = (l: Layout, id: string, fn: (p: Leaf) => Leaf): Layout => {
  const root = mapNode(l.root, id, (x) => (x.kind === "leaf" ? fn(x) : x));
  return root === l.root ? l : { ...l, root };
};

// The split holding the node id directly, and its index there.
function parentOf(n: Node, id: string): { parent: Split; index: number } | null {
  if (n.kind === "leaf") return null;
  const index = n.children.findIndex((c) => c.id === id);
  if (index >= 0) return { parent: n, index };
  for (const c of n.children) {
    const found = parentOf(c, id);
    if (found) return found;
  }
  return null;
}

const equalSizes = (n: number): number[] => Array.from({ length: n }, () => 1 / n);

// Removes the tab with key from whichever leaf holds it; returns it too.
function take(l: Layout, key: string): { layout: Layout; tab: Tab; from: string } | null {
  const from = paneOf(l, key);
  if (from === null) return null;
  const tab = leaves(l)
    .find((p) => p.id === from)!
    .tabs.find((t) => tabKey(t) === key)!;
  return { layout: mapLeaf(l, from, (p) => ({ ...p, ...closeTab(p, key) })), tab, from };
}

// ---- prune -----------------------------------------------------------------

type Sized = { node: Node; size: number };

function pruneNode(n: Node): Node | null {
  if (n.kind === "leaf") return n.tabs.length ? n : null;
  // An empty child gives its share to the previous sibling, else to the next.
  const kept: Sized[] = [];
  let carry = 0;
  n.children.forEach((c, i) => {
    const m = pruneNode(c);
    const size = n.sizes[i] ?? 0;
    if (!m) {
      if (kept.length) kept[kept.length - 1].size += size;
      else carry += size;
      return;
    }
    kept.push({ node: m, size: size + carry });
    carry = 0;
  });
  if (kept.length === 0) return null;
  if (kept.length === 1) return kept[0].node;
  // A split nested in one of the same axis is merged into it.
  const flat: Sized[] = [];
  for (const k of kept) {
    if (k.node.kind === "split" && k.node.axis === n.axis) {
      const inner = k.node;
      inner.children.forEach((c, i) => flat.push({ node: c, size: k.size * inner.sizes[i] }));
    } else flat.push(k);
  }
  const total = flat.reduce((a, k) => a + k.size, 0);
  const sizes = total > 0 ? flat.map((k) => k.size / total) : equalSizes(flat.length);
  return { ...n, sizes, children: flat.map((k) => k.node) };
}

/**
 * An empty leaf is removed and its share goes to its previous sibling (the next
 * when it is first); a split left with one child is replaced by it; a split
 * nested in one of the same axis is merged into it. The last leaf is never
 * removed. A focus that was removed moves to the nearest leaf that is left.
 */
export function prune(l: Layout): Layout {
  const before = leaves(l);
  const root = pruneNode(l.root);
  if (root === l.root) return l;
  if (!root) {
    const keep = before.find((p) => p.id === l.focus) ?? before[0];
    return { ...l, root: { ...keep, tabs: [], active: "" }, focus: keep.id };
  }
  const after = leavesOf(root);
  if (after.some((p) => p.id === l.focus)) return { ...l, root };
  const at = before.findIndex((p) => p.id === l.focus);
  const alive = new Set(after.map((p) => p.id));
  const near =
    before
      .slice(0, Math.max(at, 0))
      .reverse()
      .find((p) => alive.has(p.id)) ?? before.slice(at + 1).find((p) => alive.has(p.id)) ?? after[0];
  return { ...l, root, focus: near.id };
}

// ---- tabs ------------------------------------------------------------------

/** Opens t: in the leaf already holding its key (focused, brought forward), else in the focused leaf. */
export function open(l: Layout, t: Tab): Layout {
  const id = paneOf(l, tabKey(t)) ?? focusedPane(l).id;
  const next = mapLeaf(l, id, (p) => ({ ...p, ...openTab(p, t) }));
  return { ...next, focus: id };
}

/** Closes the tab with key in whichever leaf holds it; a leaf left empty is pruned. */
export function close(l: Layout, key: string): Layout {
  const t = take(l, key);
  return t ? prune(t.layout) : l;
}

/** Puts t where the tab with key was, in its leaf (focused); else opens t. */
export function replace(l: Layout, key: string, t: Tab): Layout {
  const id = paneOf(l, key);
  if (id === null) return open(l, t);
  const next = mapLeaf(l, id, (p) => ({ ...p, ...replaceTab(p, key, t) }));
  return { ...next, focus: id };
}

/** Makes key leaf's active tab and focuses that leaf. */
export function activate(l: Layout, leaf: string, key: string): Layout {
  if (!leaves(l).some((p) => p.id === leaf)) return l;
  const next = mapLeaf(l, leaf, (p) => ({ ...p, active: key }));
  return { ...next, focus: leaf };
}

export function focusPane(l: Layout, leaf: string): Layout {
  return l.focus !== leaf && leaves(l).some((p) => p.id === leaf) ? { ...l, focus: leaf } : l;
}

/** The focused leaf's next (dir 1) or previous tab made active, wrapping. */
export function cycle(l: Layout, dir: 1 | -1): Layout {
  const p = focusedPane(l);
  const n = p.tabs.length;
  if (!n) return l;
  const i = p.tabs.findIndex((t) => tabKey(t) === p.active);
  return activate(l, p.id, tabKey(p.tabs[(i + dir + n) % n]));
}

/** Every tab, in every leaf, through fn (its key must not change). */
export function mapTabs(l: Layout, fn: (t: Tab) => Tab): Layout {
  return { ...l, root: mapAll(l.root, (p) => ({ ...p, tabs: p.tabs.map(fn) })) };
}

function mapAll(n: Node, fn: (p: Leaf) => Leaf): Node {
  return n.kind === "leaf" ? fn(n) : { ...n, children: n.children.map((c) => mapAll(c, fn)) };
}

/**
 * Every tab, in every leaf, through fn, whose key may change (a file moved):
 * each leaf's active follows its tab. Should two tabs come out with one key the
 * first stays, as a key is unique across the leaves.
 */
export function rekey(l: Layout, fn: (t: Tab) => Tab): Layout {
  const seen = new Set<string>();
  const root = mapAll(l.root, (p) => {
    const at = p.tabs.findIndex((t) => tabKey(t) === p.active);
    const mapped = p.tabs.map(fn);
    const active = at < 0 ? p.active : tabKey(mapped[at]);
    const tabs = mapped.filter((t) => {
      const k = tabKey(t);
      if (seen.has(k)) return false;
      seen.add(k);
      return true;
    });
    return { ...p, tabs, active: tabs.some((t) => tabKey(t) === active) ? active : tabs.length ? tabKey(tabs[tabs.length - 1]) : "" };
  });
  return prune({ ...l, root });
}

// ---- splits ----------------------------------------------------------------

const axisOf = (edge: Edge): Axis => (edge === "left" || edge === "right" ? "row" : "column");

/**
 * The tab key moves to a new leaf on edge of leaf, focused. When key is that
 * leaf's only tab the leaf keeps it and the new leaf opens blank. A split
 * toward the parent's own axis inserts a sibling beside leaf and makes the
 * children equal (D15); otherwise leaf becomes a new split of two at 50/50.
 */
export function splitAt(l: Layout, leaf: string, edge: Edge, key: string, blank: Tab): Layout {
  const target = leaves(l).find((p) => p.id === leaf);
  const from = paneOf(l, key);
  if (!target || from === null) return l;
  let work = l;
  let tab = blank;
  if (!(from === leaf && target.tabs.length === 1)) {
    const t = take(l, key)!;
    work = t.layout;
    tab = t.tab;
  }
  const fresh: Leaf = { kind: "leaf", id: `p${l.next}`, tabs: [tab], active: tabKey(tab) };
  const splitId = `s${l.next}`;
  const axis = axisOf(edge);
  const before = edge === "left" || edge === "top";
  const root = mapNode(work.root, leaf, (n) => ({
    kind: "split",
    id: splitId,
    axis,
    sizes: [0.5, 0.5],
    children: before ? [fresh, n] : [n, fresh],
  }));
  const at = parentOf(work.root, leaf);
  let placed: Node = root;
  if (at && at.parent.axis === axis) {
    // Beside the leaf in its own row/column, not nested.
    const children = [...at.parent.children];
    children.splice(at.index + (before ? 0 : 1), 0, fresh);
    placed = mapNode(work.root, at.parent.id, () => ({ ...at.parent, children, sizes: equalSizes(children.length) }));
  }
  return prune({ root: placed, focus: fresh.id, next: l.next + 1 });
}

/** The tab key moves into leaf (a drop on its centre), active and focused there. */
export function moveInto(l: Layout, leaf: string, key: string): Layout {
  if (!leaves(l).some((p) => p.id === leaf)) return l;
  const from = paneOf(l, key);
  if (from === null) return l;
  if (from === leaf) return activate(l, leaf, key);
  const t = take(l, key)!;
  const next = mapLeaf(t.layout, leaf, (p) => ({ ...p, ...openTab(p, t.tab) }));
  return prune({ ...next, focus: leaf });
}

/** ⌘\: the focused leaf's active tab moves to a new leaf on its right. Nothing with no tab. */
export function split(l: Layout, blank: Tab): Layout {
  const p = focusedPane(l);
  if (!p.tabs.length) return l;
  const tab = p.tabs.find((t) => tabKey(t) === p.active) ?? p.tabs[p.tabs.length - 1];
  return splitAt(l, p.id, "right", tabKey(tab), blank);
}

/** Closes leaf: its tabs join, after theirs, the leaf that inherits its space (D19); that leaf is focused. */
export function closeSplit(l: Layout, leaf: string): Layout {
  const at = parentOf(l.root, leaf);
  if (!at) return l;
  const { parent, index } = at;
  const sibling = index > 0 ? parent.children[index - 1] : parent.children[1];
  const near = leavesOf(sibling);
  const heir = index > 0 ? near[near.length - 1] : near[0];
  const gone = leavesOf(parent).find((p) => p.id === leaf)!;
  let next = mapLeaf(l, leaf, (p) => ({ ...p, tabs: [], active: "" }));
  next = mapLeaf(next, heir.id, (p) => ({
    ...p,
    tabs: [...p.tabs, ...gone.tabs],
    active: l.focus === leaf && gone.active ? gone.active : p.active,
  }));
  return prune({ ...next, focus: heir.id });
}

/** The tab key to the next leaf in reading order, wrapping; with one leaf it splits right. */
export function moveToNext(l: Layout, key: string, blank: Tab): Layout {
  const from = paneOf(l, key);
  if (from === null) return l;
  const all = leaves(l);
  if (all.length === 1) return splitAt(l, from, "right", key, blank);
  const i = all.findIndex((p) => p.id === from);
  return moveInto(l, all[(i + 1) % all.length].id, key);
}

/** Split id's sizes set (normalised to sum 1); ignored when they do not fit its children. */
export function setSizes(l: Layout, splitId: string, sizes: number[]): Layout {
  const total = sizes.reduce((a, s) => a + s, 0);
  let ok = false;
  const root = mapNode(l.root, splitId, (n) => {
    if (n.kind !== "split" || n.children.length !== sizes.length) return n;
    if (!sizes.every((s) => Number.isFinite(s) && s > 0) || !(total > 0)) return n;
    ok = true;
    return { ...n, sizes: sizes.map((s) => s / total) };
  });
  return ok ? { ...l, root } : l;
}
