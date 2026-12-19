import type { RefObject } from "react";
import type { Rect, Size, View } from "../../canvasView";

export type CanvasNode = { id: string; rect: Rect; tone: string }; // tone: a CSS colour for the minimap

// What GraphCanvas hands its hooks and controls (docs/arch/007, C2). The view
// is a ref, not React state: setView writes the transform in a frame and only
// a settled view reaches React and the listeners (NFR-1).
export type CanvasApi = {
  viewport: RefObject<HTMLDivElement | null>;
  port(): Size; // the viewport's size now
  world: Size; // the drawing's size
  nodes: CanvasNode[];
  view(): View; // the current view
  setView(v: View, how?: { settle?: boolean }): void; // transform in rAF; settle → React state + listeners
  onSettle(fn: (v: View) => void): () => void;
  bounds(): { min: number; max: number }; // min = minZoom(world, port), max = ZOOM_MAX
  wheel: "always" | "after-activate";
  active(): boolean; // FR-9: the canvas takes the wheel now
  setActive(on: boolean): void;
};
