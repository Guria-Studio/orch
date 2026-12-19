// The middle as panes: the names App uses for the pane tree (paneTree.ts, arch
// 007 C16). Any number of panes in rows and columns, each with its own tabs and
// active tab; one is focused (the one last used) and a new tab opens there. A
// tab lives in one pane only: tabKey stays unique across them, so opening a tab
// that is open already focuses it where it is. A pane left without tabs closes.
import { leaves, type Layout } from "./paneTree";

export * from "./paneTree";

/** A pane's name for assistive technology (D20), as an i18n key and its values. */
export type PaneLabel = {
  key: "shell.split.tabs" | "shell.split.left" | "shell.split.right" | "shell.split.top" | "shell.split.bottom" | "shell.split.nth";
  vars?: { n: number; count: number };
};

/**
 * One pane "Tabs"; two side by side "Left pane"/"Right pane"; two stacked
 * "Top pane"/"Bottom pane"; three or more "Pane n of N" in reading order.
 */
export function paneLabel(l: Layout, leaf: string): PaneLabel {
  const all = leaves(l);
  const i = Math.max(0, all.findIndex((p) => p.id === leaf));
  if (all.length === 1) return { key: "shell.split.tabs" };
  if (all.length === 2 && l.root.kind === "split") {
    const row = l.root.axis === "row";
    return { key: i === 0 ? (row ? "shell.split.left" : "shell.split.top") : row ? "shell.split.right" : "shell.split.bottom" };
  }
  return { key: "shell.split.nth", vars: { n: i + 1, count: all.length } };
}
