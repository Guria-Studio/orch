import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";
import { fitView, minZoom, panBy, ZOOM_MAX, type View } from "../../canvasView";
import type { CanvasApi, CanvasNode } from "./canvasApi";
import { CanvasControls } from "./CanvasControls";
import { Minimap } from "./Minimap";
import { useCanvasGestures } from "./useCanvasGestures";
import { useCanvasKeys } from "./useCanvasKeys";
import { useViewMemory } from "./useViewMemory";

// A press that moves this far is a pan, not a click.
const DRAG_PX = 4;

// Marks an element (the controls, the minimap) that must not start a pan.
export const CANVAS_UI = "data-canvas-ui";

const transformOf = (v: View) => `translate(${v.x}px, ${v.y}px) scale(${v.z})`;

// A drawing (docs/arch/007-workspace-interactions.md, C2) the operator can pan
// and, once the gesture hooks are filled, zoom. The view lives in a ref and is
// written to the world layer's `transform` in an animation frame: React never
// renders per frame (NFR-1), only when a gesture settles. The cards are the
// caller's, in world coordinates; a click on one reaches it unless the press
// moved DRAG_PX or more.
export function GraphCanvas({
  drawing,
  nodes,
  viewKey,
  label,
  wheel = "always",
  height,
  children,
}: {
  drawing: { width: number; height: number };
  nodes: CanvasNode[];
  viewKey: string;
  label: string;
  wheel?: "always" | "after-activate";
  height?: number;
  children: ReactNode;
}) {
  const viewport = useRef<HTMLDivElement | null>(null);
  const worldEl = useRef<HTMLDivElement | null>(null);
  const view = useRef<View>({ z: 1, x: 0, y: 0 });
  const frame = useRef<number | null>(null);
  const listeners = useRef(new Set<(v: View) => void>());
  const activeRef = useRef(wheel === "always");
  const fitted = useRef(false);
  const swallowClick = useRef(false);
  const [dragging, setDragging] = useState(false);
  const [settled, setSettled] = useState<View | null>(null);

  const paint = useCallback(() => {
    frame.current = null;
    if (worldEl.current) worldEl.current.style.transform = transformOf(view.current);
  }, []);

  const worldW = drawing.width;
  const worldH = drawing.height;
  const api = useMemo<CanvasApi>(() => {
    const port = () => ({ w: viewport.current?.clientWidth ?? 0, h: viewport.current?.clientHeight ?? 0 });
    const world = { w: worldW, h: worldH };
    return {
      viewport,
      port,
      world,
      nodes,
      view: () => view.current,
      setView(v, how) {
        view.current = v;
        if (frame.current === null) frame.current = requestAnimationFrame(paint);
        if (how?.settle) {
          setSettled(v);
          for (const fn of [...listeners.current]) fn(v);
        }
      },
      onSettle(fn) {
        listeners.current.add(fn);
        return () => void listeners.current.delete(fn);
      },
      bounds: () => ({ min: minZoom(world, port()), max: ZOOM_MAX }),
      wheel,
      active: () => activeRef.current,
      setActive(on) {
        activeRef.current = on;
      },
    };
  }, [worldW, worldH, nodes, wheel, paint]);

  // Fit on first show, as soon as the viewport has a size (it has none while
  // its tab is hidden). F18.4's view memory takes over from here.
  const fitOnce = useCallback(() => {
    if (fitted.current) return;
    const p = api.port();
    if (p.w <= 0 || p.h <= 0) return;
    fitted.current = true;
    api.setView(fitView(api.world, p), { settle: true });
  }, [api]);
  useLayoutEffect(() => {
    if (worldEl.current) worldEl.current.style.transform = transformOf(view.current);
    fitOnce();
  }, [fitOnce]);
  useEffect(() => {
    const el = viewport.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(fitOnce);
    ro.observe(el);
    return () => ro.disconnect();
  }, [fitOnce]);
  useEffect(
    () => () => {
      if (frame.current !== null) cancelAnimationFrame(frame.current);
    },
    [],
  );

  useCanvasGestures(api);
  useCanvasKeys(api);
  useViewMemory(api, viewKey);

  const onPointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    swallowClick.current = false;
    if (e.button !== 0 || (e.target as Element).closest?.(`[${CANVAS_UI}]`)) return;
    const el = e.currentTarget;
    const id = e.pointerId;
    const from = { x: e.clientX, y: e.clientY };
    let last = from;
    let moved = false;
    const move = (m: PointerEvent) => {
      if (!moved) {
        if (Math.hypot(m.clientX - from.x, m.clientY - from.y) < DRAG_PX) return;
        moved = true;
        swallowClick.current = true;
        setDragging(true);
        if (worldEl.current) worldEl.current.style.willChange = "transform";
        // Captured only now: a capture from the press would aim the click at
        // the viewport and a card would never see it.
        try {
          el.setPointerCapture?.(id);
        } catch {
          // the pointer is gone; the window listeners still end the drag
        }
      }
      api.setView(panBy(view.current, m.clientX - last.x, m.clientY - last.y));
      last = { x: m.clientX, y: m.clientY };
    };
    const end = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
      if (!moved) return;
      setDragging(false);
      if (worldEl.current) worldEl.current.style.willChange = "";
      try {
        el.releasePointerCapture?.(id);
      } catch {
        // already released
      }
      api.setView(view.current, { settle: true });
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
  };

  return (
    <div
      ref={viewport}
      role="group"
      aria-label={label}
      tabIndex={0}
      data-zoom={settled ? settled.z.toFixed(2) : undefined}
      onPointerDown={onPointerDown}
      onClickCapture={(e) => {
        if (!swallowClick.current) return;
        swallowClick.current = false;
        e.stopPropagation();
        e.preventDefault();
      }}
      className={`relative select-none overflow-hidden outline-none focus-visible:ring-1 focus-visible:ring-accent ${height === undefined ? "h-full" : ""}`}
      style={{ overflow: "hidden", height, touchAction: "none", cursor: dragging ? "grabbing" : "grab" }}
    >
      <div ref={worldEl} data-canvas-world="" className="absolute top-0 left-0" style={{ width: worldW, height: worldH, transformOrigin: "0 0" }}>
        {children}
      </div>
      <CanvasControls api={api} />
      <Minimap api={api} />
    </div>
  );
}
