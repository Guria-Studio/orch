import { describe, expect, it } from "vitest";
import { initialSearch, searchReducer, type SearchEventData, type SearchState } from "./search";

// Fixtures shaped like the Go JSON of SearchEvent.
const match = (line: number, text = "foo bar") => ({ line, column: 1, text, ranges: [[0, 3]] as [number, number][] });
const batch = (id: string, files: { path: string; matches: ReturnType<typeof match>[] }[], extra: Partial<SearchEventData> = {}): SearchEventData => ({
  id,
  files,
  done: false,
  truncated: "",
  ...extra,
});

const started = (id = "a"): SearchState => searchReducer(initialSearch, { type: "start", id, query: "foo", matchCase: true });

describe("searchReducer", () => {
  it("start sets the current id, the query, and clears earlier results", () => {
    const s1 = searchReducer(started("a"), { type: "event", event: batch("a", [{ path: "x.ts", matches: [match(1)] }]) });
    const s2 = searchReducer(s1, { type: "start", id: "b", query: "bar", matchCase: false });
    expect(s2).toMatchObject({ id: "b", query: "bar", matchCase: false, groups: [], total: 0, fileCount: 0, running: true, truncated: "", error: null });
  });

  it("an event of the current id adds its files and the totals", () => {
    const s = searchReducer(started(), { type: "event", event: batch("a", [{ path: "a.ts", matches: [match(1), match(4)] }, { path: "b.ts", matches: [match(2)] }]) });
    expect(s.groups.map((g) => g.path)).toEqual(["a.ts", "b.ts"]);
    expect(s.total).toBe(3);
    expect(s.fileCount).toBe(2);
    expect(s.running).toBe(true);
  });

  it("drops an event of an older id", () => {
    const s0 = started("b");
    const s = searchReducer(s0, { type: "event", event: batch("a", [{ path: "a.ts", matches: [match(1)] }], { done: true }) });
    expect(s).toBe(s0);
    expect(s.running).toBe(true);
  });

  it("merges two batches of the same file into one group", () => {
    let s = searchReducer(started(), { type: "event", event: batch("a", [{ path: "a.ts", matches: [match(1)] }]) });
    s = searchReducer(s, { type: "event", event: batch("a", [{ path: "a.ts", matches: [match(9)] }]) });
    expect(s.groups).toHaveLength(1);
    expect(s.groups[0].matches.map((m) => m.line)).toEqual([1, 9]);
    expect(s.total).toBe(2);
    expect(s.fileCount).toBe(1);
  });

  it("keeps groups sorted by path across batches", () => {
    let s = searchReducer(started(), { type: "event", event: batch("a", [{ path: "src/z.ts", matches: [match(1)] }, { path: "a.ts", matches: [match(1)] }]) });
    s = searchReducer(s, { type: "event", event: batch("a", [{ path: "src/m.ts", matches: [match(1)] }]) });
    expect(s.groups.map((g) => g.path)).toEqual(["a.ts", "src/m.ts", "src/z.ts"]);
  });

  it("Done clears running and keeps the truncation", () => {
    const s = searchReducer(started(), { type: "event", event: batch("a", [], { done: true, truncated: "results" }) });
    expect(s.running).toBe(false);
    expect(s.truncated).toBe("results");
  });

  it("tolerates null files from Go", () => {
    const s = searchReducer(started(), { type: "event", event: { id: "a", files: null, done: true, truncated: "" } });
    expect(s.groups).toEqual([]);
    expect(s.running).toBe(false);
  });

  it("keeps an error with its code and params", () => {
    const s = searchReducer(started(), {
      type: "event",
      event: batch("a", [], { done: true, error: "bad query", errorCode: "search.bad_query", params: { why: "newline" } }),
    });
    expect(s.error).toEqual({ text: "bad query", code: "search.bad_query", params: { why: "newline" } });
    expect(s.running).toBe(false);
  });

  it("a later batch does not erase an error already kept", () => {
    let s = searchReducer(started(), { type: "event", event: batch("a", [], { error: "x", errorCode: "git.timeout" }) });
    s = searchReducer(s, { type: "event", event: batch("a", [], { done: true }) });
    expect(s.error?.code).toBe("git.timeout");
  });
});
