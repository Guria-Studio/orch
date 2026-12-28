import { useLayoutEffect, useRef } from "react";

const STOPS = "button:not(:disabled), input:not(:disabled), summary, [tabindex='0']";

/**
 * A card over the window keeps the keyboard: Tab goes round inside it, Escape
 * is escape, and on closing focus returns to what opened it (back when that is
 * gone). first is focused on opening, without scrolling anything.
 */
export function useModal(escape: () => void, back?: () => HTMLElement | null) {
  const box = useRef<HTMLDivElement>(null);
  const first = useRef<HTMLButtonElement>(null);
  const on = useRef({ escape, back });
  on.current = { escape, back };
  useLayoutEffect(() => {
    const opener = document.activeElement;
    first.current?.focus({ preventScroll: true });
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        return on.current.escape();
      }
      if (e.key !== "Tab" || !box.current) return;
      const all = [...box.current.querySelectorAll<HTMLElement>(STOPS)];
      const at = all.indexOf(document.activeElement as HTMLElement);
      const next = at < 0 ? 0 : (at + (e.shiftKey ? -1 : 1) + all.length) % all.length;
      // Inside the card the browser moves it; only its ends, and outside, are ours.
      if (at >= 0 && Math.abs(next - at) === 1) return;
      e.preventDefault();
      all[next]?.focus({ preventScroll: true });
    };
    document.addEventListener("keydown", key, true);
    return () => {
      document.removeEventListener("keydown", key, true);
      const to = opener instanceof HTMLElement && opener !== document.body && opener.isConnected ? opener : on.current.back?.();
      to?.focus({ preventScroll: true });
    };
  }, []);
  return { box, first };
}
