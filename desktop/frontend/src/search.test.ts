import { describe, expect, it } from "vitest";
import { en } from "./i18n/parts/navigation";
import { flatMatches, highlightSegments, initialSearch, moveSelection, searchNotice, searchReducer, selectedMatch, shouldRun, summaryVars, type SearchEventData, type SearchState } from "./search";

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

const withResults = (): SearchState =>
  searchReducer(started(), {
    type: "event",
    event: batch(
      "a",
      [
        { path: "a.ts", matches: [match(3), match(40)] },
        { path: "b.ts", matches: [match(7)] },
      ],
      { done: true },
    ),
  });

describe("grouping and totals", () => {
  it("lines 3 and 40 of one file and 7 of another give two groups and '3 results in 2 files'", () => {
    const s = withResults();
    expect(s.groups).toHaveLength(2);
    expect(s.groups[0].matches.map((m) => m.line)).toEqual([3, 40]);
    const v = summaryVars(s);
    expect(v).toEqual({ count: "3", files: "2" });
    const text = en["nav.search.summary"].replace("{count}", v.count).replace("{files}", v.files);
    expect(text).toBe("3 results in 2 files");
  });
});

describe("highlightSegments", () => {
  it("marks exactly the ranges and keeps the rest", () => {
    expect(
      highlightSegments("foo bar foo", [
        [0, 3],
        [8, 11],
      ]),
    ).toEqual([
      { text: "foo", marked: true },
      { text: " bar ", marked: false },
      { text: "foo", marked: true },
    ]);
  });
  it("without ranges the whole text is plain", () => {
    expect(highlightSegments("abc", null)).toEqual([{ text: "abc", marked: false }]);
    expect(highlightSegments("", [])).toEqual([]);
  });
  it("ignores empty, inverted or out-of-bounds ranges and clamps the end", () => {
    expect(
      highlightSegments("abcd", [
        [2, 2],
        [3, 1],
        [9, 12],
        [2, 99],
      ]),
    ).toEqual([
      { text: "ab", marked: false },
      { text: "cd", marked: true },
    ]);
  });
});

describe("selection", () => {
  it("flatMatches lists every match in group order", () => {
    expect(flatMatches(withResults()).map((m) => `${m.path}:${m.match.line}`)).toEqual(["a.ts:3", "a.ts:40", "b.ts:7"]);
  });
  it("moves across groups and stops at both ends", () => {
    let s = withResults();
    expect(selectedMatch(s)).toBeNull();
    s = moveSelection(s, 1);
    expect(selectedMatch(s)?.match.line).toBe(3);
    s = moveSelection(moveSelection(s, 1), 1);
    expect(selectedMatch(s)).toMatchObject({ path: "b.ts" });
    expect(moveSelection(s, 1)).toBe(s);
    s = moveSelection(moveSelection(moveSelection(s, -1), -1), -1);
    expect(selectedMatch(s)?.match.line).toBe(3);
  });
  it("on an empty list nothing is selected", () => {
    expect(selectedMatch(moveSelection(started(), 1))).toBeNull();
  });
  it("a new batch keeps the selection on the same row", () => {
    let s = moveSelection(withResults(), 1);
    s = searchReducer(s, { type: "event", event: batch("a", [{ path: "z.ts", matches: [match(1)] }]) });
    expect(selectedMatch(s)?.match.line).toBe(3);
  });
});

describe("shouldRun", () => {
  it("an empty or blank query runs nothing", () => {
    expect(shouldRun("")).toBe(false);
    expect(shouldRun("   \t")).toBe(false);
    expect(shouldRun(" a ")).toBe(true);
  });
});

describe("searchNotice", () => {
  it.each(["results", "time", "output"])("truncation by %s picks its notice", (why) => {
    const s = searchReducer(started(), { type: "event", event: batch("a", [{ path: "a.ts", matches: [match(1)] }], { done: true, truncated: why }) });
    expect(searchNotice(s)).toEqual({ kind: "truncated", key: `nav.search.truncated.${why}` });
  });
  it("zero matches with Done picks no results", () => {
    const s = searchReducer(started(), { type: "event", event: batch("a", [], { done: true }) });
    expect(searchNotice(s)).toEqual({ kind: "empty", key: "nav.search.empty" });
  });
  it("no notice while running or before any search", () => {
    expect(searchNotice(started())).toBeNull();
    expect(searchNotice(initialSearch)).toBeNull();
  });
  it("a git.missing error picks the error notice, not no results", () => {
    const s = searchReducer(started(), { type: "event", event: batch("a", [], { done: true, error: "git missing", errorCode: "git.missing" }) });
    expect(searchNotice(s)).toMatchObject({ kind: "error", code: "git.missing" });
  });
});

describe("cancel", () => {
  it("hides the indicator and no later event changes the state", () => {
    const s = searchReducer(started(), { type: "cancel" });
    expect(s.running).toBe(false);
    expect(searchNotice(s)).toBeNull();
    const after = searchReducer(s, { type: "event", event: batch("a", [{ path: "a.ts", matches: [match(1)] }], { done: true, error: "x", errorCode: "git.timeout" }) });
    expect(after).toBe(s);
  });
});
