import { useCallback, useState, type KeyboardEvent, type PointerEvent } from "react";
import { clampRatio } from "./panes";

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

const SPLIT_MIN = 240; // a pane's least width, in px

// The split middle's left pane share (0..1), dragged on the divider between
// the panes or moved with the arrow keys on it, remembered like the sidebars.
// box: the element both panes fill, for its width.
export function useSplitRatio(key: string, box: { current: HTMLElement | null }) {
  const [ratio, setRatio] = useState(() => {
    try {
      const n = Number(localStorage.getItem(key));
      return n > 0 && n < 1 ? n : 0.5;
    } catch {
      return 0.5;
    }
  });
  const save = (r: number) => {
    try {
      localStorage.setItem(key, String(r));
    } catch {
      // a remembered ratio is a convenience
    }
  };
  const width = () => box.current?.getBoundingClientRect().width ?? 0;

  const onPointerDown = (e: PointerEvent<HTMLElement>) => {
    e.preventDefault();
    const r0 = box.current?.getBoundingClientRect();
    if (!r0 || r0.width <= 0) return;
    let last = ratio;
    const move = (ev: globalThis.PointerEvent) => {
      last = clampRatio((ev.clientX - r0.left) / r0.width, r0.width, SPLIT_MIN);
      setRatio(last);
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      document.body.style.cursor = "";
      save(last);
    };
    document.body.style.cursor = "col-resize";
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  };

  // ← and → move the divider 5%, Home and End to either pane's least width.
  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    const w = width();
    const to =
      e.key === "ArrowLeft" ? ratio - 0.05 : e.key === "ArrowRight" ? ratio + 0.05 : e.key === "Home" ? 0 : e.key === "End" ? 1 : null;
    if (to === null) return;
    e.preventDefault();
    const next = w > 0 ? clampRatio(to, w, SPLIT_MIN) : Math.min(0.9, Math.max(0.1, to));
    setRatio(next);
    save(next);
  };

  return { ratio, onPointerDown, onKeyDown };
}
