// Shortcuts the whole window answers to, even with the focus inside Monaco or
// a terminal (D4: App listens in the capture phase, so a Monaco chord, a
// Monaco binding such as ⇧⌘L, or xterm's own key handling never sees them).
import type { Tab } from "./tabs";
import type { FocusTarget } from "./paneFocus";

/** The shortcuts that open a tab: a terminal, the agent picker, a browser, the tasks. */
export type OpenShortcut = "newTerminal" | "newAgent" | "newBrowser" | "tasks";

/** The shortcuts that move the focus between panes: ⌘1–⌘9 and ⌃⌘ + arrow (arch 007 C20, D20; keys mapped by F20.5). */
export type FocusShortcut = FocusTarget;

export type GlobalShortcut = "quickOpen" | "search" | "splitEditor" | OpenShortcut | FocusShortcut;

export const isFocusShortcut = (s: GlobalShortcut): s is FocusShortcut => s.startsWith("focus");

type Keys = Pick<KeyboardEvent, "key" | "metaKey" | "shiftKey" | "altKey" | "ctrlKey"> & { code?: string };

// ⌘ (with or without ⇧) and a letter; ⌥ or ⌃ added makes it another chord.
const COMMAND: Record<string, GlobalShortcut> = { p: "quickOpen", t: "newTerminal" };
const SHIFT_COMMAND: Record<string, GlobalShortcut> = { f: "search", a: "newAgent", l: "newBrowser", t: "tasks" };
// ⌘1–⌘9 focus the Nth pane in reading order; ⌃⌘ + an arrow focus the neighbour (D20).
const DIGIT: Record<string, FocusShortcut> = {
  "1": "focusPane1", "2": "focusPane2", "3": "focusPane3", "4": "focusPane4", "5": "focusPane5",
  "6": "focusPane6", "7": "focusPane7", "8": "focusPane8", "9": "focusPane9",
};
const ARROW: Record<string, FocusShortcut> = { ArrowLeft: "focusLeft", ArrowRight: "focusRight", ArrowUp: "focusUp", ArrowDown: "focusDown" };

/**
 * ⌘P quick open, ⇧⌘F project search, ⌘T or ⌃` a terminal, ⇧⌘A a new agent,
 * ⇧⌘L a browser, ⇧⌘T the tasks, ⌘1–⌘9 the Nth pane, ⌃⌘ + arrow the pane
 * that way; anything else (⌥ or ⌃ added to a ⌘ chord, a plain or shifted
 * backtick, ⇧ with a digit) is null. ⌘\ splits the middle in two (VS Code's
 * Split Editor); ⌃\ does too, but only off a Mac (mac false): there it is
 * a terminal's SIGQUIT, which capture would take from the shell.
 */
export function globalShortcut(e: Keys, mac = true): GlobalShortcut | null {
  if (e.altKey) return null;
  if ((e.key === "\\" || e.code === "Backslash") && !e.shiftKey)
    return (e.metaKey && !e.ctrlKey) || (e.ctrlKey && !e.metaKey && !mac) ? "splitEditor" : null;
  // Before the ⌃ branch below, so ⌃⌘ + arrow is a focus and not a chord that is null.
  if (e.metaKey && e.ctrlKey && !e.shiftKey && ARROW[e.key]) return ARROW[e.key];
  if (e.metaKey && !e.ctrlKey && !e.shiftKey && DIGIT[e.key]) return DIGIT[e.key];
  // ⌃` as in VS Code; code covers layouts where ` is a dead key (its key there is "Dead").
  if (e.ctrlKey) return !e.metaKey && !e.shiftKey && (e.key === "`" || e.code === "Backquote") ? "newTerminal" : null;
  if (!e.metaKey) return null;
  const k = e.key.toLowerCase();
  return (e.shiftKey ? SHIFT_COMMAND : COMMAND)[k] ?? null;
}

// The two trust questions carry aria-modal too, but the shortcuts go on beside them.
const MODAL = '[aria-modal="true"]:not([aria-labelledby="agent-trust-title"]):not([aria-labelledby="run-trust-title"])';

/** Whether a modal dialog is open, wherever it is mounted: Root has the quit question, the file conflict one a React root of its own. */
export const modalOpen = (): boolean => document.querySelector(MODAL) !== null;

export const isOpenShortcut = (s: GlobalShortcut): s is OpenShortcut => s !== "quickOpen" && s !== "search" && s !== "splitEditor" && !isFocusShortcut(s);

/**
 * The tab an opening shortcut opens in root, the folder in use; null when it
 * needs a folder and there is none (only the browser does not). id names a
 * new terminal or browser tab. The tasks tab's key is its root, so opening it
 * again brings the open one forward (openTab).
 */
export function shortcutTab(s: OpenShortcut, root: string, id: string): Tab | null {
  if (s === "newBrowser") return { kind: "browser", id, url: "", ...(root ? { root } : {}) };
  if (!root) return null;
  if (s === "newTerminal") return { kind: "terminal", id, root };
  if (s === "newAgent") return { kind: "new", root };
  return { kind: "tasks", root };
}
