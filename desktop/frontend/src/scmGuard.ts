import { asks } from "./confirmPrefs";
import { isTaskWorktreeRoot } from "./worktrees";

// The first Source Control write in a task worktree is asked about once: orch
// may also commit and push that branch. Pure; the confirmations last for the
// session only (never saved). Settings can turn the question off
// (confirmPrefs.ts).

const confirmed = new Set<string>();

/** True for a task worktree not yet confirmed this session (unless the question is off); false for any other folder. */
export function needsConfirm(root: string): boolean {
  return isTaskWorktreeRoot(root) && !confirmed.has(root) && asks("worktreeWrite");
}

export function confirm(root: string): void {
  confirmed.add(root);
}

/** Forgets every confirmation (tests). */
export function forgetConfirmed(): void {
  confirmed.clear();
}

/** The branch orch gives a task worktree: orch/<id>, from the folder's base name. */
export function branchFor(root: string): string {
  return `orch/${root.split("/").filter(Boolean).pop() ?? root}`;
}
