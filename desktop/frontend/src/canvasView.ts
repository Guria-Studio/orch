// The view math of the graph canvas (docs/arch/007-workspace-interactions.md,
// C1). Pure: no DOM. The zoom, saved-view and reveal parts live in sibling
// files and are re-exported here, so callers import from one place.

export type View = { z: number; x: number; y: number }; // screen = world * z + (x, y)
export type Size = { w: number; h: number };
export type Rect = { x: number; y: number; w: number; h: number };

export const ZOOM_MAX = 3;
export const ZOOM_FLOOR = 0.25;
export const ZOOM_STEP = 1.2;

export type WheelInput = Pick<WheelEvent, "deltaX" | "deltaY" | "deltaMode" | "ctrlKey" | "metaKey"> & { timeStamp: number };
export type WheelKind = "zoom" | "pan";
export type Latch = { kind: WheelKind; until: number } | null;

const FIT_PAD = 24;

// The view that shows the whole drawing, centred on both axes, with `pad` px
// around it. It never magnifies past actual size: a two-card graph is not
// blown up to fill the pane.
export function fitView(world: Size, port: Size, pad: number = FIT_PAD): View {
  if (world.w <= 0 || world.h <= 0 || port.w <= 0 || port.h <= 0) return { z: 1, x: 0, y: 0 };
  const z = Math.min(1, Math.max(1e-3, (port.w - 2 * pad) / world.w), Math.max(1e-3, (port.h - 2 * pad) / world.h));
  return { z, x: (port.w - world.w * z) / 2, y: (port.h - world.h * z) / 2 };
}

export function panBy(v: View, dx: number, dy: number): View {
  return { z: v.z, x: v.x + dx, y: v.y + dy };
}

// What is remembered of a view: the zoom and the world point at the
// viewport's centre, so a resized window keeps what was in the middle.
export function toSaved(v: View, port: Size): { z: number; cx: number; cy: number } {
  return { z: v.z, cx: (port.w / 2 - v.x) / v.z, cy: (port.h / 2 - v.y) / v.z };
}

export function fromSaved(s: { z: number; cx: number; cy: number }, port: Size): View {
  return { z: s.z, x: port.w / 2 - s.cx * s.z, y: port.h / 2 - s.cy * s.z };
}

export * from "./canvasView.zoom";
export * from "./canvasView.saved";
export * from "./canvasView.reveal";
