import { useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import type { Size, View } from "../../canvasView";
import type { CanvasApi } from "./canvasApi";
import { minimapHidden, setMinimapHidden } from "./minimapPref";
import { useT } from "../../i18n";

const MAX_W = 180;
const MAX_H = 120;
// Marks the minimap as canvas UI so a press on it never starts a pan (GraphCanvas CANVAS_UI).
const UI_ATTR = { "data-canvas-ui": "" };

// The whole drawing is inside the port: nothing to navigate.
function wholeWorldVisible(world: Size, port: Size, v: View): boolean {
  if (port.w <= 0 || port.h <= 0) return false;
  const eps = 0.5;
  return v.x >= -eps && v.y >= -eps && v.x + world.w * v.z <= port.w + eps && v.y + world.h * v.z <= port.h + eps;
}

// The overview (docs/arch/007, C4): every card as a rect, plus the rectangle the
// port covers. The rectangle moves from a rAF loop reading api.view(), never
// through React state per frame (NFR-1). Navigation never depends on it (NFR-4):
// it is aria-hidden, the toggle is the only control.
export function Minimap({ api }: { api: CanvasApi }) {
  const t = useT();
  const [hidden, setHidden] = useState(() => minimapHidden());
  const [fits, setFits] = useState(() => wholeWorldVisible(api.world, api.port(), api.view()));
  const rectRef = useRef<SVGRectElement | null>(null);
  const svgRef = useRef<SVGSVGElement | null>(null);

  const { world } = api;
  const scale = world.w > 0 && world.h > 0 ? Math.min(MAX_W / world.w, MAX_H / world.h) : 1;

  // Only a settled view reaches React; re-read once after subscribing because
  // the canvas may have fitted before this effect ran.
  useEffect(() => {
    const read = (v: View) => setFits(wholeWorldVisible(api.world, api.port(), v));
    read(api.view());
    return api.onSettle(read);
  }, [api]);

  const shown = !fits && !hidden;

  // The viewport rectangle, imperatively, only while the minimap is visible.
  useEffect(() => {
    if (!shown) return;
    let raf = 0;
    let last = "";
    const tick = () => {
      const el = rectRef.current;
      if (el) {
        const v = api.view();
        const p = api.port();
        const x = -v.x / v.z;
        const y = -v.y / v.z;
        const w = p.w / v.z;
        const h = p.h / v.z;
        const key = `${x}|${y}|${w}|${h}`;
        if (key !== last) {
          last = key;
          el.setAttribute("x", String(x));
          el.setAttribute("y", String(y));
          el.setAttribute("width", String(w));
          el.setAttribute("height", String(h));
        }
      }
      raf = requestAnimationFrame(tick);
    };
    tick();
    return () => cancelAnimationFrame(raf);
  }, [api, shown]);

  const cards = useMemo(
    () => api.nodes.map((n) => <rect key={n.id} x={n.rect.x} y={n.rect.y} width={n.rect.w} height={n.rect.h} fill={n.tone} />),
    [api.nodes],
  );

  const toggle = (next: boolean) => {
    setHidden(next);
    setMinimapHidden(next);
  };

  const toWorld = (clientX: number, clientY: number) => {
    const box = svgRef.current?.getBoundingClientRect();
    return { x: (clientX - (box?.left ?? 0)) / scale, y: (clientY - (box?.top ?? 0)) / scale };
  };

  const onClick = (e: { clientX: number; clientY: number }) => {
    const p = toWorld(e.clientX, e.clientY);
    const v = api.view();
    const port = api.port();
    api.setView({ z: v.z, x: port.w / 2 - p.x * v.z, y: port.h / 2 - p.y * v.z }, { settle: true });
  };

  const onRectDown = (e: ReactPointerEvent<SVGRectElement>) => {
    if (e.button !== 0) return;
    e.stopPropagation();
    const el = e.currentTarget;
    const id = e.pointerId;
    let lastX = e.clientX;
    let lastY = e.clientY;
    try {
      el.setPointerCapture?.(id);
    } catch {
      // the pointer is gone; the listeners below still end the drag
    }
    const move = (m: PointerEvent) => {
      // A minimap pixel is 1/scale world px; the view moves the other way.
      const v = api.view();
      const k = v.z / scale;
      api.setView({ z: v.z, x: v.x - (m.clientX - lastX) * k, y: v.y - (m.clientY - lastY) * k });
      lastX = m.clientX;
      lastY = m.clientY;
    };
    const end = () => {
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerup", end);
      el.removeEventListener("pointercancel", end);
      try {
        el.releasePointerCapture?.(id);
      } catch {
        // already released
      }
      api.setView(api.view(), { settle: true });
    };
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", end);
    el.addEventListener("pointercancel", end);
  };

  if (fits) return null;

  return (
    <div {...UI_ATTR} className="absolute right-2 bottom-2 flex flex-col items-end gap-1" onPointerDown={(e) => e.stopPropagation()}>
      {shown && (
        <svg
          ref={svgRef}
          aria-hidden="true"
          width={world.w * scale}
          height={world.h * scale}
          viewBox={`0 0 ${world.w} ${world.h}`}
          className="rounded border border-line-strong bg-bg/80"
          style={{ cursor: "pointer" }}
          onClick={onClick}
        >
          {cards}
          <rect
            ref={rectRef}
            fill="currentColor"
            fillOpacity={0.12}
            stroke="currentColor"
            strokeWidth={1.5}
            vectorEffect="non-scaling-stroke"
            className="text-accent-soft"
            style={{ cursor: "grab" }}
            onPointerDown={onRectDown}
            onClick={(e) => e.stopPropagation()}
          />
        </svg>
      )}
      <button
        type="button"
        aria-label={t(hidden ? "canvas.minimap.show" : "canvas.minimap.hide")}
        title={t(hidden ? "canvas.minimap.show" : "canvas.minimap.hide")}
        onClick={() => toggle(!hidden)}
        className="rounded border border-line-strong bg-bg/80 px-1.5 text-[10px] leading-4 text-muted-fg hover:text-fg"
      >
        {hidden ? t("canvas.minimap.short") : "×"}
      </button>
    </div>
  );
}
