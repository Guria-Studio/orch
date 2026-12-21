import { describe, expect, it } from "vitest";
import { tabKey, type Tab } from "./tabs";
import {
  EMPTY,
  activate,
  allTabs,
  close,
  closeSplit,
  cycle,
  focusPane,
  focusedPane,
  leaves,
  mapTabs,
  moveInto,
  moveToNext,
  open,
  paneOf,
  rekey,
  setSizes,
  split,
  splitAt,
  type Layout,
  type Node,
} from "./paneTree";

const f = (p: string): Tab => ({ kind: "file", root: "/r", path: p });
const blank: Tab = { kind: "new", root: "/r" };
const keys = (l: Layout): string[][] => leaves(l).map((p) => p.tabs.map(tabKey));
const A = tabKey(f("a")), B = tabKey(f("b")), C = tabKey(f("c")), D = tabKey(f("d"));

const withTabs = (...ts: Tab[]): Layout => ts.reduce(open, EMPTY);
const sizesOf = (n: Node): number[] => (n.kind === "split" ? n.sizes : []);

// A 2 x 2 grid: top row [a][b], bottom row [c][d].
const lf = (id: string, t: Tab): Node => ({ kind: "leaf", id, tabs: [t], active: tabKey(t) });
const grid = (): Layout => ({
  root: {
    kind: "split",
    id: "s0",
    axis: "column",
    sizes: [0.5, 0.5],
    children: [
      { kind: "split", id: "s1", axis: "row", sizes: [0.5, 0.5], children: [lf("p1", f("a")), lf("p2", f("b"))] },
      { kind: "split", id: "s2", axis: "row", sizes: [0.5, 0.5], children: [lf("p3", f("c")), lf("p4", f("d"))] },
    ],
  },
  focus: "p1",
  next: 5,
});

