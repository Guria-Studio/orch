import { beforeEach, describe, expect, it } from "vitest";
import { buildIndex, cachedIndex, clearIndexes, isStale, markAllStale, rankPaths, storeIndex } from "./quickOpen";

const list = (paths: string[], truncated = false) => ({ paths, truncated, source: "git" });

describe("buildIndex", () => {
  it("keeps the root, the paths and the truncation", () => {
    const ix = buildIndex("/r", list(["a.ts", "src/b.ts"], true));
    expect(ix.root).toBe("/r");
    expect(ix.paths).toEqual(["a.ts", "src/b.ts"]);
    expect(ix.truncated).toBe(true);
  });
});

describe("rankPaths", () => {
  const ix = buildIndex("/r", list(Array.from({ length: 200 }, (_, i) => `src/file${i}.ts`).concat(["README.md"])));
  it("returns at most limit hits, each containing the query", () => {
    const { hits } = rankPaths(ix, "file", 10);
    expect(hits).toHaveLength(10);
    for (const h of hits) expect(h.path.toLowerCase()).toContain("file");
  });
  it("defaults to 50 hits", () => {
    expect(rankPaths(ix, "file").hits).toHaveLength(50);
  });
  it("matches ignoring case and finds nothing for a miss", () => {
    expect(rankPaths(ix, "readme").hits.map((h) => h.path)).toEqual(["README.md"]);
    expect(rankPaths(ix, "zzz").hits).toEqual([]);
  });
});

describe("the per-root cache", () => {
  beforeEach(() => clearIndexes());
  it("returns a stored index and nothing for another root", () => {
    const ix = buildIndex("/r", list(["a.ts"]));
    storeIndex(ix);
    expect(cachedIndex("/r")).toBe(ix);
    expect(cachedIndex("/other")).toBeUndefined();
  });
  it("markAllStale marks every stored index, and a new store is fresh", () => {
    const a = buildIndex("/a", list(["a.ts"]));
    const b = buildIndex("/b", list(["b.ts"]));
    storeIndex(a);
    storeIndex(b);
    expect(isStale(a)).toBe(false);
    markAllStale();
    expect(isStale(a)).toBe(true);
    expect(isStale(b)).toBe(true);
    const fresh = buildIndex("/a", list(["a.ts"]));
    storeIndex(fresh);
    expect(isStale(fresh)).toBe(false);
  });
});
