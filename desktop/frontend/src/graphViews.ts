// What the graph canvas remembers per graph (docs/arch/007-workspace-interactions.md,
// C5). The keys are final; loadView and saveView are filled by F18.4.T1.

export type SavedView = { z: number; cx: number; cy: number };

export const taskGraphKey = (projectBase: string) => `tasks:${projectBase}`;
export const ciGraphKey = (projectBase: string, workflowFile: string) => `ci:${projectBase}:${workflowFile}`;

export function loadView(_key: string, _store?: Storage): SavedView | null {
  return null;
}

export function saveView(_key: string, _v: SavedView, _store?: Storage): void {}
