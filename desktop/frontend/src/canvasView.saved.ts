import type { Rect, Size, View } from "./canvasView";

// Stub: F18.4.T1 fills this in (FR-6's fallback when a remembered view shows
// none of the drawing).
export function anyVisible(_v: View, _port: Size, _rects: Iterable<Rect>): boolean {
  return true;
}
