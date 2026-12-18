import { describe, expect, it } from "vitest";
import { HISTORY_MAX, loadHistory, remember, saveHistory, step, wantsHistory, type Nav } from "./promptHistory";

describe("remember", () => {
  it("keeps the last 100, newest last, without empty or repeated entries", () => {
    let h = remember([], { text: "a" });
    h = remember(h, { text: "  " });
    h = remember(h, { text: "a" });
    h = remember(h, { text: "b", mentions: ["x.go"] });
    expect(h).toEqual([{ text: "a" }, { text: "b", mentions: ["x.go"] }]);
    let many: { text: string }[] = [];
    for (let i = 0; i < HISTORY_MAX + 5; i++) many = remember(many, { text: `p${i}` });
    expect(many).toHaveLength(HISTORY_MAX);
    expect(many[0].text).toBe("p5");
  });
});

describe("step", () => {
  const list = [{ text: "one" }, { text: "two" }, { text: "three" }];
  const start: Nav = { index: null, draft: { text: "" } };

  it("walks back with up, forward with down, and returns to the draft", () => {
    let r = step(list, start, "up", { text: "draft" })!;
    expect(r.entry.text).toBe("three");
    r = step(list, r.nav, "up", r.entry)!;
    expect(r.entry.text).toBe("two");
    r = step(list, r.nav, "up", r.entry)!;
    r = step(list, r.nav, "up", r.entry)!; // stays at the oldest
    expect(r.entry.text).toBe("one");
    r = step(list, r.nav, "down", r.entry)!;
    expect(r.entry.text).toBe("two");
    r = step(list, r.nav, "down", r.entry)!;
    r = step(list, r.nav, "down", r.entry)!;
    expect(r.entry.text).toBe("draft"); // what was being typed comes back
    expect(r.nav.index).toBeNull();
  });

  it("does nothing with no history, or down when not navigating", () => {
    expect(step([], start, "up", { text: "" })).toBeNull();
    expect(step(list, start, "down", { text: "" })).toBeNull();
  });
});

describe("wantsHistory", () => {
  it("takes up on an empty box or with the caret at the start, down only while navigating", () => {
    const k = (key: string, o: Partial<Parameters<typeof wantsHistory>[0]> = {}) =>
      wantsHistory({ key, text: "", caretStart: 0, caretEnd: 0, navigating: false, unchanged: false, popover: false, composing: false, ...o });
    expect(k("ArrowUp")).toBe(true);
    expect(k("ArrowUp", { text: "abc", caretStart: 0, caretEnd: 0 })).toBe(true);
    expect(k("ArrowUp", { text: "abc", caretStart: 2, caretEnd: 2 })).toBe(false);
    expect(k("ArrowUp", { text: "abc", caretStart: 0, caretEnd: 3 })).toBe(false); // a selection
    expect(k("ArrowUp", { text: "abc", caretStart: 3, caretEnd: 3, navigating: true, unchanged: true })).toBe(true);
    expect(k("ArrowDown")).toBe(false);
    expect(k("ArrowDown", { text: "abc", caretStart: 3, caretEnd: 3, navigating: true, unchanged: true })).toBe(true);
    expect(k("ArrowUp", { popover: true })).toBe(false); // the menu takes the arrows
    expect(k("ArrowUp", { composing: true })).toBe(false);
    expect(k("Enter")).toBe(false);
  });
});

describe("storage", () => {
  it("keeps each folder's prompts apart, text only, and survives a broken store", () => {
    const mem = new Map<string, string>();
    const store = { getItem: (k: string) => mem.get(k) ?? null, setItem: (k: string, v: string) => void mem.set(k, v) };
    saveHistory("/a", [{ text: "hi", mentions: ["x.go"] }], store);
    expect(loadHistory("/a", store)).toEqual([{ text: "hi", mentions: ["x.go"] }]);
    expect(loadHistory("/b", store)).toEqual([]);
    mem.set("orch.promptHistory:/c", "not json");
    expect(loadHistory("/c", store)).toEqual([]);
    mem.set("orch.promptHistory:/d", JSON.stringify([{ text: 1 }, { text: "ok", images: ["data:"] }]));
    expect(loadHistory("/d", store)).toEqual([{ text: "ok" }]); // only text and mentions come back
    const broken = { getItem: () => { throw new Error("denied"); }, setItem: () => { throw new Error("denied"); } };
    expect(loadHistory("/a", broken)).toEqual([]);
    expect(() => saveHistory("/a", [{ text: "x" }], broken)).not.toThrow();
  });
});
