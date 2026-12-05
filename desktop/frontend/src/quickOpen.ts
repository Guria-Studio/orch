import type { PathList } from "../bindings/github.com/Guria-Studio/orch/desktop/models";

// Quick open's pure half: the index of a scope's paths, a ranker and the
// per-root cache. The ranker here is a substring stub; F2.3 replaces its body
// without changing these exports.

export type PathIndex = { root: string; paths: string[]; truncated: boolean; at: number };
export type Hit = { path: string; positions: number[] };
export type RankState = { query: string; matches: number[] }; // indexes into ix.paths, in rank order

export function buildIndex(root: string, list: Pick<PathList, "paths" | "truncated">): PathIndex {
  return { root, paths: list.paths ?? [], truncated: list.truncated, at: Date.now() };
}

/** The best `limit` paths containing query (case-insensitive), with the matched positions. */
export function rankPaths(ix: PathIndex, query: string, limit = 50, prev?: RankState): { hits: Hit[]; state: RankState } {
  const q = query.toLowerCase();
  const pool = prev && q.startsWith(prev.query) ? prev.matches : undefined;
  const matches: number[] = [];
  const consider = (i: number) => {
    if (q === "" || ix.paths[i].toLowerCase().includes(q)) matches.push(i);
  };
  if (pool) pool.forEach(consider);
  else ix.paths.forEach((_, i) => consider(i));
  const hits = matches.slice(0, limit).map((i) => {
    const at = ix.paths[i].toLowerCase().indexOf(q);
    return { path: ix.paths[i], positions: q && at >= 0 ? Array.from({ length: q.length }, (_, k) => at + k) : [] };
  });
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
