import { describe, expect, it } from "vitest";
import { anyVisible } from "./canvasView.saved";
import { GRAPH_VIEWS_KEY, MAX_VIEWS, loadView, saveView } from "./graphViews";

class MemStore implements Storage {
  m = new Map<string, string>();
  get length() {
    return this.m.size;
  }
  clear() {
    this.m.clear();
  }
  getItem(k: string) {
    return this.m.get(k) ?? null;
  }
  key(i: number) {
    return [...this.m.keys()][i] ?? null;
  }
  removeItem(k: string) {
    this.m.delete(k);
  }
  setItem(k: string, v: string) {
    this.m.set(k, v);
  }
}

const throwing = (): Storage => {
  const boom = () => {
    throw new Error("blocked");
  };
  return { length: 0, clear: boom, getItem: boom, key: boom, removeItem: boom, setItem: boom };
};

describe("graphViews", () => {
  it("loads back what was saved", () => {
    const s = new MemStore();
    saveView("tasks:/p", { z: 1.5, cx: 800, cy: 120 }, s);
    expect(loadView("tasks:/p", s)).toEqual({ z: 1.5, cx: 800, cy: 120 });
    expect(loadView("tasks:/other", s)).toBeNull();
  });

  it("keeps 200 of 201 saves, dropping the least recently used", () => {
    const s = new MemStore();
    for (let i = 0; i <= MAX_VIEWS; i++) saveView(`k${i}`, { z: 1, cx: i, cy: 0 }, s);
    const doc = JSON.parse(s.getItem(GRAPH_VIEWS_KEY)!);
    expect(Object.keys(doc.views)).toHaveLength(MAX_VIEWS);
    expect(loadView("k0", s)).toBeNull();
    expect(loadView("k1", s)).not.toBeNull();
    expect(loadView(`k${MAX_VIEWS}`, s)).not.toBeNull();
  });

  it("counts a load as a use: the view just opened outlives older ones", () => {
    const s = new MemStore();
    for (let i = 0; i < MAX_VIEWS; i++) saveView(`k${i}`, { z: 1, cx: i, cy: 0 }, s);
    expect(loadView("k0", s)).not.toBeNull();
    saveView("extra", { z: 1, cx: 0, cy: 0 }, s);
    expect(loadView("k0", s)).not.toBeNull();
    expect(loadView("k1", s)).toBeNull();
  });

  it("loads null from a corrupt entry and from another version", () => {
    const s = new MemStore();
    s.setItem(GRAPH_VIEWS_KEY, "{not json");
    expect(loadView("a", s)).toBeNull();
    s.setItem(GRAPH_VIEWS_KEY, JSON.stringify({ v: 2, views: { a: { z: 1, cx: 0, cy: 0, t: 1 } } }));
    expect(loadView("a", s)).toBeNull();
    s.setItem(GRAPH_VIEWS_KEY, JSON.stringify({ v: 1, views: { a: { z: "big", cx: 0, cy: 0, t: 1 } } }));
    expect(loadView("a", s)).toBeNull();
  });

  it("overwrites a corrupt entry on the next save", () => {
    const s = new MemStore();
    s.setItem(GRAPH_VIEWS_KEY, "garbage");
    saveView("a", { z: 2, cx: 1, cy: 1 }, s);
    expect(loadView("a", s)).toEqual({ z: 2, cx: 1, cy: 1 });
  });

  it("neither loads nor throws on a store that throws", () => {
    expect(loadView("a", throwing())).toBeNull();
    expect(() => saveView("a", { z: 1, cx: 0, cy: 0 }, throwing())).not.toThrow();
  });

  it("remembers nothing for the empty key", () => {
    const s = new MemStore();
    saveView("", { z: 1, cx: 0, cy: 0 }, s);
    expect(s.getItem(GRAPH_VIEWS_KEY)).toBeNull();
    expect(loadView("", s)).toBeNull();
  });
});

describe("anyVisible", () => {
  const port = { w: 800, h: 400 };
  const card = { x: 1400, y: 180, w: 100, h: 40 };
  it("is true when a card overlaps the viewport", () => {
    expect(anyVisible({ z: 1.5, x: -1400, y: -100 }, port, [card])).toBe(true);
  });
  it("is false when every card is off screen, and for no cards", () => {
    expect(anyVisible({ z: 1, x: 0, y: 0 }, port, [card])).toBe(false);
    expect(anyVisible({ z: 1, x: 0, y: 0 }, port, [])).toBe(false);
  });
  it("does not count a card that only touches the edge", () => {
    expect(anyVisible({ z: 1, x: -1500, y: 0 }, port, [card])).toBe(false);
  });
});
