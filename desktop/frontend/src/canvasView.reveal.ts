import type { Rect, Size, View } from "./canvasView";

const REVEAL_MARGIN = 24;

// One axis of the pan: the shift that brings [start, start+len] (screen px),
// plus `m` on both sides, inside [0, size]. A span too long for the port keeps
// its leading edge in view.
function shift(start: number, len: number, size: number, m: number): number {
  if (len + 2 * m > size || start - m < 0) return m - start;
  if (start + len + m > size) return size - m - (start + len);
  return 0;
}

// The smallest pan that shows the world rect `r` (plus `margin` px around it)
// inside the port, zoom unchanged. A rect already inside returns `v` itself.
export function reveal(v: View, r: Rect, port: Size, margin: number = REVEAL_MARGIN): View {
  const dx = shift(r.x * v.z + v.x, r.w * v.z, port.w, margin);
  const dy = shift(r.y * v.z + v.y, r.h * v.z, port.h, margin);
  if (dx === 0 && dy === 0) return v;
  return { z: v.z, x: v.x + dx, y: v.y + dy };
}
