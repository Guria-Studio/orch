import { describe, expect, it } from "vitest";
import { dividers, SPLIT_MIN } from "./paneGeometry";
import { minSize, resize } from "./paneResize";
import type { Layout, Leaf, Node, Split } from "./paneTree";

const leaf = (id: string): Leaf => ({ kind: "leaf", id, tabs: [], active: "" });
const row = (id: string, a: Node, b: Node, sizes = [0.5, 0.5]): Split => ({ kind: "split", id, axis: "row", sizes, children: [a, b] });
const col = (id: string, a: Node, b: Node, sizes = [0.5, 0.5]): Split => ({ kind: "split", id, axis: "column", sizes, children: [a, b] });
const layout = (root: Node): Layout => ({ root, focus: "a", next: 9 });

// Two rows of two panes: the root stacks r1 over r2.
const grid = () => layout(col("g", row("r1", leaf("a"), leaf("b")), row("r2", leaf("c"), leaf("d"))));
const BOX = { w: 2000, h: 2000 };

describe("minSize", () => {
  it("is SPLIT_MIN for a leaf", () => {
    expect(minSize(leaf("a"), "row")).toBe(SPLIT_MIN);
  });
  it("sums along the split's own axis and takes the largest across", () => {
    const two = row("r", leaf("a"), leaf("b"));
    expect(minSize(two, "row")).toBe(480);
    expect(minSize(two, "column")).toBe(240);
  });
});

describe("resize", () => {
  it("moves only the boundary of the top row of a 2 x 2 grid", () => {
    const l = grid();
    const d = dividers(l.root).find((x) => x.split === "r1")!;
    const root = resize(l, d, 0.3, BOX).root as Split;
    const [top, bottom] = root.children as Split[];
    expect(top.sizes[0]).toBeCloseTo(0.3);
    expect(top.sizes[1]).toBeCloseTo(0.7);
    expect(bottom.sizes).toEqual([0.5, 0.5]);
    expect(root.sizes).toEqual([0.5, 0.5]);
  });

  it("stops a drag past the minimum at 240 px", () => {
    const l = layout(row("r", leaf("a"), leaf("b")));
    const d = dividers(l.root)[0];
    const box = { w: 1000, h: 800 };
    const left = resize(l, d, 0.05, box).root as Split;
    expect(left.sizes[0] * box.w).toBeCloseTo(240);
    const right = resize(l, d, 0.99, box).root as Split;
    expect(right.sizes[1] * box.w).toBeCloseTo(240);
  });

  it("keeps a nested split's minimum on its side", () => {
    // The right child is two panes side by side: it needs 480 px.
    const l = layout(row("r", leaf("a"), row("n", leaf("b"), leaf("c"))));
    const d = dividers(l.root).find((x) => x.split === "r")!;
    const out = resize(l, d, 0.95, { w: 1200, h: 800 }).root as Split;
    expect(out.sizes[1] * 1200).toBeCloseTo(480);
  });

  it("moves one boundary of three and keeps the others' sizes", () => {
    const l = layout({ kind: "split", id: "r", axis: "row", sizes: [0.25, 0.25, 0.5], children: [leaf("a"), leaf("b"), leaf("c")] });
    const out = resize(l, dividers(l.root)[0], 0.35, BOX).root as Split;
    expect(out.sizes[0]).toBeCloseTo(0.35);
    expect(out.sizes[1]).toBeCloseTo(0.15);
    expect(out.sizes[2]).toBeCloseTo(0.5);
  });

  it("is a no-op when the pair has no room for both minimums", () => {
    const l = layout(row("r", leaf("a"), leaf("b")));
    expect(resize(l, dividers(l.root)[0], 0.2, { w: 400, h: 400 })).toBe(l);
  });
});
