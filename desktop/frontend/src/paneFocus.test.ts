import { describe, expect, it } from "vitest";
import { focusTarget, neighbour } from "./paneFocus";
import { rects } from "./paneGeometry";
import type { Axis, Layout, Node } from "./paneTree";

const leaf = (id: string): Node => ({ kind: "leaf", id, tabs: [], active: "" });
const split = (id: string, axis: Axis, sizes: number[], children: Node[]): Node => ({ kind: "split", id, axis, sizes, children });
const layout = (root: Node, focus: string): Layout => ({ root, focus, next: 99 });

// Two rows of two: p0 p1 / p2 p3 (reading order is p0, p1, p2, p3).
const grid = (): Layout =>
  layout(
    split("s0", "column", [0.5, 0.5], [split("r0", "row", [0.5, 0.5], [leaf("p0"), leaf("p1")]), split("r1", "row", [0.5, 0.5], [leaf("p2"), leaf("p3")])]),
    "p0",
  );

describe("focusTarget ⌘1–⌘9", () => {
  it("focusPane4 is the bottom-right leaf of a 2 × 2 grid", () => {
    const l = grid();
    expect(focusTarget(l, "focusPane4", rects(l.root))).toBe("p3");
  });
  it("focusPane1 is the top-left leaf, in reading order", () => {
    const l = grid();
    expect(focusTarget(l, "focusPane1", rects(l.root))).toBe("p0");
    expect(focusTarget(l, "focusPane2", rects(l.root))).toBe("p1");
    expect(focusTarget(l, "focusPane3", rects(l.root))).toBe("p2");
  });
  it("focusPane5 in a grid of four is null (past the last leaf)", () => {
    const l = grid();
    expect(focusTarget(l, "focusPane5", rects(l.root))).toBeNull();
  });
  it("counts leaves by reading order, not by the order the tree was built in", () => {
    // A column whose first child is a row of two: reading order is top-left, top-right, then the bottom leaf.
    const l = layout(split("s0", "column", [0.5, 0.5], [split("r0", "row", [0.5, 0.5], [leaf("a"), leaf("b")]), leaf("c")]), "a");
    expect(focusTarget(l, "focusPane3", rects(l.root))).toBe("c");
  });
});

describe("neighbour ⌃⌘ + arrow", () => {
  it("focusLeft from the bottom-right leaf is the bottom-left", () => {
    const l = { ...grid(), focus: "p3" };
    expect(focusTarget(l, "focusLeft", rects(l.root))).toBe("p2");
  });
  it("focusUp from the bottom-right leaf is the top-right", () => {
    const l = { ...grid(), focus: "p3" };
    expect(focusTarget(l, "focusUp", rects(l.root))).toBe("p1");
  });
  it("focusRight from the bottom-right leaf is null, the window's edge", () => {
    const l = { ...grid(), focus: "p3" };
    expect(focusTarget(l, "focusRight", rects(l.root))).toBeNull();
  });
  it("focusDown and focusLeft from the top-left leaf are null at the edges", () => {
    const l = grid();
    expect(focusTarget(l, "focusLeft", rects(l.root))).toBeNull();
    expect(focusTarget(l, "focusUp", rects(l.root))).toBeNull();
    expect(focusTarget(l, "focusDown", rects(l.root))).toBe("p2");
    expect(focusTarget(l, "focusRight", rects(l.root))).toBe("p1");
  });
  it("in a row [A] [column B/C], focusRight from A is B: equal overlap, the tie goes to the top", () => {
    const l = layout(split("s0", "row", [0.5, 0.5], [leaf("A"), split("c0", "column", [0.5, 0.5], [leaf("B"), leaf("C")])]), "A");
    expect(focusTarget(l, "focusRight", rects(l.root))).toBe("B");
  });
  it("picks the neighbour with the larger overlap, not the top one", () => {
    // B is 30 % of the height, C is 70 %: A (full height) overlaps C more.
    const l = layout(split("s0", "row", [0.5, 0.5], [leaf("A"), split("c0", "column", [0.3, 0.7], [leaf("B"), leaf("C")])]), "A");
    expect(neighbour(l, "A", "right", rects(l.root))).toBe("C");
  });
  it("neighbour finds nothing across an edge no leaf touches", () => {
    const l = grid();
    expect(neighbour(l, "p0", "top", rects(l.root))).toBeNull();
  });
});
