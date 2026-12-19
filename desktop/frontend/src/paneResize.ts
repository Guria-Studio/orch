// Resizing a divider (arch 007 C17): moves one boundary between two siblings
// and keeps every pane at least SPLIT_MIN px along the split's axis.
import { SPLIT_MIN, type Divider } from "./paneGeometry";
import { setSizes, type Axis, type Layout, type Node } from "./paneTree";

type Box = { w: number; h: number };

/** The least px a node needs along axis: a leaf SPLIT_MIN, a split the sum (its own axis) or the largest (the other). */
export function minSize(node: Node, axis: Axis): number {
  if (node.kind === "leaf") return SPLIT_MIN;
  const sizes = node.children.map((c) => minSize(c, axis));
  return node.axis === axis ? sizes.reduce((a, s) => a + s, 0) : Math.max(...sizes);
}

/** Where a divider may go, as fractions of the middle along its axis. start/extent: its split's own span; at: the line now; lo/hi: the bounds. */
export type DividerRange = { start: number; extent: number; at: number; lo: number; hi: number };

// The span (start and size along axis, as fractions of the middle) of the split id.
function spanOf(n: Node, id: string, start: number, extent: number, axis: Axis): { start: number; extent: number; node: Node } | null {
  if (n.kind === "leaf") return null;
  if (n.id === id) return { start, extent, node: n };
  let at = start;
  for (let i = 0; i < n.children.length; i++) {
    const size = n.axis === axis ? n.sizes[i] * extent : extent;
    const found = spanOf(n.children[i], id, n.axis === axis ? at : start, size, axis);
    if (found) return found;
    if (n.axis === axis) at += size;
  }
  return null;
}

/** The range of divider d in l, or null when its split is gone. A box of 0 px (not laid out yet) sets no minimum. */
export function dividerRange(l: Layout, d: Divider, box: Box): DividerRange | null {
  const span = spanOf(l.root, d.split, 0, 1, d.axis);
  if (!span || span.node.kind !== "split") return null;
  const { sizes, children } = span.node;
  const px = d.axis === "row" ? box.w : box.h;
  const before = sizes.slice(0, d.index).reduce((a, s) => a + s, 0);
  const pairStart = span.start + before * span.extent;
  const pairEnd = pairStart + (sizes[d.index] + sizes[d.index + 1]) * span.extent;
  const at = pairStart + sizes[d.index] * span.extent;
  if (!(px > 0)) return { start: span.start, extent: span.extent, at, lo: pairStart, hi: pairEnd };
  const lo = pairStart + minSize(children[d.index], d.axis) / px;
  const hi = pairEnd - minSize(children[d.index + 1], d.axis) / px;
  // No room for both minimums: the line stays where it is.
  if (lo > hi) return { start: span.start, extent: span.extent, at, lo: at, hi: at };
  return { start: span.start, extent: span.extent, at, lo, hi };
}

/** The divider d dragged to toFraction of the middle, kept so no pane gets under its minimum. */
export function resize(l: Layout, d: Divider, toFraction: number, box: Box): Layout {
  const r = dividerRange(l, d, box);
  if (!r || !Number.isFinite(toFraction)) return l;
  const span = spanOf(l.root, d.split, 0, 1, d.axis);
  if (!span || span.node.kind !== "split") return l;
  const sizes = span.node.sizes.slice();
  const to = Math.min(r.hi, Math.max(r.lo, toFraction));
  const pairStart = r.at - sizes[d.index] * r.extent;
  const pair = sizes[d.index] + sizes[d.index + 1];
  const left = (to - pairStart) / r.extent;
  if (Math.abs(left - sizes[d.index]) < 1e-9) return l;
  sizes[d.index] = left;
  sizes[d.index + 1] = pair - left;
  return setSizes(l, d.split, sizes);
}
