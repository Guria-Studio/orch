// The folded host ids, kept in localStorage under "orch.sidebar.foldedHosts"
// as a JSON string[] (docs/arch/005 C11, FR-7). A missing or corrupt value
// reads as empty and a failing storage is ignored: neither function throws.
export const FOLDED_HOSTS_KEY = "orch.sidebar.foldedHosts";

export function readFoldedHosts(s: Storage | null): Set<string> {
  try {
    const raw = s?.getItem(FOLDED_HOSTS_KEY);
    if (!raw) return new Set();
    const v: unknown = JSON.parse(raw);
    if (!Array.isArray(v) || !v.every((x) => typeof x === "string")) return new Set();
    return new Set(v as string[]);
  } catch {
    return new Set();
  }
}

export function writeFoldedHosts(s: Storage | null, hosts: ReadonlySet<string>): void {
  try {
    s?.setItem(FOLDED_HOSTS_KEY, JSON.stringify([...hosts].sort()));
  } catch {
    // a full or blocked storage loses the fold, not the window
  }
}
