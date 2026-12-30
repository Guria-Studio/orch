import { useEffect, useState } from "react";
import { actualSize, fitView, zoomAt, ZOOM_STEP } from "../../canvasView";
import { useT } from "../../i18n";
import type { CanvasApi } from "./canvasApi";

const BTN =
  "h-6 min-w-6 rounded border border-line-strong bg-card px-1 text-xs text-fg disabled:opacity-40 enabled:hover:bg-muted";

// The zoom controls (+, −, Fit, 100 %), the zoom level and, on a canvas that
// waits for a click before it takes the wheel, the hint saying so (FR-9).
export function CanvasControls({ api }: { api: CanvasApi }) {
  const t = useT();
  const [z, setZ] = useState(() => api.view().z);
  const [active, setActive] = useState(api.wheel === "always");

  useEffect(() => {
    setZ(api.view().z); // the first fit may have settled before this subscribed
    return api.onSettle((v) => setZ(v.z));
  }, [api]);

  // The hint follows the same events the gestures hook activates on. This runs
  // before that hook (children's effects come first), so it does not read api.active().
  useEffect(() => {
    const el = api.viewport.current;
    if (!el || api.wheel === "always") return;
    const on = () => setActive(true);
    const off = () => setActive(false);
    const out = (e: FocusEvent) => {
      if (!e.relatedTarget || !el.contains(e.relatedTarget as Node)) off();
    };
    el.addEventListener("pointerdown", on);
    el.addEventListener("focusin", on);
    el.addEventListener("pointerleave", off);
    el.addEventListener("focusout", out);
    return () => {
      el.removeEventListener("pointerdown", on);
      el.removeEventListener("focusin", on);
      el.removeEventListener("pointerleave", off);
      el.removeEventListener("focusout", out);
    };
  }, [api]);

  const bounds = api.bounds();
  const centre = () => {
    const p = api.port();
    return { x: p.w / 2, y: p.h / 2 };
  };
  const step = (factor: number) => api.setView(zoomAt(api.view(), factor, centre(), api.bounds()), { settle: true });
  const percent = Math.round(z * 100);
  const EPS = 1e-6;

  return (
    <>
      <div
        role="group"
        aria-label={t("canvas.zoom_level", { percent })}
        data-canvas-ui=""
        className="absolute bottom-2 left-2 flex items-center gap-1"
      >
        <button type="button" className={BTN} aria-label={t("canvas.zoom_in")} disabled={z >= bounds.max - EPS} onClick={() => step(ZOOM_STEP)}>
          +
        </button>
        <button type="button" className={BTN} aria-label={t("canvas.zoom_out")} disabled={z <= bounds.min + EPS} onClick={() => step(1 / ZOOM_STEP)}>
          −
        </button>
        <button type="button" className={BTN} aria-label={t("canvas.fit")} onClick={() => api.setView(fitView(api.world, api.port()), { settle: true })}>
          {t("canvas.fit_short")}
        </button>
        <button type="button" className={BTN} aria-label={t("canvas.actual")} onClick={() => api.setView(actualSize(api.view(), api.port()), { settle: true })}>
          100 %
        </button>
        <span role="status" aria-live="polite" className="px-1 text-xs text-muted-fg tabular-nums">
          {percent} %
        </span>
      </div>
      {api.wheel === "after-activate" && !active && (
        <div data-canvas-ui="" className="pointer-events-none absolute top-2 left-1/2 -translate-x-1/2 rounded bg-muted px-2 py-1 text-xs text-muted-fg">
          {t("canvas.wheel_hint")}
        </div>
      )}
    </>
  );
}
