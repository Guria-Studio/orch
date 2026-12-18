import type { SidebarModel } from "./sidebarModel";

// The last built sidebar model with its save time, kept in localStorage so the
// first frame draws rows (docs/arch/005 C11, NFR-2). Skeleton: F13.4 fills it.
export const LAST_KNOWN_KEY = "orch.sidebar.lastKnown.v1";
export const LAST_KNOWN_MAX = 512 * 1024; // bytes

export function readLastKnown(_s: Storage | null): { savedAt: string; model: SidebarModel } | null {
  return null;
}

export function saveLastKnown(_s: Storage | null, _model: SidebarModel, _now: number): void {}
