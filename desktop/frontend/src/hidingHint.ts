import type { Dismissal, Dismissals } from "./sidebarModel";

// The "Hiding N worktrees" dismissal (D6), kept in localStorage under
// KEY: per project root, the worktree ids seen and the ids hidden when × was
// pressed. The hint returns when a worktree appears, or one becomes hidden,
// that was not so then.
const KEY = "orch.sidebar.hidingDismissed";

export function hintDismissed(d: Dismissal | undefined, all: string[], hidden: string[]): boolean {
  if (!d) return false;
  const seen = new Set(d.seen);
  const was = new Set(d.hidden);
  return all.every((id) => seen.has(id)) && hidden.every((id) => was.has(id));
}

const isIds = (v: unknown): v is string[] => Array.isArray(v) && v.every((x) => typeof x === "string");

export function readDismissals(s: Storage | null): Dismissals {
  let parsed: unknown;
  try {
    const raw = s?.getItem(KEY);
    if (!raw) return {};
    parsed = JSON.parse(raw);
  } catch {
    return {};
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) return {};
  const out: Dismissals = {};
  for (const [root, v] of Object.entries(parsed)) {
    const d = v as Partial<Dismissal> | null;
    if (typeof d === "object" && d !== null && isIds(d.seen) && isIds(d.hidden)) out[root] = { seen: d.seen, hidden: d.hidden };
  }
  return out;
}

export function dismiss(s: Storage | null, projectRoot: string, all: string[], hidden: string[]): Dismissals {
  const next: Dismissals = { ...readDismissals(s), [projectRoot]: { seen: all, hidden } };
  try {
    s?.setItem(KEY, JSON.stringify(next));
  } catch {
    // Storage full or blocked: the dismissal lasts this session only.
  }
  return next;
}
