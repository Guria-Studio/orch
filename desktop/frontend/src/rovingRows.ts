import { useEffect, type RefObject } from "react";

// The tree's roving keyboard contract (docs/arch/005 C12): every focusable row
// carries data-row and tabIndex -1; one is the tab stop and arrows move between
// them. A row that folds carries aria-expanded and a data-row-toggle child.

// A literal here so Tailwind sees it; the rows live in other components and
// get the ring from the hook that makes them focusable.
const FOCUS_RING = ["focus-visible:outline-none", "focus-visible:ring-2", "focus-visible:ring-accent", "focus-visible:ring-inset"];

function rowsOf(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>("[data-row]"));
}

// The tab stop is the row marked aria-current, else the first; the rest are -1.
export function syncTabStops(container: HTMLElement): void {
  const rows = rowsOf(container);
  const stop = rows.find((r) => r.getAttribute("aria-current") !== null && r.getAttribute("aria-current") !== "false") ?? rows[0];
  for (const row of rows) {
    const want = row === stop ? 0 : -1;
    if (row.tabIndex !== want) row.tabIndex = want;
    row.classList.add(...FOCUS_RING);
  }
}

function folds(row: HTMLElement): boolean {
  return row.hasAttribute("aria-expanded");
}

function toggleOf(row: HTMLElement): HTMLElement | null {
  return row.querySelector<HTMLElement>("[data-row-toggle]");
}

function openMenu(row: HTMLElement): void {
  const r = row.getBoundingClientRect();
  row.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: r.left, clientY: r.top + r.height / 2 }));
}

// What a key does on the focused row. Keys with ⌘, Ctrl or ⌥ are never touched,
// so the window's shortcuts (⌘B, ⌘K, ⌘O, ⌘P, ⇧⌘F) reach App.tsx.
function handleKey(e: KeyboardEvent, container: HTMLElement): void {
  if (e.metaKey || e.ctrlKey || e.altKey) return;
  const target = e.target as HTMLElement | null;
  const row = target?.closest<HTMLElement>("[data-row]") ?? null;
  if (!row || !container.contains(row)) return;
  const rows = rowsOf(container);
  const at = rows.indexOf(row);
  const move = (to: number) => {
    const next = rows[Math.max(0, Math.min(rows.length - 1, to))];
    next?.focus();
  };
  // Enter and the menu keys belong to the row itself; a button or input inside
  // it keeps its own behaviour.
  const onRow = target === row;
  switch (e.key) {
    case "ArrowDown":
      e.preventDefault();
      move(at + 1);
      return;
    case "ArrowUp":
      e.preventDefault();
      move(at - 1);
      return;
    case "ArrowRight": {
      if (!onRow) return;
      e.preventDefault();
      if (folds(row) && row.getAttribute("aria-expanded") === "false") toggleOf(row)?.click();
      else move(at + 1);
      return;
    }
    case "ArrowLeft": {
      if (!onRow) return;
      e.preventDefault();
      if (folds(row) && row.getAttribute("aria-expanded") === "true") {
        toggleOf(row)?.click();
        return;
      }
      for (let i = at - 1; i >= 0; i--) {
        if (folds(rows[i])) {
          rows[i].focus();
          return;
        }
      }
      return;
    }
    case "Enter":
      if (!onRow) return;
      e.preventDefault();
      row.click();
      return;
    case "ContextMenu":
      if (!onRow) return;
      e.preventDefault();
      openMenu(row);
      return;
    case "F10":
      if (!onRow || !e.shiftKey) return;
      e.preventDefault();
      openMenu(row);
      return;
  }
}

export function useRovingRows(container: RefObject<HTMLElement | null>): void {
  useEffect(() => {
    const el = container.current;
    if (!el) return;
    syncTabStops(el);
    const observer = new MutationObserver(() => syncTabStops(el));
    observer.observe(el, { childList: true, subtree: true, attributes: true, attributeFilter: ["aria-current"] });
    const onKey = (e: KeyboardEvent) => handleKey(e, el);
    el.addEventListener("keydown", onKey);
    return () => {
      observer.disconnect();
      el.removeEventListener("keydown", onKey);
    };
  }, [container]);
}
