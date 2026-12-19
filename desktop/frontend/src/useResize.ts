import { useCallback, useState, type PointerEvent } from "react";

function stored(key: string, fallback: number): number {
  try {
    const n = Number(localStorage.getItem(key));
    return n > 0 ? n : fallback;
  } catch {
    return fallback;
  }
}

// A side panel's width, dragged from its edge and remembered per window.
// side "left": the handle is on the panel's right edge; "right": its left.
export function useResize(key: string, side: "left" | "right", initial = 280, min = 220, max = 500) {
  const [width, setWidth] = useState(() => Math.min(max, Math.max(min, stored(key, initial))));

  const onPointerDown = useCallback(
    (e: PointerEvent<HTMLElement>) => {
      e.preventDefault();
      const startX = e.clientX;
      const startW = width;
      let last = startW;
      const move = (ev: globalThis.PointerEvent) => {
        const dx = ev.clientX - startX;
        last = Math.min(max, Math.max(min, side === "left" ? startW + dx : startW - dx));
        setWidth(last);
      };
      const up = () => {
        window.removeEventListener("pointermove", move);
        window.removeEventListener("pointerup", up);
        document.body.style.cursor = "";
        try {
          localStorage.setItem(key, String(last));
        } catch {
          // a remembered width is a convenience
        }
      };
      document.body.style.cursor = "col-resize";
      window.addEventListener("pointermove", move);
      window.addEventListener("pointerup", up);
    },
    [width, key, side, min, max],
  );

  return { width, onPointerDown };
}
// The panes' dividers resize from the pane tree's sizes (shell/panes/PaneDividers.tsx).
