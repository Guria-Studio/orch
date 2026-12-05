import type { PathList } from "../bindings/github.com/Guria-Studio/orch/desktop/models";

// Quick open's pure half: the index of a scope's paths, the path-aware ranker
// and the per-root cache.

export type PathIndex = {
  root: string;
  paths: string[];
  truncated: boolean;
  at: number;
  lower: string[]; // each path, lower-cased once
  base: number[]; // offset of each path's basename (after its last "/")
};
export type Hit = { path: string; positions: number[] };
// indexes into ix.paths of every match, in index order (not rank order)
export type RankState = { query: string; matches: number[]; ix?: PathIndex };

export function buildIndex(root: string, list: Pick<PathList, "paths" | "truncated">): PathIndex {
  const paths = list.paths ?? [];
  return {
    root,
    paths,
    truncated: list.truncated,
    at: Date.now(),
    lower: paths.map((p) => p.toLowerCase()),
    base: paths.map((p) => p.lastIndexOf("/") + 1),
  };
}

const SEP = new Set(["/", ".", "_", "-"]);

// Where q (lower-case) sits in lower as a subsequence from `from`: a forward
// scan to the earliest end, then a backward scan to the tightest start. Fills
// pos with the matched offsets and returns true, or false when q is not there.
function window(lower: string, q: string, from: number, pos: number[]): boolean {
  const n = q.length;
  let k = 0;
  let end = -1;
  for (let i = from; i < lower.length; i++) {
    if (lower.charCodeAt(i) === q.charCodeAt(k) && ++k === n) {
      end = i;
      break;
    }
  }
  if (end < 0) return false;
  k = n - 1;
  for (let i = end; k >= 0; i--) {
    if (lower.charCodeAt(i) === q.charCodeAt(k)) pos[k--] = i;
  }
  return true;
}

// Higher is better: contiguous runs, segment starts and the basename gain, the
// gaps inside the window cost.
function score(path: string, base: number, pos: number[]): number {
  let s = 0;
  let run = 0;
  for (let k = 0; k < pos.length; k++) {
    const p = pos[k];
    s += 1;
    if (k > 0 && p === pos[k - 1] + 1) {
      run++;
      s += 4 + Math.min(run, 6);
    } else {
      run = 0;
    }
    if (p === 0) s += 8;
    else {
      const prev = path[p - 1];
      const c = path[p];
      if (SEP.has(prev) || (prev >= "a" && prev <= "z" && c >= "A" && c <= "Z")) s += 8;
    }
    if (p >= base) s += 3;
  }
  s -= pos[pos.length - 1] - pos[0] + 1 - pos.length; // gaps in the window
  s -= pos[0] * 0.01; // a match further left in the path reads better
  return s;
}

type Cand = { i: number; s: number; pos: number[] };
// a before b: higher score, then shorter path, then earlier in the list
const better = (a: Cand, b: Cand, paths: string[]) =>
  a.s !== b.s ? a.s > b.s : paths[a.i].length !== paths[b.i].length ? paths[a.i].length < paths[b.i].length : a.i < b.i;

/** The best `limit` paths holding query as a case-insensitive subsequence, with the matched positions. */
export function rankPaths(ix: PathIndex, query: string, limit = 50, prev?: RankState): { hits: Hit[]; state: RankState } {
  const q = query.toLowerCase();
  const pool = prev && prev.ix === ix && q.startsWith(prev.query) ? prev.matches : undefined;
  if (q === "") {
    const all = pool ?? ix.paths.map((_, i) => i);
    return { hits: all.slice(0, limit).map((i) => ({ path: ix.paths[i], positions: [] })), state: { query: q, matches: all, ix } };
  }
  const matches: number[] = [];
  const top: Cand[] = []; // best first, at most limit long
  const a: number[] = new Array(q.length);
  const b: number[] = new Array(q.length);
  const consider = (i: number) => {
    const lower = ix.lower[i];
    const base = ix.base[i];
    // the basename alone first (a match there is the one people mean), then the whole path
    let pos: number[] | undefined;
    let s = 0;
    if (base > 0 && window(lower, q, base, a)) {
      pos = a;
      s = score(ix.paths[i], base, a);
    }
    if (window(lower, q, 0, b)) {
      const sb = score(ix.paths[i], base, b);
      if (!pos || sb > s) {
        pos = b;
        s = sb;
      }
    }
    if (!pos) return;
    matches.push(i);
    if (limit <= 0) return;
    const worst = top.length === limit ? top[limit - 1] : undefined;
    if (worst && (s < worst.s || (s === worst.s && ix.paths[i].length >= ix.paths[worst.i].length))) return;
    const c: Cand = { i, s, pos: pos.slice() };
    let at = top.length;
    while (at > 0 && better(c, top[at - 1], ix.paths)) at--;
    top.splice(at, 0, c);
    if (top.length > limit) top.pop();
  };
  if (pool) for (const i of pool) consider(i);
  else for (let i = 0; i < ix.paths.length; i++) consider(i);
  return { hits: top.map((c) => ({ path: ix.paths[c.i], positions: c.pos })), state: { query: q, matches, ix } };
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
