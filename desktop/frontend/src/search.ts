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
};

export type SearchAction =
  | { type: "start"; id: string; query: string; matchCase: boolean }
  | { type: "event"; event: SearchEventData }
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
};

const byPath = (a: SearchGroup, b: SearchGroup) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0);

export function searchReducer(s: SearchState, a: SearchAction): SearchState {
  switch (a.type) {
    case "clear":
      return { ...initialSearch, query: s.query, matchCase: s.matchCase };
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
      return {
        ...s,
        groups,
        total: s.total + added,
        fileCount: groups.length,
        running: e.done ? false : s.running,
        truncated: e.truncated || s.truncated,
        error: e.errorCode || e.error ? { text: e.error ?? "", code: e.errorCode ?? "", params: e.params ?? null } : s.error,
      };
    }
  }
}
