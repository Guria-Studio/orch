import { useEffect, useRef } from "react";
import { fitView, reveal, ZOOM_STEP, type View } from "../../canvasView";
import type { CanvasApi } from "./canvasApi";

const PAN_PX = 48;
const PAN_PX_SHIFT = 192;

// A key typed into a field inside the canvas belongs to the field.
function isTyping(t: EventTarget | null): boolean {
  const el = t as HTMLElement | null;
  if (!el || typeof el.closest !== "function") return false;
  return el.closest("input, textarea, select, [contenteditable]:not([contenteditable='false'])") !== null;
}

// Zoom about the port's centre, clamped to the canvas bounds.
function zoomCentre(v: View, factor: number, port: { w: number; h: number }, b: { min: number; max: number }): View {
  const z = Math.min(b.max, Math.max(b.min, v.z * factor));
  const k = z / v.z;
  const cx = port.w / 2;
  const cy = port.h / 2;
  return { z, x: cx - (cx - v.x) * k, y: cy - (cy - v.y) * k };
}

// The keyboard for the canvas (docs/arch/007, C6). On the focused viewport:
// arrows pan 48 px (⇧ 192), + / = and - zoom ×1.2 / ÷1.2 about the centre,
// 0 is 100 %, F fits; each settles at once. Focus moving onto a card that is
// off the port pans just enough to show it.
export function useCanvasKeys(api: CanvasApi): void {
  const ref = useRef(api);
  ref.current = api;

  useEffect(() => {
    const el = api.viewport.current;
    if (!el) return;

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || isTyping(e.target)) return;
      const a = ref.current;
      const v = a.view();
      const port = a.port();
      const step = e.shiftKey ? PAN_PX_SHIFT : PAN_PX;
      let next: View;
      switch (e.key) {
        case "ArrowLeft":
          next = { ...v, x: v.x + step };
          break;
        case "ArrowRight":
          next = { ...v, x: v.x - step };
          break;
        case "ArrowUp":
          next = { ...v, y: v.y + step };
          break;
        case "ArrowDown":
          next = { ...v, y: v.y - step };
          break;
        case "+":
        case "=":
          next = zoomCentre(v, ZOOM_STEP, port, a.bounds());
          break;
        case "-":
          next = zoomCentre(v, 1 / ZOOM_STEP, port, a.bounds());
          break;
        case "0":
          next = zoomCentre(v, 1 / v.z, port, { min: 1, max: 1 });
          break;
        case "f":
        case "F":
          next = fitView(a.world, port);
          break;
        default:
          return;
      }
      e.preventDefault();
      a.setView(next, { settle: true });
    };

    const onFocusIn = (e: FocusEvent) => {
      const card = (e.target as HTMLElement | null)?.closest?.("[data-canvas-node]");
      const id = card?.getAttribute("data-canvas-node");
      if (!id) return;
      const a = ref.current;
      const node = a.nodes.find((n) => n.id === id);
      if (!node) return;
      // The browser also scrolls an overflow:hidden box to a focused child;
      // the transform is the only position that counts here.
      el.scrollLeft = 0;
      el.scrollTop = 0;
      const v = a.view();
      const next = reveal(v, node.rect, a.port());
      if (next !== v) a.setView(next, { settle: true });
    };

    el.addEventListener("keydown", onKeyDown);
    el.addEventListener("focusin", onFocusIn);
    return () => {
      el.removeEventListener("keydown", onKeyDown);
      el.removeEventListener("focusin", onFocusIn);
    };
  }, [api.viewport]);
}
