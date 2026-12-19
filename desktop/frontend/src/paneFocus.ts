// Moving the focus between panes (arch 007 C16, C20). Stub: F20.5 fills it.
import type { Rect } from "./paneGeometry";
import type { Edge, Layout } from "./paneTree";

export type FocusTarget =
  | `focusPane${1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9}`
  | "focusLeft"
  | "focusRight"
  | "focusUp"
  | "focusDown";

/** The leaf next to leaf across edge, by the rects, or null. */
export function neighbour(_l: Layout, _leaf: string, _edge: Edge, _rects: Record<string, Rect>): string | null {
  return null;
}

/** The layout with the focus moved as the shortcut which says (⌘1–⌘9 by reading order, ⌃⌘ + arrow by neighbour). */
export function focusTarget(l: Layout, _which: FocusTarget, _rects: Record<string, Rect>): Layout {
  return l;
}
