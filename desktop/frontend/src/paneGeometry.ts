// Where each pane sits (arch 007 C17, D16): every leaf's rectangle, as
// fractions of the middle, and the dividers between a split's children. Panes,
// dividers, the drop layer and the terminal boxes are all positioned from these.
import type { Axis, Node } from "./paneTree";

export type Rect = { x: number; y: number; w: number; h: number }; // fractions of the middle
/** A line between children index and index+1 of split; axis is the split's (row: a vertical line). */
export type Divider = { split: string; index: number; axis: Axis; at: number; from: number; to: number };

/** The smallest a pane may be, in px, for a split or a resize to be allowed. */
export const SPLIT_MIN = 240;

export { zoneAt, canSplit, type Zone } from "./paneZones";
export { resize, minSize } from "./paneResize";

const WHOLE: Rect = { x: 0, y: 0, w: 1, h: 1 };

/** Every leaf's rect, by leaf id. */
export function rects(root: Node, within: Rect = WHOLE): Record<string, Rect> {
  const out: Record<string, Rect> = {};
  place(root, within, (id, r) => (out[id] = r), () => {});
  return out;
}

/** The dividers of every split, outer first. */
export function dividers(root: Node, within: Rect = WHOLE): Divider[] {
  const out: Divider[] = [];
  place(root, within, () => {}, (d) => out.push(d));
  return out;
}

function place(n: Node, r: Rect, leaf: (id: string, r: Rect) => void, divider: (d: Divider) => void): void {
  if (n.kind === "leaf") {
    leaf(n.id, r);
    return;
  }
  const row = n.axis === "row";
  let at = row ? r.x : r.y;
  n.children.forEach((c, i) => {
    const size = n.sizes[i] * (row ? r.w : r.h);
    place(c, row ? { x: at, y: r.y, w: size, h: r.h } : { x: r.x, y: at, w: r.w, h: size }, leaf, divider);
    at += size;
    if (i < n.children.length - 1) {
      divider({
        split: n.id,
        index: i,
        axis: n.axis,
        at,
        from: row ? r.y : r.x,
        to: row ? r.y + r.h : r.x + r.w,
      });
    }
  });
}
