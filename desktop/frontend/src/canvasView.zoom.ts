import { fitView, ZOOM_FLOOR, type Latch, type Size, type View, type WheelInput, type WheelKind } from "./canvasView";

const LATCH_MS = 180;
const ZOOM_PER_DELTA = 0.0025;
// Below this a wheel delta is a trackpad swipe, not a mouse notch.
const SWIPE_DELTA = 4;

// The smallest zoom the canvas allows: the floor, or less when the whole
// drawing needs less than that to fit.
export function minZoom(world: Size, port: Size): number {
  return Math.min(ZOOM_FLOOR, fitView(world, port).z);
}

// Zoom by `factor` keeping the world point under `at` (screen px in the
// viewport) where it is. The result is clamped to `bounds`.
export function zoomAt(v: View, factor: number, at: { x: number; y: number }, bounds: { min: number; max: number }): View {
  const z = Math.min(bounds.max, Math.max(bounds.min, v.z * factor));
  if (z === v.z) return v;
  const k = z / v.z;
  return { z, x: at.x - (at.x - v.x) * k, y: at.y - (at.y - v.y) * k };
}

// Zoom 1 about the viewport's centre.
export function actualSize(v: View, port: Size): View {
  const at = { x: port.w / 2, y: port.h / 2 };
  const k = 1 / v.z;
  return { z: 1, x: at.x - (at.x - v.x) * k, y: at.y - (at.y - v.y) * k };
}

// Pan or zoom? ctrl/meta and line-mode wheels zoom; a live latch keeps the
// kind of the gesture in progress (momentum must not flip a swipe into a
// zoom); otherwise small or fractional or horizontal deltas are a swipe.
export function classifyWheel(e: WheelInput, latch: Latch): { kind: WheelKind; latch: Latch } {
  let kind: WheelKind;
  if (e.ctrlKey || e.metaKey || e.deltaMode !== 0) kind = "zoom";
  else if (latch && e.timeStamp < latch.until) kind = latch.kind;
  else if (e.deltaX !== 0 || !Number.isInteger(e.deltaY) || Math.abs(e.deltaY) < SWIPE_DELTA) kind = "pan";
  else kind = "zoom";
  return { kind, latch: { kind, until: e.timeStamp + LATCH_MS } };
}

export function wheelZoomFactor(e: WheelInput): number {
  return Math.exp(-e.deltaY * ZOOM_PER_DELTA);
}
