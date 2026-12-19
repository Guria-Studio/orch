// The file tree's multi-selection (docs/arch/007 C13; D12): a pure reducer, so
// the component only wires events to it. `order` is the visible rows in
// document order, which the tree reads from its [data-tree-row] elements at
// click time (D12), so collapsed folders' children are never in it.

export type Selection = { paths: Set<string>; anchor: string };

/** Nothing selected. */
export const clear = (): Selection => ({ paths: new Set(), anchor: "" });

/** A plain click: just this row, and it is where a range starts. */
export const click = (path: string): Selection => ({ paths: new Set([path]), anchor: path });

/** ⌘-click: adds the row, or removes it when it was in; either way it is the new anchor. */
export function toggle(sel: Selection, path: string): Selection {
  const paths = new Set(sel.paths);
  if (!paths.delete(path)) paths.add(path);
  return { paths, anchor: path };
}

/**
 * ⇧-click: every row of `order` from the anchor to `path`, both included, in
 * either direction; the anchor stays. Without an anchor in `order` (it was
 * collapsed away, or nothing was clicked yet) it is a plain click.
 */
export function range(sel: Selection, path: string, order: string[]): Selection {
  const from = order.indexOf(sel.anchor);
  const to = order.indexOf(path);
  if (from < 0 || to < 0) return click(path);
  const [lo, hi] = from <= to ? [from, to] : [to, from];
  return { paths: new Set(order.slice(lo, hi + 1)), anchor: sel.anchor };
}
