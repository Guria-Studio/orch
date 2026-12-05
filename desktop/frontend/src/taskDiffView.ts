import type { DiffSide, TaskDiffEntry, TaskDiffSides, TaskSource } from "../bindings/github.com/Guria-Studio/orch/desktop/models";

// What the task diff view needs of a Git.TaskSource or Git.TaskDiff answer,
// pure: whether there is anything to compare, the status of a file, its label,
// and which notice (instead of the editor) a file gets.

// What a task page makes of Git.TaskSource (FR-21): a source to compare, none
// yet (Go answers Kind "none" with git.task_no_source), or a lookup that failed
// for another reason, which the page shows instead of "nothing yet".
export function sourceState(s: Pick<TaskSource, "kind" | "error" | "errorCode">): "some" | "none" | "error" {
  if (s.kind === "none") return s.errorCode === "git.task_no_source" || (!s.errorCode && !s.error) ? "none" : "error";
  return s.errorCode || s.error ? "error" : "some";
}

export type TaskDiffStatus = "A" | "M" | "D" | "R";

const STATUSES: readonly string[] = ["A", "M", "D", "R"];

// The letter drawn for a status; one git does not give here reads as modified.
export function statusLetter(status: string): TaskDiffStatus {
  return STATUSES.includes(status) ? (status as TaskDiffStatus) : "M";
}

// The i18n key of a status's name.
export function statusLabelKey(status: string): `taskdiff.status.${TaskDiffStatus}` {
  return `taskdiff.status.${statusLetter(status)}`;
}

// A file as the list names it: a rename reads "old → new".
export function fileLabel(e: Pick<TaskDiffEntry, "status" | "path" | "oldPath">): string {
  return e.oldPath && statusLetter(e.status) === "R" ? `${e.oldPath} → ${e.path}` : e.path;
}

export type FileNotice = "binary" | "too_large";

const noticeOf = (s: DiffSide): FileNotice | null => (s.binary ? "binary" : s.tooLarge ? "too_large" : null);

// Why a file shows a notice instead of the diff editor, if it does. F4.4
// completes this (truncated lists, per-file reasons).
export function fileNotice(sides: TaskDiffSides): FileNotice | null {
  return noticeOf(sides.Base) ?? noticeOf(sides.Head);
}
