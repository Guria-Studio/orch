// Project search state (C8): the reducer behind the Search tab. Pure, so the
// rule that results of two searches never mix (FR-19) is tested here and not
// in the component.

export type SearchMatchData = { line: number; column: number; text: string; ranges: number[][] | null };
export type SearchFileData = { path: string; matches: SearchMatchData[] | null };
/** SearchEvent as the Go side sends it (desktop/search.go), `files` being this batch only. */
export type SearchEventData = {
  id: string;
  files: SearchFileData[] | null;
  done: boolean;
  truncated: string;
  error?: string;
  errorCode?: string;
  params?: { [name: string]: string | undefined } | null;
};

export type SearchGroup = { path: string; matches: SearchMatchData[] };
export type SearchError = { text: string; code: string; params: { [name: string]: string | undefined } | null };

export type SearchState = {
  id: string;
  query: string;
  matchCase: boolean;
  /** Sorted by path. */
  groups: SearchGroup[];
  total: number;
  fileCount: number;
  running: boolean;
  /** "" | "results" | "time" | "output" */
  truncated: string;
  error: SearchError | null;
  /** Index into flatMatches, or -1 when no row is selected. */
  selected: number;
};

export type SearchAction =
  | { type: "start"; id: string; query: string; matchCase: boolean }
  | { type: "event"; event: SearchEventData }
  /** Esc, a new query or closing the panel: the id is forgotten, so later events are dropped (FR-19). */
  | { type: "cancel" }
  | { type: "move"; delta: number }
  | { type: "clear" };

export const initialSearch: SearchState = {
  id: "",
  query: "",
  matchCase: false,
  groups: [],
  total: 0,
  fileCount: 0,
  running: false,
  truncated: "",
  error: null,
  selected: -1,
};

const byPath = (a: SearchGroup, b: SearchGroup) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0);

/** An empty or blank query shows no results and runs nothing. */
export function shouldRun(query: string): boolean {
  return query.trim() !== "";
}

/** The inputs of "{count} results in {files} files". */
export function summaryVars(s: Pick<SearchState, "total" | "fileCount">): { count: string; files: string } {
  return { count: String(s.total), files: String(s.fileCount) };
}

export type FlatMatch = { path: string; match: SearchMatchData };

/** Every match in display order: the rows ↑/↓ walk over. */
export function flatMatches(s: Pick<SearchState, "groups">): FlatMatch[] {
  return s.groups.flatMap((g) => g.matches.map((match) => ({ path: g.path, match })));
}

/** The selected row, or null when none is. */
export function selectedMatch(s: Pick<SearchState, "groups" | "selected">): FlatMatch | null {
  return s.selected < 0 ? null : (flatMatches(s)[s.selected] ?? null);
}

/** Moves the selection by `delta` rows across groups, stopping at both ends. Returns `s` itself when nothing changes. */
export function moveSelection(s: SearchState, delta: number): SearchState {
  const n = s.total === 0 ? 0 : flatMatches(s).length;
  if (n === 0) return s;
  const next = Math.min(n - 1, Math.max(0, s.selected < 0 ? (delta > 0 ? 0 : n - 1) : s.selected + delta));
  return next === s.selected ? s : { ...s, selected: next };
}

export type Segment = { text: string; marked: boolean };

/** Splits a snippet into plain and marked parts by [start, end) ranges; unusable ranges are skipped. */
export function highlightSegments(text: string, ranges: number[][] | null | undefined): Segment[] {
  const out: Segment[] = [];
  let at = 0;
  const sorted = [...(ranges ?? [])].filter((r) => r.length >= 2).sort((a, b) => a[0] - b[0]);
  for (const [from, to] of sorted) {
    const start = Math.max(from, at);
    const end = Math.min(to, text.length);
    if (start >= end) continue;
    if (start > at) out.push({ text: text.slice(at, start), marked: false });
    out.push({ text: text.slice(start, end), marked: true });
    at = end;
  }
  if (at < text.length) out.push({ text: text.slice(at), marked: false });
  return out;
}

export type SearchNotice =
  | { kind: "error"; code: string; text: string; params: SearchError["params"] }
  | { kind: "truncated"; key: string }
  | { kind: "empty"; key: "nav.search.empty" };

/** The one notice to show: an error first (never "no results" after a failure), then truncation, then none found. */
export function searchNotice(s: SearchState): SearchNotice | null {
  if (!s.id) return null; // never ran, or cancelled
  if (s.error) return { kind: "error", code: s.error.code, text: s.error.text, params: s.error.params };
  if (s.truncated) return { kind: "truncated", key: `nav.search.truncated.${s.truncated}` };
  if (!s.running && s.total === 0) return { kind: "empty", key: "nav.search.empty" };
  return null;
}

export function searchReducer(s: SearchState, a: SearchAction): SearchState {
  switch (a.type) {
    case "clear":
      return { ...initialSearch, query: s.query, matchCase: s.matchCase };
    case "move":
      return moveSelection(s, a.delta);
    case "cancel":
      return s.id === "" && !s.running ? s : { ...s, id: "", running: false };
    case "start":
      // The page sets the id before calling Search.Start, so the first batch
      // always has a known id.
      return { ...initialSearch, id: a.id, query: a.query, matchCase: a.matchCase, running: true };
    case "event": {
      const e = a.event;
      if (e.id !== s.id) return s; // another search's: dropped
      const byName = new Map(s.groups.map((g) => [g.path, g]));
      let added = 0;
      for (const f of e.files ?? []) {
        const matches = f.matches ?? [];
        added += matches.length;
        const had = byName.get(f.path);
        byName.set(f.path, { path: f.path, matches: had ? [...had.matches, ...matches] : matches });
      }
      const groups = [...byName.values()].sort(byPath);
      // Rows can slot in before the selected one; keep the selection on the same match.
      let selected = s.selected;
      const cur = selectedMatch(s);
      if (cur) {
        const at = flatMatches({ groups }).findIndex((m) => m.path === cur.path && m.match === cur.match);
        selected = at;
      }
      return {
        ...s,
        groups,
        total: s.total + added,
        fileCount: groups.length,
        selected,
        running: e.done ? false : s.running,
        truncated: e.truncated || s.truncated,
        error: e.errorCode || e.error ? { text: e.error ?? "", code: e.errorCode ?? "", params: e.params ?? null } : s.error,
      };
    }
  }
}
