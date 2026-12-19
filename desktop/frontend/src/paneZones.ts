// Drop zones of a pane (arch 007 C17). Stub: F20.2 fills it.
import type { Rect } from "./paneGeometry";
import type { Edge } from "./paneTree";

export type Zone = Edge | "center";

/** Which zone of the pane r a pointer p is over; stripPx wide strips at the edges, the rest is the centre. */
export function zoneAt(_r: Rect, _p: { x: number; y: number }, _box: { w: number; h: number }, _stripPx: number): Zone {
  return "center";
}

/** Whether the pane r may split toward edge and leave both halves at least min px (SPLIT_MIN by default). */
export function canSplit(_r: Rect, _edge: Edge, _box: { w: number; h: number }, _min?: number): boolean {
  return true;
}
