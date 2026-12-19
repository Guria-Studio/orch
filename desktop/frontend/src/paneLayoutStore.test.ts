import { describe, expect, it } from "vitest";
import { initialLayout, legacyRatio, loadShape, migrateSplit, saveShape } from "./paneLayoutStore";
import { EMPTY, leaves, open, split, type Layout, type Node } from "./paneTree";
import type { Tab } from "./tabs";

// The shape saved to orch.layout and loaded back (arch 007 C19, D18). Pure: a
// store is a Map behind the Storage methods the module uses.

function memory(init: Record<string, string> = {}): Storage {
  const m = new Map(Object.entries(init));
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, String(v)), removeItem: (k) => void m.delete(k) } as Storage;
}
const throwing = {
  getItem: () => {
    throw new Error("blocked");
  },
  setItem: () => {
    throw new Error("blocked");
  },
  removeItem: () => {
    throw new Error("blocked");
  },
} as unknown as Storage;

const term = (id: string, remote?: string): Tab => ({ kind: "terminal", id, root: "", ...(remote ? { remote } : {}) });
const file = (path: string): Tab => ({ kind: "file", root: "/w", path });
const leaf = (id: string, ...tabs: Tab[]): Node => ({ kind: "leaf", id, tabs, active: tabs[0] ? `${tabs[0].kind}` : "" });

// 2 × 2: a left column of two local panes, a right column of two `devbox` terminals (30 / 70 high).
const grid: Layout = {
  focus: "p1",
  next: 9,
  root: {
    kind: "split",
    id: "s0",
    axis: "row",
    sizes: [0.5, 0.5],
    children: [
      { kind: "split", id: "s1", axis: "column", sizes: [0.5, 0.5], children: [leaf("p1", file("a")), leaf("p2", file("b"))] },
      { kind: "split", id: "s2", axis: "column", sizes: [0.3, 0.7], children: [leaf("p3", term("t1", "devbox:one")), leaf("p4", term("t2", "devbox:two"))] },
    ],
  },
};

describe("the saved shape", () => {
  it("a 2 × 2 grid whose right column holds two devbox terminals loads back as a column of two pending leaves with their proportion", () => {
    const store = memory();
    saveShape(grid, store);
    const { layout, waiting } = loadShape(store);
    expect(layout.root.kind).toBe("split");
    if (layout.root.kind !== "split") return;
    expect(layout.root.axis).toBe("column");
    expect(layout.root.sizes[0]).toBeCloseTo(0.3);
    expect(layout.root.sizes[1]).toBeCloseTo(0.7);
    const all = leaves(layout);
    expect(all.map((p) => p.tabs.length)).toEqual([0, 0]);
    expect(all.map((p) => waiting[p.id])).toEqual([["devbox:one"], ["devbox:two"]]);
    expect(layout.focus).toBe(all[0].id);
    // Only remote ids were written: no tab id, no file.
    expect(JSON.stringify(JSON.parse(store.getItem("orch.layout")!))).not.toContain("t1");
  });

  it("initialLayout reads the same shape", () => {
    const store = memory();
    saveShape(grid, store);
    expect(leaves(initialLayout(store))).toHaveLength(2);
  });

  it("a leaf still waiting is saved with its ids, so a launch that never connects keeps the shape", () => {
    const store = memory();
    saveShape(grid, store);
    const { layout, waiting } = loadShape(store);
    const again = memory();
    saveShape(layout, again, waiting);
    expect(leaves(loadShape(again).layout)).toHaveLength(2);
  });

  it("a shape with only local tabs loads as one empty leaf", () => {
    const store = memory();
    saveShape(split(open(open(EMPTY, file("a")), file("b")), file("blank")), store);
    expect(initialLayout(store)).toBe(EMPTY);
  });

  it("a corrupt entry and a v: 2 entry load EMPTY", () => {
    expect(initialLayout(memory({ "orch.layout": "{not json" }))).toBe(EMPTY);
    expect(initialLayout(memory({ "orch.layout": JSON.stringify({ v: 2, root: { leaf: ["devbox:one"] } }) }))).toBe(EMPTY);
    expect(initialLayout(memory({ "orch.layout": JSON.stringify({ v: 1, root: { axis: "row", sizes: [1], children: [{ leaf: ["a:b"] }] } }) }))).toBe(EMPTY);
    expect(initialLayout(memory({ "orch.layout": JSON.stringify({ v: 1, root: { leaf: [1] } }) }))).toBe(EMPTY);
    expect(initialLayout(memory())).toBe(EMPTY);
  });

  it("a throwing store loads EMPTY and saving does not throw", () => {
    expect(initialLayout(throwing)).toBe(EMPTY);
    expect(() => saveShape(grid, throwing)).not.toThrow();
  });
});

describe("orch.split", () => {
  const two = () => split(open(EMPTY, file("a")), file("blank"));

  it("with no orch.layout, the first split takes the ratio as its sizes and the key is removed", () => {
    const store = memory({ "orch.split": "0.3" });
    const ratio = legacyRatio(store);
    expect(ratio).toBe(0.3);
    const made = migrateSplit(open(EMPTY, file("a")), two(), ratio!, store);
    expect(made.root.kind === "split" && made.root.sizes).toEqual([0.3, 0.7]);
    expect(store.getItem("orch.split")).toBeNull();
  });

  it("is ignored with an orch.layout, or a value outside (0, 1) or not a number", () => {
    expect(legacyRatio(memory({ "orch.split": "0.3", "orch.layout": "{}" }))).toBeNull();
    for (const bad of ["0", "1", "1.5", "-0.2", "wide", ""]) expect(legacyRatio(memory({ "orch.split": bad }))).toBeNull();
    expect(legacyRatio(memory())).toBeNull();
    expect(legacyRatio(throwing)).toBeNull();
  });

  it("leaves a change that is not the first split alone", () => {
    const store = memory({ "orch.split": "0.3" });
    const next = open(EMPTY, file("a"));
    expect(migrateSplit(EMPTY, next, 0.3, store)).toBe(next);
    expect(store.getItem("orch.split")).toBe("0.3");
  });
});
