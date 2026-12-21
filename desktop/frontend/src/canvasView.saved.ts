import type { Rect, Size, View } from "./canvasView";

// FR-6's fallback test: does a remembered view still show any of the drawing?
// A rect (world coordinates) counts when it overlaps the viewport (0,0,port)
// once the view is applied. An empty drawing shows nothing.
export function anyVisible(v: View, port: Size, rects: Iterable<Rect>): boolean {
  for (const r of rects) {
    const left = r.x * v.z + v.x;
    const top = r.y * v.z + v.y;
    if (left < port.w && left + r.w * v.z > 0 && top < port.h && top + r.h * v.z > 0) return true;
  }
  return false;
}
