// Whether the operator hid the minimap. Kept apart from the per-graph views
// (src/graphViews.ts) so the two own different files. One key, "off" or absent;
// a store that throws (private mode, quota, no window) never breaks the canvas.
export const MINIMAP_KEY = "orch.minimap";

function defaultStore(): Storage | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.localStorage;
  } catch {
    return undefined;
  }
}

export function minimapHidden(store?: Storage): boolean {
  try {
    return (store ?? defaultStore())?.getItem(MINIMAP_KEY) === "off";
  } catch {
    return false;
  }
}

export function setMinimapHidden(hidden: boolean, store?: Storage): void {
  try {
    const s = store ?? defaultStore();
    if (!s) return;
    if (hidden) s.setItem(MINIMAP_KEY, "off");
    else s.removeItem(MINIMAP_KEY);
  } catch {
    // not remembered; the minimap still hides for this session
  }
}
