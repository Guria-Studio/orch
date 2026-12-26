// What each package delivered, as the dashboard serves it (GET
// …/api/packages, internal/project/packages.go): the Delivery view's shapes and
// the little it works out itself. A field the data does not answer is absent,
// never zero, except a task's title and a package's, which may be "".

import type { TaskStatus } from "./api";

export type PackageTask = {
  id: string;
  title: string;
  status: TaskStatus;
  findings?: { blocking: number; minor: number };
  review_unavailable?: string;
  review_fallback?: string;
  e2e?: { result?: "passed" | "failed" | "needs_person"; suite?: "smoke" | "full"; counts?: { passed: number; failed: number; flaky: number; skipped: number } };
  cost_usd?: number;
  cost_estimated?: boolean;
  cost_partial?: boolean;
};

export type Package = { id: string; phase: number; title: string; tasks: PackageTask[]; closer_task?: string; verdict?: string };

export type Cost = { cost_usd: number; cost_estimated: boolean; cost_partial: boolean };

// A package's cost: the sum of what its tasks say, or null when none does. A
// done task with no cost makes the sum a partial one.
export function packageCost(tasks: PackageTask[]): Cost | null {
  const known = tasks.filter((t) => t.cost_usd !== undefined);
  if (known.length === 0) return null;
  return {
    cost_usd: known.reduce((sum, t) => sum + t.cost_usd!, 0),
    cost_estimated: tasks.some((t) => t.cost_estimated),
    cost_partial: tasks.some((t) => t.cost_partial || (t.cost_usd === undefined && t.status === "done")),
  };
}

// The diffs of a full diff, one request at a time, until the person leaves.
export async function readInTurn<T>(items: T[], signal: AbortSignal, read: (item: T) => Promise<void>): Promise<void> {
  for (const item of items) {
    if (signal.aborted) return;
    await read(item);
  }
}

// Changed lines a diff opens by itself, over all the files of a package; the
// rest wait for a click, so a large package does not freeze the window.
export const OPEN_LINES = 1500;