describe("paneTree", () => {
  it("split of a leaf with tabs A, B (B active) gives a row [A] [B] focused on the right", () => {
    const l = split(withTabs(f("a"), f("b")), blank);
    expect(l.root.kind === "split" && l.root.axis).toBe("row");
    expect(keys(l)).toEqual([[A], [B]]);
    expect(focusedPane(l).id).toBe(leaves(l)[1].id);
    expect(sizesOf(l.root)).toEqual([0.5, 0.5]);
  });

  it("split of a leaf with one tab keeps it and opens blank on the right", () => {
    const l = split(withTabs(f("a")), blank);
    expect(keys(l)).toEqual([[A], ["new"]]);
    expect(focusedPane(l).tabs[0]).toEqual(blank);
  });

  it("split with no tab does nothing", () => {
    expect(split(EMPTY, blank)).toBe(EMPTY);
  });

  it("split twice gives one row of three leaves, each 1/3, never a nested row", () => {
    let l = split(withTabs(f("a"), f("b"), f("c")), blank);
    l = split(l, blank);
    expect(l.root.kind).toBe("split");
    if (l.root.kind !== "split") return;
    expect(l.root.axis).toBe("row");
    expect(l.root.children.every((c) => c.kind === "leaf")).toBe(true);
    expect(l.root.children).toHaveLength(3);
    l.root.sizes.forEach((s) => expect(s).toBeCloseTo(1 / 3));
    expect(l.root.sizes.reduce((a, s) => a + s, 0)).toBeCloseTo(1);
  });

  it('splitAt "bottom" on a leaf in a row makes that leaf a column of two', () => {
    let l = split(withTabs(f("a"), f("b")), blank); // [a][b]
    const right = leaves(l)[1];
    l = open(l, f("c")); // [a][b c]
    l = splitAt(l, right.id, "bottom", C, blank);
    if (l.root.kind !== "split") throw new Error("root should be a split");
    expect(l.root.axis).toBe("row");
    const col = l.root.children[1];
    expect(col.kind === "split" && col.axis).toBe("column");
    expect(col.kind === "split" && col.sizes).toEqual([0.5, 0.5]);
    expect(keys(l)).toEqual([[A], [B], [C]]);
    expect(focusedPane(l).tabs.map(tabKey)).toEqual([C]);
  });

  it("splitAt on the left or top puts the new leaf first", () => {
    const l = splitAt(withTabs(f("a"), f("b")), EMPTY.focus, "left", B, blank);
    expect(keys(l)).toEqual([[B], [A]]);
  });

  it("splitAt with the only tab of a leaf keeps it and opens blank", () => {
    const l = splitAt(withTabs(f("a")), EMPTY.focus, "bottom", A, blank);
    expect(keys(l)).toEqual([[A], ["new"]]);
  });

  it("a tab dragged from another leaf leaves it; an emptied source is pruned", () => {
    const l0 = split(withTabs(f("a")), blank); // [a][new]
    const [a, n] = leaves(l0);
    const l = splitAt(l0, a.id, "bottom", "new", blank);
    expect(allTabs(l).map(tabKey).sort()).toEqual([A, "new"].sort());
    expect(paneOf(l, "new")).not.toBe(n.id);
    expect(leaves(l)).toHaveLength(2);
  });

  it("closing the only tab of the top-right leaf of a 2 x 2 grid leaves the top row as one leaf spanning it", () => {
    const l = grid();
    expect(leaves(l)).toHaveLength(4);
    const [tl, tr, bl, br] = leaves(l);
    expect(tl.tabs.map(tabKey)).toEqual([A]);
    expect(tr.tabs.map(tabKey)).toEqual([B]);
    expect(bl.tabs.map(tabKey)).toEqual([C]);
    expect(br.tabs.map(tabKey)).toEqual([D]);
    const after = close(l, B);
    expect(leaves(after).map((p) => p.id)).toEqual([tl.id, bl.id, br.id]);
    if (after.root.kind !== "split") throw new Error("root should be a split");
    const top = after.root.children[0];
    expect(top.kind === "leaf" && top.id).toBe(tl.id);
    expect(sizesOf(after.root)[0]).toBeCloseTo(0.5);
  });

  it("closeSplit on the right leaf of two moves its tabs after the left's and leaves one leaf", () => {
    const l = open(split(withTabs(f("a"), f("b")), blank), f("c")); // [a][b c]
    const right = leaves(l)[1];
    const out = closeSplit(l, right.id);
    expect(out.root.kind).toBe("leaf");
    expect(keys(out)).toEqual([[A, B, C]]);
    expect(focusedPane(out).active).toBe(C);
  });

  it("moveToNext from the last leaf wraps to the first", () => {
    const l = open(split(withTabs(f("a"), f("b")), blank), f("c")); // [a][b c]
    const out = moveToNext(l, C, blank);
    expect(keys(out)).toEqual([[A, C], [B]]);
    expect(focusedPane(out).id).toBe(leaves(out)[0].id);
  });

  it("moveToNext on one leaf splits right", () => {
    const out = moveToNext(withTabs(f("a"), f("b")), B, blank);
    expect(keys(out)).toEqual([[A], [B]]);
  });

  it("open of a key already open focuses it where it is", () => {
    let l = split(withTabs(f("a"), f("b")), blank); // [a][b], focus right
    l = focusPane(l, leaves(l)[1].id);
    const out = open(focusPane(l, leaves(l)[1].id), f("a"));
    expect(keys(out)).toEqual([[A], [B]]);
    expect(focusedPane(out).id).toBe(leaves(out)[0].id);
    expect(focusedPane(out).active).toBe(A);
  });

  it("rekey changing a key keeps it active", () => {
    const l = withTabs(f("a"), f("b"));
    const out = rekey(l, (t) => (t.kind === "file" && t.path === "b" ? f("b2") : t));
    expect(focusedPane(out).active).toBe(tabKey(f("b2")));
    expect(keys(out)).toEqual([[A, tabKey(f("b2"))]]);
  });

  it("rekey keeps the first of two tabs that come out with one key", () => {
    const l = split(withTabs(f("a"), f("b")), blank); // [a][b]
    const out = rekey(l, (t) => (t.kind === "file" && t.path === "b" ? f("a") : t));
    expect(keys(out)).toEqual([[A]]);
  });

  it("leaves of a 2 x 2 grid is top-left, top-right, bottom-left, bottom-right", () => {
    expect(keys(grid())).toEqual([[A], [B], [C], [D]]);
  });

  it("the last leaf survives closing its last tab", () => {
    const l = close(withTabs(f("a")), A);
    expect(leaves(l)).toHaveLength(1);
    expect(allTabs(l)).toEqual([]);
    expect(l.focus).toBe(leaves(l)[0].id);
  });

  it("closing a leaf's last tab gives its share to the previous sibling (the next when first)", () => {
    const l: Layout = {
      root: { kind: "split", id: "s0", axis: "row", sizes: [0.2, 0.3, 0.5], children: [lf("p1", f("a")), lf("p2", f("b")), lf("p3", f("c"))] },
      focus: "p1",
      next: 4,
    };
    expect(sizesOf(close(l, B).root).map((s) => +s.toFixed(6))).toEqual([0.5, 0.5]);
    expect(sizesOf(close(l, A).root).map((s) => +s.toFixed(6))).toEqual([0.5, 0.5]);
    expect(sizesOf(close(l, C).root).map((s) => +s.toFixed(6))).toEqual([0.2, 0.8]);
  });

  it("moveInto moves a tab to another leaf, focused and active", () => {
    const l = open(split(withTabs(f("a"), f("b")), blank), f("c")); // [a][b c]
    const out = moveInto(l, leaves(l)[0].id, C);
    expect(keys(out)).toEqual([[A, C], [B]]);
    expect(focusedPane(out).active).toBe(C);
  });

  it("moveInto emptying a leaf prunes it", () => {
    const l = split(withTabs(f("a"), f("b")), blank); // [a][b]
    const out = moveInto(l, leaves(l)[0].id, B);
    expect(out.root.kind).toBe("leaf");
    expect(keys(out)).toEqual([[A, B]]);
  });

  it("new leaf ids are p<next>", () => {
    const l = split(withTabs(f("a")), blank);
    expect(leaves(l).map((p) => p.id)).toEqual(["p0", "p1"]);
    expect(l.next).toBe(2);
  });

  it("cycle, activate and mapTabs work per leaf", () => {
    let l = withTabs(f("a"), f("b"));
    expect(focusedPane(cycle(l, 1)).active).toBe(A);
    l = activate(l, l.focus, A);
    expect(focusedPane(l).active).toBe(A);
    const m = mapTabs(l, (t) => t);
    expect(keys(m)).toEqual(keys(l));
  });

  it("setSizes normalises and ignores a wrong count", () => {
    const l = split(withTabs(f("a")), blank);
    expect(sizesOf(setSizes(l, l.root.id, [1, 3]).root)).toEqual([0.25, 0.75]);
    expect(setSizes(l, l.root.id, [1, 1, 1])).toBe(l);
  });
});
