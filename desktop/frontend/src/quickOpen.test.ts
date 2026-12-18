import { beforeEach, describe, expect, it } from "vitest";
import { buildIndex, cachedIndex, clearIndexes, isStale, markAllStale, rankPaths, storeIndex, type RankState } from "./quickOpen";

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

describe("rankPaths on real paths", () => {
  const REAL = [
    "desktop/frontend/src/editor.test.ts",
    "desktop/frontend/src/editor.ts",
    "desktop/frontend/src/shell/FileEditor.tsx",
    "desktop/frontend/src/shell/Files.tsx",
    "desktop/frontend/src/shell/QuickOpen.tsx",
    "desktop/frontend/src/quickOpen.ts",
    "desktop/frontend/src/composer.ts",
    "desktop/frontend/src/i18n/parts/files.ts",
    "internal/engine/dispatch.go",
    "README.md",
  ];
  const real = buildIndex("/r", list(REAL));
  const paths = (q: string, limit?: number) => rankPaths(real, q, limit).hits.map((h) => h.path);

  it("fe/edi lists shell/FileEditor.tsx", () => {
    expect(paths("fe/edi")).toContain("desktop/frontend/src/shell/FileEditor.tsx");
  });
  it("FileEditor puts FileEditor.tsx first", () => {
    expect(paths("FileEditor")[0]).toBe("desktop/frontend/src/shell/FileEditor.tsx");
  });
  it("editor.ts ranks editor.ts above editor.test.ts", () => {
    const got = paths("editor.ts");
    expect(got).toContain("desktop/frontend/src/editor.test.ts");
    expect(got.indexOf("desktop/frontend/src/editor.ts")).toBeLessThan(got.indexOf("desktop/frontend/src/editor.test.ts"));
  });
  it("returns nothing when no path has the query in order", () => {
    expect(paths("xyzzy")).toEqual([]);
    expect(paths("sdnipsid")).toEqual([]);
  });
  it("ignores case, in the query and in the paths", () => {
    expect(paths("FILEEDITOR")).toEqual(paths("fileeditor"));
    expect(paths("readme")).toEqual(["README.md"]);
  });
  it("prefers a segment start and a basename match over a scattered one", () => {
    expect(paths("qo")[0]).toBe("desktop/frontend/src/quickOpen.ts");
    expect(paths("dispatch")[0]).toBe("internal/engine/dispatch.go");
  });
  it("carries the matched positions, in order, on the matched characters", () => {
    for (const q of ["fe/edi", "FileEditor", "editor.ts", "qo"]) {
      for (const h of rankPaths(real, q).hits) {
        expect(h.positions).toHaveLength(q.length);
        expect(h.positions.every((p, i) => i === 0 || p > h.positions[i - 1])).toBe(true);
        expect(h.positions.map((p) => h.path[p].toLowerCase()).join("")).toBe(q.toLowerCase());
      }
    }
  });
  it("highlights the contiguous basename match, not a scattered earlier one", () => {
    const h = rankPaths(real, "FileEditor").hits[0];
    const start = h.path.indexOf("FileEditor");
    expect(h.positions).toEqual(Array.from({ length: 10 }, (_, i) => start + i));
  });
  it("an empty query lists the first paths with no positions", () => {
    const { hits } = rankPaths(real, "", 3);
    expect(hits.map((h) => h.path)).toEqual(REAL.slice(0, 3));
    expect(hits[0].positions).toEqual([]);
  });
  it("prefers the shorter path on a tie", () => {
    const ix = buildIndex("/r", list(["a/long/dir/name/x.ts", "x.ts"]));
    expect(rankPaths(ix, "x.ts").hits.map((h) => h.path)).toEqual(["x.ts", "a/long/dir/name/x.ts"]);
  });
});

describe("incremental narrowing", () => {
  const many = Array.from({ length: 3000 }, (_, i) => `pkg${i % 37}/dir${i % 11}/File${i}.${i % 2 ? "ts" : "tsx"}`);
  const ix = buildIndex("/r", list(many));
  it("extending a query gives the same hits as ranking from scratch", () => {
    let state: RankState | undefined;
    let q = "";
    for (const ch of "pkg3/fil1") {
      q += ch;
      const inc = rankPaths(ix, q, 50, state);
      expect(inc.hits).toEqual(rankPaths(ix, q).hits);
      state = inc.state;
    }
  });
  it("re-ranks only the previous matches", () => {
    const first = rankPaths(ix, "pkg1");
    const narrowed = rankPaths(ix, "pkg12", 50, first.state);
    expect(narrowed.state.matches.every((i) => first.state.matches.includes(i))).toBe(true);
    expect(narrowed.state.matches.length).toBeLessThan(first.state.matches.length);
  });
  it("ignores a state whose query is not a prefix of the new one", () => {
    const first = rankPaths(ix, "pkg1");
    expect(rankPaths(ix, "dir2", 50, first.state).hits).toEqual(rankPaths(ix, "dir2").hits);
    expect(rankPaths(ix, "pk", 50, first.state).hits).toEqual(rankPaths(ix, "pk").hits);
  });
  it("ignores a state ranked on another index", () => {
    const other = buildIndex("/o", list(["zzz.ts"]));
    const st = rankPaths(other, "z").state;
    expect(rankPaths(ix, "zz", 50, st).hits).toEqual(rankPaths(ix, "zz").hits);
  });
});

// NFR-6's target size, checked by what ranking does rather than how long it
// takes: a wall-clock bound flakes on a loaded CI runner (CHECKLIST rule 22).
describe("ranking at 50,000 paths", () => {
  const paths = Array.from({ length: 50_000 }, (_, i) => `src/module${i % 211}/component${i % 97}/Widget${i}Panel.tsx`);
  const big = buildIndex("/big", list(paths));

  it("returns exactly the top 50, each a real match of the query", () => {
    const { hits } = rankPaths(big, "widpan");
    expect(hits).toHaveLength(50);
    for (const h of hits) expect(h.positions).toHaveLength("widpan".length);
  });

  it("narrows the next keystroke from the previous matches, never more", () => {
    const first = rankPaths(big, "widpan");
    const next = rankPaths(big, "widpane", 50, first.state);
    expect(next.state.matches.length).toBeLessThanOrEqual(first.state.matches.length);
    expect(next.hits).toEqual(rankPaths(big, "widpane").hits);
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
