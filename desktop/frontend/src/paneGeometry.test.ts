import { describe, expect, it } from "vitest";
import { dividers, rects, SPLIT_MIN } from "./paneGeometry";
import type { Leaf, Node } from "./paneTree";

const leaf = (id: string): Leaf => ({ kind: "leaf", id, tabs: [], active: "" });
const row = (id: string, sizes: number[], children: Node[]): Node => ({ kind: "split", id, axis: "row", sizes, children });
const col = (id: string, sizes: number[], children: Node[]): Node => ({ kind: "split", id, axis: "column", sizes, children });

const grid = (): Node =>
  col("s0", [0.5, 0.5], [row("s1", [0.5, 0.5], [leaf("a"), leaf("b")]), row("s2", [0.5, 0.5], [leaf("c"), leaf("d")])]);

describe("paneGeometry", () => {
  it("SPLIT_MIN is 240", () => expect(SPLIT_MIN).toBe(240));

  it("rects of a row 0.3/0.7 gives x 0 / 0.3 and widths 0.3 / 0.7", () => {
    const r = rects(row("s", [0.3, 0.7], [leaf("a"), leaf("b")]));
    expect(r.a).toEqual({ x: 0, y: 0, w: 0.3, h: 1 });
    expect(r.b.x).toBeCloseTo(0.3);
    expect(r.b.w).toBeCloseTo(0.7);
    expect(r.b.h).toBe(1);
  });

  it("rects of a lone leaf is the whole middle", () => {
    expect(rects(leaf("a"))).toEqual({ a: { x: 0, y: 0, w: 1, h: 1 } });
  });

  it("rects of a 2 x 2 grid gives four quarter rects", () => {
    expect(rects(grid())).toEqual({
      a: { x: 0, y: 0, w: 0.5, h: 0.5 },
      b: { x: 0.5, y: 0, w: 0.5, h: 0.5 },
      c: { x: 0, y: 0.5, w: 0.5, h: 0.5 },
      d: { x: 0.5, y: 0.5, w: 0.5, h: 0.5 },
    });
  });

  it("dividers of a row of three gives two vertical dividers at the boundaries", () => {
    const third = 1 / 3;
    const ds = dividers(row("s", [third, third, third], [leaf("a"), leaf("b"), leaf("c")]));
    expect(ds).toHaveLength(2);
    expect(ds.map((d) => [d.split, d.index, d.axis, d.from, d.to])).toEqual([
      ["s", 0, "row", 0, 1],
      ["s", 1, "row", 0, 1],
    ]);
    expect(ds[0].at).toBeCloseTo(third);
    expect(ds[1].at).toBeCloseTo(2 * third);
  });

  it("dividers of a 2 x 2 grid gives three dividers, the inner ones spanning their row", () => {
    const ds = dividers(grid());
    expect(ds).toHaveLength(3);
    expect(ds).toContainEqual({ split: "s0", index: 0, axis: "column", at: 0.5, from: 0, to: 1 });
    expect(ds).toContainEqual({ split: "s1", index: 0, axis: "row", at: 0.5, from: 0, to: 0.5 });
    expect(ds).toContainEqual({ split: "s2", index: 0, axis: "row", at: 0.5, from: 0.5, to: 1 });
  });
});
