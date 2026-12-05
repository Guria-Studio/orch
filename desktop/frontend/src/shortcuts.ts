// Shortcuts the whole window answers to, even with the focus inside Monaco
// (D4: Monaco binds neither key; App listens in the capture phase so a chord
// or a later binding cannot eat them).

export type GlobalShortcut = "quickOpen" | "search";

type Keys = Pick<KeyboardEvent, "key" | "metaKey" | "shiftKey" | "altKey" | "ctrlKey">;

/** ⌘P is quick open, ⇧⌘F is project search; anything else (⌥ or ⌃ added included) is null. */
export function globalShortcut(e: Keys): GlobalShortcut | null {
  if (!e.metaKey || e.altKey || e.ctrlKey) return null;
  const k = e.key.toLowerCase();
  if (k === "p" && !e.shiftKey) return "quickOpen";
  if (k === "f" && e.shiftKey) return "search";
  return null;
}
