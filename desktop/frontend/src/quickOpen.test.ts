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

const REAL = [
  "desktop/frontend/src/composer.test.ts",
  "desktop/frontend/src/composer.ts",
  "desktop/frontend/src/editor.test.ts",
  "desktop/frontend/src/editor.ts",
  "desktop/frontend/src/i18n/parts/files.ts",
  "desktop/frontend/src/shell/composerControls.tsx",
  "desktop/frontend/src/shell/composerUI.tsx",
  "desktop/frontend/src/shell/fileMenu.test.ts",
  "desktop/frontend/src/shell/fileMenu.ts",
  "desktop/frontend/src/shell/FileEditorTabs.tsx",
  "desktop/frontend/src/shell/Files.tsx",
  "desktop/frontend/src/shell/FileEditor.tsx",
  "docs/arch/001-ide-navigation-and-task-review.md",
  "internal/engine/refill.go",
];

describe("rankPaths scoring", () => {
  const ix = buildIndex("/r", list(REAL));
  const top = (q: string) => rankPaths(ix, q).hits.map((h) => h.path);

  it("fe/edi lists shell/FileEditor.tsx (a subsequence across segments)", () => {
    expect(top("fe/edi")).toContain("desktop/frontend/src/shell/FileEditor.tsx");
  });
  it("FileEditor puts FileEditor.tsx first", () => {
    expect(top("FileEditor")[0]).toBe("desktop/frontend/src/shell/FileEditor.tsx");
  });
  it("editor.ts ranks editor.ts above editor.test.ts", () => {
    const r = top("editor.ts");
    const a = r.indexOf("desktop/frontend/src/editor.ts");
    const b = r.indexOf("desktop/frontend/src/editor.test.ts");
    expect(a).toBeGreaterThanOrEqual(0);
    expect(b).toBeGreaterThanOrEqual(0);
    expect(a).toBeLessThan(b);
  });
  it("returns nothing when no path contains the query in order", () => {
    expect(top("zq")).toEqual([]);
    expect(top("rotide")).toEqual([]);
  });
  it("ignores case", () => {
    expect(top("FILEEDITOR")).toEqual(top("fileeditor"));
    expect(top("fileeditor").length).toBeGreaterThan(0);
  });
  it("hits carry matched positions that spell the query", () => {
    for (const q of ["fe/edi", "EDITOR.ts"]) {
      const { hits } = rankPaths(ix, q);
      expect(hits.length).toBeGreaterThan(0);
      for (const h of hits) {
        expect(h.positions).toHaveLength(q.length);
        expect(h.positions.map((i) => h.path[i].toLowerCase()).join("")).toBe(q.toLowerCase());
        expect([...h.positions].sort((x, y) => x - y)).toEqual(h.positions);
      }
    }
  });
  it("prefers the basename and segment starts over a scattered match", () => {
    const j = buildIndex("/r", list(["a/b/c/xfoox.ts", "a/foo/bar.ts", "a/b/foo.ts"]));
    expect(rankPaths(j, "foo").hits[0].path).toBe("a/b/foo.ts");
  });
  it("prefers the shorter path on ties", () => {
    const j = buildIndex("/r", list(["long/dir/name/x.ts", "x.ts"]));
    expect(rankPaths(j, "x.ts").hits[0].path).toBe("x.ts");
  });
  it("scores a camelCase step as a segment start", () => {
    const j = buildIndex("/r", list(["src/foobar.ts", "src/fooBar.ts"]));
    expect(rankPaths(j, "fb").hits[0].path).toBe("src/fooBar.ts");
  });
  it("extending a query gives the same hits as ranking from scratch", () => {
    let state = rankPaths(ix, "f").state;
    for (const q of ["fe", "fe/", "fe/e", "fe/edi"]) {
      const inc = rankPaths(ix, q, 50, state);
      expect(inc.hits).toEqual(rankPaths(ix, q).hits);
      state = inc.state;
    }
  });
  it("re-ranks only the previous matches when the query extends", () => {
    const first = rankPaths(ix, "fe");
    const narrowed = rankPaths(ix, "fe/", 50, first.state);
    expect(narrowed.state.matches.every((i) => first.state.matches.includes(i))).toBe(true);
  });
  it("a shortened query is ranked from scratch", () => {
    const long = rankPaths(ix, "fe/edi");
    expect(rankPaths(ix, "fe", 50, long.state).hits).toEqual(rankPaths(ix, "fe").hits);
  });
  it("an empty query lists the first paths without positions", () => {
    const { hits } = rankPaths(ix, "", 3);
    expect(hits.map((h) => h.path)).toEqual(REAL.slice(0, 3));
    expect(hits[0].positions).toEqual([]);
  });
  it("top-K equals the head of a full ranking", () => {
    const big = buildIndex("/r", list(Array.from({ length: 300 }, (_, i) => `src/dir${i % 7}/file${i}.ts`)));
    const all = rankPaths(big, "sf", 1000).hits.map((h) => h.path);
    expect(rankPaths(big, "sf", 10).hits.map((h) => h.path)).toEqual(all.slice(0, 10));
  });
  it("ranks one keystroke over 50,000 paths in under 100 ms", () => {
    const dirs = ["internal", "desktop", "web", "cmd", "docs"];
    const paths = Array.from({ length: 50_000 }, (_, i) => `${dirs[i % 5]}/pkg${i % 311}/sub${i % 17}/File${i}.${i % 3 ? "ts" : "go"}`);
    const big = buildIndex("/r", list(paths));
    const first = rankPaths(big, "pk");
    const t0 = performance.now();
    rankPaths(big, "pkf1");
    const cold = performance.now() - t0;
    const t1 = performance.now();
    rankPaths(big, "pkf", 50, first.state);
    const warm = performance.now() - t1;
    console.log(`quickOpen 50k paths: from scratch ${cold.toFixed(1)} ms, narrowing ${warm.toFixed(1)} ms`);
    expect(cold).toBeLessThan(100);
    expect(warm).toBeLessThan(100);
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
