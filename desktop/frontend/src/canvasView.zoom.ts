import { ZOOM_FLOOR, type Latch, type Size, type View, type WheelInput, type WheelKind } from "./canvasView";

// Stub: F18.2.T1 fills these in (zoom math and the wheel classifier).
export function minZoom(_world: Size, _port: Size): number {
  return ZOOM_FLOOR;
}

export function zoomAt(v: View, _factor: number, _at: { x: number; y: number }, _bounds: { min: number; max: number }): View {
  return v;
}

export function actualSize(v: View, _port: Size): View {
  return v;
}

export function classifyWheel(_e: WheelInput, _latch: Latch): { kind: WheelKind; latch: Latch } {
  return { kind: "zoom", latch: null };
}

export function wheelZoomFactor(_e: WheelInput): number {
  return 1;
}
