// The folded host ids, kept in localStorage under "orch.sidebar.foldedHosts"
// as a JSON string[] (docs/arch/005 C11, FR-7). Skeleton: F13.2 fills them;
// each reader will tolerate a missing or corrupt value and never throw.
export const FOLDED_HOSTS_KEY = "orch.sidebar.foldedHosts";

export function readFoldedHosts(_s: Storage | null): Set<string> {
  return new Set();
}

export function writeFoldedHosts(_s: Storage | null, _hosts: ReadonlySet<string>): void {}
