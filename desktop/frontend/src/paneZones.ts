// Drop zones of a pane (arch 007 C17). A tab dragged over a pane lands in the
// centre (it joins the pane) or on an edge (the pane splits toward it).
import { SPLIT_MIN, type Rect } from "./paneGeometry";
import type { Edge } from "./paneTree";

export type Zone = Edge | "center";

type Box = { w: number; h: number };

/** The edge band is this share of the side, and never wider than EDGE_MAX_PX. */
const EDGE_SHARE = 0.25;
const EDGE_MAX_PX = 120;

/**
 * Which zone of the pane r a pointer p (px, relative to the middle of size box)
 * is over: the strip (stripPx from the pane's top) is the centre; within the
 * edge band (25 % of the side, at most 120 px) it is that edge, the nearest
 * when two overlap; anywhere else the centre.
 */
export function zoneAt(r: Rect, p: { x: number; y: number }, box: Box, stripPx: number): Zone {
  const left = r.x * box.w;
  const top = r.y * box.h;
  const w = r.w * box.w;
  const h = r.h * box.h;
  if (p.y - top < stripPx) return "center";
  const bandX = Math.min(EDGE_MAX_PX, w * EDGE_SHARE);
  const bandY = Math.min(EDGE_MAX_PX, h * EDGE_SHARE);
  const near: [Edge, number][] = [
    ["left", p.x - left],
    ["right", left + w - p.x],
    ["top", p.y - top],
    ["bottom", top + h - p.y],
  ];
  let best: Zone = "center";
  let bestDist = Infinity;
  for (const [edge, dist] of near) {
    const band = edge === "left" || edge === "right" ? bandX : bandY;
    if (dist < band && dist < bestDist) {
      best = edge;
      bestDist = dist;
    }
  }
  return best;
}

/** Whether the pane r may split toward edge and leave both halves at least min px (SPLIT_MIN by default). */
export function canSplit(r: Rect, edge: Edge, box: Box, min: number = SPLIT_MIN): boolean {
  const side = edge === "left" || edge === "right" ? r.w * box.w : r.h * box.h;
  return side / 2 >= min;
}
