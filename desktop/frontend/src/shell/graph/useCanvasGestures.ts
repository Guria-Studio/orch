import { useEffect } from "react";
import { classifyWheel, panBy, wheelZoomFactor, zoomAt, type Latch, type View } from "../../canvasView";
import type { CanvasApi } from "./canvasApi";

// A gesture settles (React state + listeners) this long after its last event.
export const SETTLE_MS = 150;

// WebKit's gesture events (not in lib.dom).
type GestureEvent = Event & { scale: number; clientX: number; clientY: number };

// Wheel, pinch and activation for a canvas (docs/arch/007, C3). Every event
// moves the view through api.setView (a frame, no React); one timer settles it
// once the gesture has been quiet for SETTLE_MS (NFR-1).
export function useCanvasGestures(api: CanvasApi): void {
  useEffect(() => {
    const el = api.viewport.current;
    if (!el) return;

    let latch: Latch = null;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let pinch: { base: View; scale: number } | null = null;

    const settleSoon = () => {
      if (timer !== null) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        api.setView(api.view(), { settle: true });
      }, SETTLE_MS);
    };
    const at = (e: { clientX: number; clientY: number }) => {
      const r = el.getBoundingClientRect();
      return { x: e.clientX - r.left, y: e.clientY - r.top };
    };

    const onWheel = (e: WheelEvent) => {
      const zoomKey = e.ctrlKey || e.metaKey;
      if (!(api.wheel === "always" || api.active() || zoomKey)) return; // the page scrolls
      e.preventDefault();
      // A pinch is already counted by the gesture events: its ctrl wheels are noise.
      if (pinch && e.ctrlKey) return;
      const c = classifyWheel(e, latch);
      latch = c.latch;
      const v = api.view();
      if (c.kind === "zoom") api.setView(zoomAt(v, wheelZoomFactor(e), at(e), api.bounds()));
      else api.setView(panBy(v, -e.deltaX, -e.deltaY));
      settleSoon();
    };

    const onGestureStart = (e: Event) => {
      e.preventDefault();
      pinch = { base: api.view(), scale: 1 };
    };
    const onGestureChange = (e: Event) => {
      e.preventDefault();
      const g = e as GestureEvent;
      pinch ??= { base: api.view(), scale: 1 };
      pinch.scale = g.scale;
      api.setView(zoomAt(pinch.base, g.scale, at(g), api.bounds()));
      settleSoon();
    };
    const onGestureEnd = (e: Event) => {
      e.preventDefault();
      pinch = null;
      settleSoon();
    };

    const activate = () => api.setActive(true);
    const deactivate = () => api.setActive(false);
    const onFocusOut = (e: FocusEvent) => {
      if (!e.relatedTarget || !el.contains(e.relatedTarget as Node)) deactivate();
    };

    el.addEventListener("wheel", onWheel, { passive: false });
    el.addEventListener("gesturestart", onGestureStart);
    el.addEventListener("gesturechange", onGestureChange);
    el.addEventListener("gestureend", onGestureEnd);
    el.addEventListener("pointerdown", activate);
    el.addEventListener("focusin", activate);
    el.addEventListener("pointerleave", deactivate);
    el.addEventListener("focusout", onFocusOut);
    return () => {
      el.removeEventListener("wheel", onWheel);
      el.removeEventListener("gesturestart", onGestureStart);
      el.removeEventListener("gesturechange", onGestureChange);
      el.removeEventListener("gestureend", onGestureEnd);
      el.removeEventListener("pointerdown", activate);
      el.removeEventListener("focusin", activate);
      el.removeEventListener("pointerleave", deactivate);
      el.removeEventListener("focusout", onFocusOut);
      if (timer !== null) clearTimeout(timer);
    };
  }, [api]);
}
