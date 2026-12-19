// Moving the focus between panes (arch 007 C16, C20). Pure: the rects come
// from paneGeometry's rects(root), so a test can hand-build any grid.
import type { Rect } from "./paneGeometry";
import type { Edge, Layout, Node as PaneNode } from "./paneTree";

export type FocusTarget =
  | `focusPane${1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9}`
  | "focusLeft"
  | "focusRight"
  | "focusUp"
  | "focusDown";

const EPS = 1e-9;

// Leaf ids in reading order (top to bottom, left to right), as paneTree's leaves
// gives them. Walked here, not imported, because paneTree re-exports this module.
function leafIds(n: PaneNode): string[] {
  return n.kind === "leaf" ? [n.id] : n.children.flatMap(leafIds);
}

/**
 * The leaf across edge from leaf, or null at the window's edge. Among the
 * leaves touching that edge, the one whose span along the edge overlaps
 * leaf's span the most wins; a tie goes to the one nearest the top-left.
 */
export function neighbour(l: Layout, leaf: string, edge: Edge, rects: Record<string, Rect>): string | null {
  const cur = rects[leaf];
  if (!cur) return null;
  const horizontal = edge === "left" || edge === "right"; // the neighbour sits beside leaf, so spans overlap vertically
  let best: { id: string; rect: Rect; overlap: number } | null = null;
  for (const id of leafIds(l.root)) {
    const r = rects[id];
    if (id === leaf || !r) continue;
    const touches =
      edge === "right" ? Math.abs(r.x - (cur.x + cur.w)) < EPS
      : edge === "left" ? Math.abs(r.x + r.w - cur.x) < EPS
      : edge === "bottom" ? Math.abs(r.y - (cur.y + cur.h)) < EPS
      : Math.abs(r.y + r.h - cur.y) < EPS;
    if (!touches) continue;
    const overlap = horizontal
      ? Math.min(cur.y + cur.h, r.y + r.h) - Math.max(cur.y, r.y)
      : Math.min(cur.x + cur.w, r.x + r.w) - Math.max(cur.x, r.x);
    if (overlap <= EPS) continue;
    const better =
      !best ||
      overlap > best.overlap + EPS ||
      (Math.abs(overlap - best.overlap) <= EPS && (r.y < best.rect.y - EPS || (Math.abs(r.y - best.rect.y) <= EPS && r.x < best.rect.x - EPS)));
    if (better) best = { id, rect: r, overlap };
  }
  return best?.id ?? null;
}

/**
 * The leaf a focus shortcut moves to, or null: ⌘1–⌘9 is the Nth leaf in reading
 * order (null past the last); ⌃⌘ + an arrow is the neighbour of the focused leaf.
 */
export function focusTarget(l: Layout, which: FocusTarget, rects: Record<string, Rect>): string | null {
  switch (which) {
    case "focusLeft":
      return neighbour(l, l.focus, "left", rects);
    case "focusRight":
      return neighbour(l, l.focus, "right", rects);
    case "focusUp":
      return neighbour(l, l.focus, "top", rects);
    case "focusDown":
      return neighbour(l, l.focus, "bottom", rects);
    default:
      return leafIds(l.root)[Number(which.slice("focusPane".length)) - 1] ?? null;
  }
}
