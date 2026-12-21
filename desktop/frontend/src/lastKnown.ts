import type { SidebarModel } from "./sidebarModel";

// The last built sidebar model with its save time, kept in localStorage so the
// first frame draws rows (docs/arch/005 C11, NFR-2).
export const LAST_KNOWN_KEY = "orch.sidebar.lastKnown.v1";
export const LAST_KNOWN_MAX = 512 * 1024; // bytes

export type LastKnown = { savedAt: string; model: SidebarModel };

const bytes = (s: string): number => new TextEncoder().encode(s).length;

export function readLastKnown(s: Storage | null): LastKnown | null {
  if (!s) return null;
  try {
    const raw = s.getItem(LAST_KNOWN_KEY);
    if (raw === null) return null;
    const v: unknown = JSON.parse(raw);
    if (typeof v !== "object" || v === null) return null;
    const { savedAt, model } = v as { savedAt?: unknown; model?: unknown };
    if (typeof savedAt !== "string") return null;
    if (typeof model !== "object" || model === null || !Array.isArray((model as { groups?: unknown }).groups)) return null;
    return { savedAt, model: model as SidebarModel };
  } catch {
    return null;
  }
}

// The JSON of {savedAt, model}, trimmed to LAST_KNOWN_MAX: first the hidden
// rows of the projects with the most rows, then their worktree rows. Null when
// even the trimmed model does not fit.
function fit(model: SidebarModel, savedAt: string): string | null {
  let json = JSON.stringify({ savedAt, model });
  if (bytes(json) <= LAST_KNOWN_MAX) return json;
  const copy: SidebarModel = JSON.parse(json).model;
  const projects = copy.groups.flatMap((g) => g.projects);
  const rows = (p: SidebarModel["groups"][number]["projects"][number]) => (p.hidden?.length ?? 0) + (p.worktrees?.length ?? 0);
  for (const field of ["hidden", "worktrees"] as const) {
    const order = projects.filter((p) => (p[field]?.length ?? 0) > 0).sort((a, b) => rows(b) - rows(a));
    for (const p of order) {
      p[field] = [];
      json = JSON.stringify({ savedAt, model: copy });
      if (bytes(json) <= LAST_KNOWN_MAX) return json;
    }
  }
  return null;
}

export function saveLastKnown(s: Storage | null, model: SidebarModel, now: number): void {
  if (!s) return;
  try {
    const json = fit(model, new Date(now).toISOString());
    if (json !== null) s.setItem(LAST_KNOWN_KEY, json);
  } catch {
    // A full or blocked store only costs the next launch its first frame.
  }
}
