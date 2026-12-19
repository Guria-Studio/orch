// The middle split in two, as VS Code's Split Editor: one pane, or a left and
// a right one side by side, each with its own tabs and active tab. One pane is
// focused (the one last used) and a new tab opens there. A tab lives in one
// pane only: tabKey stays unique across both, so opening a tab that is open
// already focuses it where it is. A pane left without tabs folds the split.
import { closeTab, openTab, replaceTab, tabKey, type Tab, type Tabs } from "./tabs";

export type Side = 0 | 1;
export type Layout = { panes: Tabs[]; focus: Side }; // one pane or two, never empty

export const EMPTY: Layout = { panes: [{ tabs: [], active: "" }], focus: 0 };

export const isSplit = (l: Layout): boolean => l.panes.length === 2;
export const focusedPane = (l: Layout): Tabs => l.panes[l.focus] ?? l.panes[0];
export const allTabs = (l: Layout): Tab[] => l.panes.flatMap((p) => p.tabs);

/** The pane holding the tab with key, or -1. */
export function paneOf(l: Layout, key: string): Side | -1 {
  const i = l.panes.findIndex((p) => p.tabs.some((t) => tabKey(t) === key));
  return i < 0 ? -1 : (i as Side);
}

// side's pane replaced by p, focus moved to focus.
function withPane(l: Layout, side: Side, p: Tabs, focus: Side = side): Layout {
  const panes = [...l.panes];
  panes[side] = p;
  return { panes, focus };
}

// A split with an empty pane folds into the other one, focused.
function folded(l: Layout): Layout {
  if (!isSplit(l)) return l;
  const empty = l.panes.findIndex((p) => p.tabs.length === 0);
  if (empty < 0) return l;
  return { panes: [l.panes[empty === 0 ? 1 : 0]], focus: 0 };
}

/** Opens t: in the pane already holding its key (focused, brought forward), else in the focused pane. */
export function open(l: Layout, t: Tab): Layout {
  const at = paneOf(l, tabKey(t));
  const side = at === -1 ? l.focus : at;
  return withPane(l, side, openTab(l.panes[side] ?? l.panes[0], t));
}

/** Closes the tab with key in whichever pane holds it; a pane left empty folds the split. */
export function close(l: Layout, key: string): Layout {
  const side = paneOf(l, key);
  if (side === -1) return l;
  return folded(withPane(l, side, closeTab(l.panes[side], key), l.focus));
}

/** Puts t where the tab with key was, in its pane (focused); else opens t. */
export function replace(l: Layout, key: string, t: Tab): Layout {
  const side = paneOf(l, key);
  if (side === -1) return open(l, t);
  return withPane(l, side, replaceTab(l.panes[side], key, t));
}

/** Makes key side's active tab and focuses that pane. */
export function activate(l: Layout, side: Side, key: string): Layout {
  const p = l.panes[side];
  if (!p) return l;
  return withPane(l, side, { ...p, active: key });
}

export function focusPane(l: Layout, side: Side): Layout {
  return l.panes[side] && l.focus !== side ? { ...l, focus: side } : l;
}

/**
 * Splits one pane in two: its active tab moves to a new right pane, focused,
 * and the left activates its neighbour. With a single tab the left keeps it and
 * the right opens blank (the New Tab page). Nothing with no tab, or when split.
 */
export function split(l: Layout, blank: Tab): Layout {
  if (isSplit(l)) return l;
  const p = l.panes[0];
  if (p.tabs.length === 0) return l;
  if (p.tabs.length === 1) return { panes: [p, { tabs: [blank], active: tabKey(blank) }], focus: 1 };
  const tab = p.tabs.find((t) => tabKey(t) === p.active) ?? p.tabs[p.tabs.length - 1];
  return { panes: [closeTab(p, tabKey(tab)), { tabs: [tab], active: tabKey(tab) }], focus: 1 };
}

/** Closes the split: the right pane's tabs join the left's, after them; the focused pane's tab stays active. */
export function unsplit(l: Layout): Layout {
  if (!isSplit(l)) return l;
  const [a, b] = l.panes;
  return { panes: [{ tabs: [...a.tabs, ...b.tabs], active: focusedPane(l).active }], focus: 0 };
}

/**
 * Moves the tab with key to the other pane, active and focused there (Move to
 * other side). On one pane it splits with that tab on the right (one tab
 * alone: as split). A pane left empty folds the split.
 */
export function moveTab(l: Layout, key: string, blank: Tab): Layout {
  const from = paneOf(l, key);
  if (from === -1) return l;
  if (!isSplit(l)) return split(activate(l, 0, key), blank);
  const tab = l.panes[from].tabs.find((t) => tabKey(t) === key)!;
  const to: Side = from === 0 ? 1 : 0;
  const moved = withPane(withPane(l, from, closeTab(l.panes[from], key)), to, openTab(l.panes[to], tab));
  return folded(moved);
}

/** The focused pane's next (dir 1) or previous tab made active, wrapping. */
export function cycle(l: Layout, dir: 1 | -1): Layout {
  const p = focusedPane(l);
  const n = p.tabs.length;
  if (!n) return l;
  const i = p.tabs.findIndex((t) => tabKey(t) === p.active);
  return activate(l, l.focus, tabKey(p.tabs[(i + dir + n) % n]));
}

/** Every tab, in both panes, through fn (its key must not change). */
export function mapTabs(l: Layout, fn: (t: Tab) => Tab): Layout {
  return { ...l, panes: l.panes.map((p) => ({ ...p, tabs: p.tabs.map(fn) })) };
}

/**
 * Every tab, in both panes, through fn, whose key may change (a file moved):
 * each pane's active follows its tab. Should two tabs come out with one key the
 * first stays, as a key is unique across the panes.
 */
export function rekey(l: Layout, fn: (t: Tab) => Tab): Layout {
  const seen = new Set<string>();
  return {
    ...l,
    panes: l.panes.map((p) => {
      const at = p.tabs.findIndex((t) => tabKey(t) === p.active);
      const mapped = p.tabs.map(fn);
      const active = at < 0 ? p.active : tabKey(mapped[at]);
      const tabs = mapped.filter((t) => {
        const k = tabKey(t);
        if (seen.has(k)) return false;
        seen.add(k);
        return true;
      });
      return { tabs, active };
    }),
  };
}

/** The left pane's share of width w, kept so each pane is at least min wide; halves when there is no room (or no number). */
export function clampRatio(r: number, w: number, min: number): number {
  if (!Number.isFinite(r) || w < 2 * min || w <= 0) return 0.5;
  return Math.min(1 - min / w, Math.max(min / w, r));
}
