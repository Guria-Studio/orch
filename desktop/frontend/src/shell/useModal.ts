import { useLayoutEffect, useRef } from "react";

const STOPS = "button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), a[href], video[controls], summary, [tabindex='0']";

const MODAL = '[aria-modal="true"]';

/**
 * The dialog on top: the last one in the document (they share a z-index), unless
 * one is marked data-above (the quit question, drawn higher).
 */
function topModal(): Element | undefined {
  const all = [...document.querySelectorAll(MODAL)];
  return all.filter((m) => m.hasAttribute("data-above")).pop() ?? all.pop();
}

/**
 * A card over the window keeps the keyboard: Tab goes round inside it, Escape
 * is escape, and on closing focus returns to what opened it (back when that is
 * gone). first is focused on opening, without scrolling anything. Of two
 * dialogs only the top one answers. A dialog that is drawn only at times passes
 * open. box holds the dialog, or is it.
 */
export function useModal<Box extends HTMLElement = HTMLDivElement, First extends HTMLElement = HTMLButtonElement>(escape: () => void, back?: () => HTMLElement | null, open = true) {
  const box = useRef<Box>(null);
  const first = useRef<First>(null);
  const on = useRef({ escape, back });
  on.current = { escape, back };
  // Taken while drawing: an autoFocus inside has taken the focus by the effects.
  const opener = useRef<Element | null>(null);
  const was = useRef(false);
  if (open && !was.current) opener.current = document.activeElement;
  was.current = open;
  useLayoutEffect(() => {
    if (!open) return;
    const card = box.current;
    const mine = () => card?.closest(MODAL) ?? card?.querySelector(MODAL) ?? null;
    const onTop = () => !mine() || topModal() === mine();
    // With nothing to focus, the card itself takes it, when it can (tabIndex).
    if (onTop()) (first.current ?? card)?.focus({ preventScroll: true });
    const key = (e: KeyboardEvent) => {
      if (!onTop()) return;
      if (e.key === "Escape") {
        if (e.isComposing) return;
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
      const from = opener.current;
      const to = from instanceof HTMLElement && from !== document.body && from.isConnected ? from : on.current.back?.();
      // Never behind a dialog that stays open over this one.
      const still = [...document.querySelectorAll(MODAL)].filter((m) => m !== mine() && m.isConnected);
      if (still.length && !still.some((m) => m.contains(to ?? null))) return;
      to?.focus({ preventScroll: true });
    };
  }, [open]);
  return { box, first };
}
