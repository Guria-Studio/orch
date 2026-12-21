import { describe, expect, it } from "vitest";
import { FOLDED_HOSTS_KEY, readFoldedHosts, writeFoldedHosts } from "./hostFold";

const memory = (init: Record<string, string> = {}): Storage => {
  const m = new Map(Object.entries(init));
  return {
    get length() {
      return m.size;
    },
    clear: () => m.clear(),
    getItem: (k) => m.get(k) ?? null,
    key: (i) => [...m.keys()][i] ?? null,
    removeItem: (k) => void m.delete(k),
    setItem: (k, v) => void m.set(k, v),
  };
};

describe("hostFold", () => {
  it("reads back what was written, sorted", () => {
    const s = memory();
    writeFoldedHosts(s, new Set(["b", "a"]));
    expect(s.getItem(FOLDED_HOSTS_KEY)).toBe('["a","b"]');
    expect(readFoldedHosts(s)).toEqual(new Set(["a", "b"]));
  });

  it.each([["missing", {}], ["bad json", { [FOLDED_HOSTS_KEY]: "{" }], ["a number", { [FOLDED_HOSTS_KEY]: "42" }], ["numbers", { [FOLDED_HOSTS_KEY]: "[1,2]" }]])(
    "reads %s as empty",
    (_n, init) => {
      expect(readFoldedHosts(memory(init)).size).toBe(0);
    },
  );

  it("tolerates a null storage", () => {
    expect(readFoldedHosts(null).size).toBe(0);
    expect(() => writeFoldedHosts(null, new Set(["a"]))).not.toThrow();
  });

  it("does not throw when setItem does", () => {
    const s = memory();
    s.setItem = () => {
      throw new Error("quota");
    };
    expect(() => writeFoldedHosts(s, new Set(["a"]))).not.toThrow();
  });
});
