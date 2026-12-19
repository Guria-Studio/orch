import type { Dismissal, Dismissals } from "./sidebarModel";

// The "Hiding N worktrees" dismissal (D6), kept in localStorage under
// "orch.sidebar.hidingDismissed". Stubs (F14.1); F14.3 fills them.
export function hintDismissed(_d: Dismissal | undefined, _all: string[], _hidden: string[]): boolean {
  return false;
}

export function readDismissals(_s: Storage | null): Dismissals {
  return {};
}

export function dismiss(_s: Storage | null, _projectRoot: string, _all: string[], _hidden: string[]): Dismissals {
  return {};
}
