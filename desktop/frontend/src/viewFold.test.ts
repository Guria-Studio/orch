import { describe, expect, it } from "vitest";
import { columnFolded, FOLDS_KEY, readFolds, writeFold } from "./viewFold";

const memory = (initial: Record<string, string> = {}): Storage => {
  const m = new Map(Object.entries(initial));
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) } as Storage;
};

describe("what the person folded", () => {
  it("is remembered by id, the other choices kept", () => {
    const s = memory();
    writeFold(s, "column:done", "folded");
    writeFold(s, "feed", "open");
    expect(readFolds(s)).toEqual({ "column:done": "folded", feed: "open" });
  });

  it.each(["{", "[1]", "null", '{"feed":"sideways"}'])("reads %s as no choice", (raw) => {
    expect(readFolds(memory({ [FOLDS_KEY]: raw }))).toEqual({});
  });

  it("never throws on a storage that does", () => {
    const broken = { getItem: () => { throw new Error("blocked"); }, setItem: () => { throw new Error("full"); } } as unknown as Storage;
    expect(readFolds(broken)).toEqual({});
    expect(() => writeFold(broken, "feed", "open")).not.toThrow();
    expect(() => writeFold(null, "feed", "open")).not.toThrow();
  });
});

describe("whether a column is folded", () => {
  it("folds an untouched empty one and opens one with tasks", () => {
    expect(columnFolded(undefined, 0)).toBe(true);
    expect(columnFolded(undefined, 3)).toBe(false);
  });

  it("keeps the person's choice over the count", () => {
    expect(columnFolded("open", 0)).toBe(false);
    expect(columnFolded("folded", 3)).toBe(true);
  });
});
