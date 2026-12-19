import { describe, expect, it } from "vitest";
import { dismiss, hintDismissed, readDismissals } from "./hidingHint";

const KEY = "orch.sidebar.hidingDismissed";

function store(initial?: string, failSet = false): Storage {
  const m = new Map<string, string>(initial === undefined ? [] : [[KEY, initial]]);
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => {
      if (failSet) throw new Error("quota");
      m.set(k, v);
    },
  } as unknown as Storage;
}

describe("hintDismissed", () => {
  const all = ["a", "b", "c", "d"];
  const hidden = ["c", "d"];

  it("is false with no dismissal", () => {
    expect(hintDismissed(undefined, all, hidden)).toBe(false);
  });

  it("is true after dismiss with the same ids", () => {
    const d = dismiss(store(), "/p", all, hidden)["/p"];
    expect(hintDismissed(d, all, hidden)).toBe(true);
  });

  it("is false when a new worktree appears", () => {
    const d = dismiss(store(), "/p", all, hidden)["/p"];
    expect(hintDismissed(d, [...all, "e"], hidden)).toBe(false);
  });

  it("is false when a visible worktree becomes hidden", () => {
    const d = dismiss(store(), "/p", all, hidden)["/p"];
    expect(hintDismissed(d, all, ["b", "c", "d"])).toBe(false);
  });

  it("stays true when a hidden worktree is removed", () => {
    const d = dismiss(store(), "/p", all, hidden)["/p"];
    expect(hintDismissed(d, ["a", "b", "c"], ["c"])).toBe(true);
  });
});

describe("readDismissals", () => {
  it.each([[undefined], ["not json"], ["[]"], [`{"/p": 3}`], ["null"]])("returns {} for %s", (raw) => {
    expect(readDismissals(store(raw))).toEqual({});
  });

  it("returns {} with no storage", () => {
    expect(readDismissals(null)).toEqual({});
  });

  it("drops malformed entries and keeps good ones", () => {
    const raw = JSON.stringify({ "/ok": { seen: ["a"], hidden: [] }, "/bad": { seen: [1], hidden: [] }, "/no": null });
    expect(readDismissals(store(raw))).toEqual({ "/ok": { seen: ["a"], hidden: [] } });
  });
});

describe("dismiss", () => {
  it("persists per project and keeps the others", () => {
    const s = store();
    dismiss(s, "/p", ["a"], []);
    const next = dismiss(s, "/q", ["b"], ["b"]);
    expect(Object.keys(next).sort()).toEqual(["/p", "/q"]);
    expect(readDismissals(s)).toEqual(next);
  });

  it("returns the map when setItem throws or storage is null", () => {
    expect(dismiss(store(undefined, true), "/p", ["a"], ["a"])).toEqual({ "/p": { seen: ["a"], hidden: ["a"] } });
    expect(dismiss(null, "/p", ["a"], ["a"])).toEqual({ "/p": { seen: ["a"], hidden: ["a"] } });
  });
});
