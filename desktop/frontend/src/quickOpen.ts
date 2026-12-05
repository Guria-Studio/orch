import type { PathList } from "../bindings/github.com/Guria-Studio/orch/desktop/models";

// Quick open's pure half: the index of a scope's paths, a path-aware scorer
// with a top-K ranker, and the per-root cache. (composer's fuzzyScore is a
// different scorer and stays as it is.)

/** `lower[i]` and `base[i]` (offset of the basename) belong to `paths[i]`, computed once per index. */
export type PathIndex = { root: string; paths: string[]; lower: string[]; base: number[]; truncated: boolean; at: number };
export type Hit = { path: string; positions: number[] };
/** `matches`: the indexes into ix.paths that contain the query, ascending (the hits are the ranked head). */
export type RankState = { query: string; matches: number[] };

export function buildIndex(root: string, list: Pick<PathList, "paths" | "truncated">): PathIndex {
  const paths = list.paths ?? [];
  const lower = paths.map((p) => p.toLowerCase());
  const base = paths.map((p) => p.lastIndexOf("/") + 1);
  return { root, paths, lower, base, truncated: list.truncated, at: Date.now() };
}

const RUN = 4; // a character right after the previous match
const SEGMENT = 8; // a match at the start of a segment (after / . _ - or a camelCase step)
const IN_BASE = 3; // a match lying inside the basename
const GAP = 0.2; // each unmatched character inside the matched window
const LENGTH = 0.01; // shorter path wins a tie

const isSep = (c: number) => c === 47 /* / */ || c === 46 /* . */ || c === 95 /* _ */ || c === 45; /* - */
const isUpper = (c: number) => c >= 65 && c <= 90;
const isLowerCase = (c: number) => c >= 97 && c <= 122;

/**
 * Scores path (lower is its lower-case form) against q (lower-case): null when q is not a
 * subsequence of it. The window is found in O(path length): a forward scan to the earliest
 * end, then a backward scan from there to the tightest start. `pos` receives the positions.
 */
function scorePath(path: string, lower: string, base: number, q: string, pos: Int32Array): number | null {
  const n = q.length;
  let end = -1;
  for (let i = 0, k = 0; i < lower.length; i++) {
    if (lower.charCodeAt(i) === q.charCodeAt(k) && ++k === n) {
      end = i;
      break;
    }
  }
  if (end < 0) return null;
  for (let i = end, k = n - 1; k >= 0; i--) {
    if (lower.charCodeAt(i) === q.charCodeAt(k)) pos[k--] = i;
  }
  let score = 0;
  for (let k = 0; k < n; k++) {
    const p = pos[k];
    score += 1;
    if (k > 0 && p === pos[k - 1] + 1) score += RUN;
    if (p === 0 || isSep(path.charCodeAt(p - 1)) || (isUpper(path.charCodeAt(p)) && isLowerCase(path.charCodeAt(p - 1)))) score += SEGMENT;
    if (p >= base) score += IN_BASE;
  }
  score -= (pos[n - 1] - pos[0] + 1 - n) * GAP;
  return score - path.length * LENGTH;
}

/**
 * The best `limit` paths containing query as a case-insensitive subsequence, best first, with
 * the matched positions. When query extends prev.query only prev.matches are looked at.
 */
export function rankPaths(ix: PathIndex, query: string, limit = 50, prev?: RankState): { hits: Hit[]; state: RankState } {
  const q = query.toLowerCase();
  const pool = prev && q.startsWith(prev.query) ? prev.matches : undefined;
  const count = pool ? pool.length : ix.paths.length;
  const matches: number[] = [];
  // The top-K, kept sorted best first: score descending, then index ascending.
  const top: { idx: number; score: number; positions: number[] }[] = [];
  const pos = new Int32Array(q.length);
  for (let c = 0; c < count; c++) {
    const i = pool ? pool[c] : c;
    let score = 0;
    if (q !== "") {
      const s = scorePath(ix.paths[i], ix.lower[i], ix.base[i], q, pos);
      if (s === null) continue;
      score = s;
    }
    matches.push(i);
    if (limit <= 0 || (top.length === limit && score <= top[limit - 1].score)) continue; // ascending i: a tie loses
    let at = top.length;
    while (at > 0 && top[at - 1].score < score) at--;
    top.splice(at, 0, { idx: i, score, positions: Array.from(pos) });
    if (top.length > limit) top.pop();
  }
  const hits = top.map((t) => ({ path: ix.paths[t.idx], positions: t.positions }));
  return { hits, state: { query: q, matches } };
}

const cache = new Map<string, PathIndex>();
const stale = new WeakSet<PathIndex>();

/** The index kept for root, if any (it may be stale: see isStale). */
export const cachedIndex = (root: string): PathIndex | undefined => cache.get(root);

/** Keeps ix as its root's index; it starts fresh. */
export function storeIndex(ix: PathIndex): void {
  cache.set(ix.root, ix);
  stale.delete(ix);
}

/** Every kept index is out of date until its root is listed again (a window focus, say). */
export function markAllStale(): void {
  for (const ix of cache.values()) stale.add(ix);
}

export const isStale = (ix: PathIndex): boolean => stale.has(ix);

/** For tests: forgets every kept index. */
export function clearIndexes(): void {
  cache.clear();
}
