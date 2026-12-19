// Whether the operator hid the minimap (F18.3.T1 fills these in). Kept apart
// from the per-graph views (src/graphViews.ts) so the two tasks own different files.
export function minimapHidden(_store?: Storage): boolean {
  return false;
}

export function setMinimapHidden(_hidden: boolean, _store?: Storage): void {}
