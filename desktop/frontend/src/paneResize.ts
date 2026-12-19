// Resizing a divider (arch 007 C17). Stub: F20.4 fills it.
import type { Axis, Layout, Node } from "./paneTree";
import type { Divider } from "./paneGeometry";

/** The least px a node needs along axis: a leaf SPLIT_MIN, a split the sum (its own axis) or the largest (the other). */
export function minSize(_node: Node, _axis: Axis): number {
  return 0;
}

/** The divider d dragged to toFraction of the middle, kept so no pane gets under its minimum. */
export function resize(l: Layout, _d: Divider, _toFraction: number, _box: { w: number; h: number }): Layout {
  return l;
}
