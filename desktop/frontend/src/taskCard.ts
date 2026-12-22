import type { Task } from "./api";
import { blockReason } from "./taskOverview";

// What a task's card says beyond its column: where its work is after the
// agent exited (its PR's CI, a merge here), why it is blocked, and what its
// CLI refused it. Pure: the tasks view (shell/Tasks.tsx) only draws it. The
// fields are /api/tasks's (internal/dashboard/view.go), the same the
// dashboard's TaskCard reads.

export type Delivery = "ci_pending" | "ci_failure" | "ci_success" | "merged_locally";

// The PR's CI as the card shows it. Pending is shown whatever the status: a
// task the agent finished is done in the database while orch waits for the
// checks (the run log's "waiting on CI"), and that is not finished. A failure
// is shown while the task is still to be redone, a pass once it is done; a
// skipped CI says nothing.
export function delivery(task: Task): Delivery | null {
  if (task.merged_locally) return "merged_locally";
  if (!task.pr_url) return null;
  if (task.ci_status === "pending") return "ci_pending";
  if (task.ci_status === "failure" && task.status !== "done") return "ci_failure";
  if (task.ci_status === "success" && task.status === "done") return "ci_success";
  return null;
}

// A task the database calls done whose PR's checks are still running: its
// dependents are not released yet (engine.adoptStatuses), so the list keeps
// it in sight.
export const awaitingCI = (task: Task): boolean => task.status === "done" && delivery(task) === "ci_pending";

// Why a blocked task is blocked, as a card's one line (the reason's first
// line) and the whole reason for its hover. Null when it is not blocked or
// no comment says why.
export function blockedLine(task: Task): { line: string; full: string } | null {
  const full = blockReason(task)?.trim();
  if (!full) return null;
  const line = full.split("\n").find((l) => l.trim() !== "")?.trim() ?? full;
  return { line, full };
}

// The calls the task's latest attempt was refused without asking, by which
// backend. Allow… writes claude's settings only: the other CLIs keep their
// permissions elsewhere (agy's has `orch agy-permissions`).
export function denials(task: Task): { backend: string; calls: string[]; canAllow: boolean } | null {
  const d = task.permission_denials;
  if (!d || !d.calls?.length) return null;
  return { backend: d.backend, calls: d.calls, canAllow: d.backend === "claude" };
}
