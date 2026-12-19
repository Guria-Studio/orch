import { useEffect, useRef } from "react";
import { anyVisible, fitView, fromSaved, toSaved, type Size, type View } from "../../canvasView";
import { loadView, saveView } from "../../graphViews";
import type { CanvasApi } from "./canvasApi";

// Quiet time after the last settle before the view is written.
export const SAVE_DELAY_MS = 250;

// FR-6: the graph opens where the operator left it. On mount (and when the key
// changes) the saved view is shown if it still shows some card, else Fit; every
// settle is saved after SAVE_DELAY_MS of quiet, and on unmount. An empty key
// remembers nothing. The latest api is read through a ref: the effect must not
// restart (and re-apply a view) each time the nodes change.
export function useViewMemory(api: CanvasApi, viewKey: string): void {
  const apiRef = useRef(api);
  apiRef.current = api;

  useEffect(() => {
    if (viewKey === "") return;
    let off: (() => void) | null = null;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let ro: ResizeObserver | null = null;
    let pending: { v: View; port: Size } | null = null;

    const flush = () => {
      if (timer !== null) {
        clearTimeout(timer);
        timer = null;
      }
      if (!pending) return;
      saveView(viewKey, toSaved(pending.v, pending.port));
      pending = null;
    };

    const start = (): boolean => {
      const a = apiRef.current;
      const port = a.port();
      if (port.w <= 0 || port.h <= 0) return false; // hidden: no size to judge a view by
      const saved = loadView(viewKey);
      const shown = saved ? fromSaved(saved, port) : null;
      a.setView(shown && anyVisible(shown, port, a.nodes.map((n) => n.rect)) ? shown : fitView(a.world, port), { settle: true });
      // Listening starts after the opening view, so only what the operator
      // does is remembered.
      off = a.onSettle((v) => {
        pending = { v, port: apiRef.current.port() };
        if (timer !== null) clearTimeout(timer);
        timer = setTimeout(flush, SAVE_DELAY_MS);
      });
      return true;
    };

    if (!start()) {
      const el = apiRef.current.viewport.current;
      if (el && typeof ResizeObserver !== "undefined") {
        ro = new ResizeObserver(() => {
          if (start()) {
            ro?.disconnect();
            ro = null;
          }
        });
        ro.observe(el);
      }
    }

    return () => {
      ro?.disconnect();
      off?.();
      flush();
    };
  }, [viewKey]);
}
