import type { DiffSide, TaskDiffEntry, TaskDiffList, TaskDiffSides, TaskSource } from "./models";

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

const sideNotice = (s: DiffSide): FileNotice | null => (s.binary ? "binary" : s.tooLarge ? "too_large" : null);

// Why a file shows a notice instead of the diff editor, if it does.
export function fileNotice(sides: TaskDiffSides): FileNotice | null {
  return sideNotice(sides.Base) ?? sideNotice(sides.Head);
}

// The notice a chosen file gets: its sides' (binary, too large) or, when the
// call for it failed, "error". Null means the diff editor is shown (or, with no
// sides yet and no error, that it is still loading).
export function entryNotice(sides: TaskDiffSides | null, error: string): FileNotice | "error" | null {
  if (error) return "error";
  return sides ? fileNotice(sides) : null;
}

// The notice of the list as a whole: it was cut at the cap.
export function listNotice(l: Pick<TaskDiffList, "truncated">): "truncated" | null {
  return l.truncated ? "truncated" : null;
}

export type HeaderMode = "live" | "branch" | "branch_gone" | "remote" | "remote_gone" | "merged";

export type Header = {
  mode: HeaderMode;
  baseRef: string;
  mergeBase: string; // the first 7 characters of the sha
  root: string; // the worktree root, "" unless live
  commit: string; // the first 7 characters of a merged task's commit, "" otherwise
  canOpenInEditor: boolean;
};

const SHORT_SHA = 7;

// What the header says: where the changes are read from (the live worktree, or
// the committed branch, local or on origin, "because the worktree is gone"
// when it is), or
// the commit that merged the task into the base; the base
// ref and the short merge-base. "Open in editor" is for a live source only
// (FR-28): a committed branch has no folder to open a file from.
export function headerOf(l: Pick<TaskDiffList, "source" | "baseRef" | "mergeBase">): Header {
  const s = l.source;
  const gone = s.worktreeGone ? "_gone" : "";
  const mode: HeaderMode = s.commit ? "merged" : s.kind === "worktree" ? "live" : s.kind === "remote" ? `remote${gone}` : `branch${gone}`;
  const root = mode === "live" ? s.root : "";
  return { mode, baseRef: l.baseRef, mergeBase: l.mergeBase.slice(0, SHORT_SHA), commit: (s.commit ?? "").slice(0, SHORT_SHA), root, canOpenInEditor: mode === "live" && root !== "" };
}

// Whether "open in editor" is offered for a file (FR-28): only from a live
// worktree, and only for a file that still exists there; a deleted file has
// nothing left to open.
export function canOpenFile(h: Pick<Header, "canOpenInEditor">, e: Pick<TaskDiffEntry, "status">): boolean {
  return h.canOpenInEditor && statusLetter(e.status) !== "D";
}

// A notice the view shows, coded like a reason from the Go side (src/coded.ts):
// the page shows code.<code> in the current language, else the English text.
export type CodedNotice = { code: string; params?: Record<string, string>; text: string };

const NOTICES: Record<FileNotice | "truncated", string> = {
  binary: "This file is binary; there is no text to compare",
  too_large: "This file is too large to compare here",
  truncated: "The list is cut short: more files changed than are shown",
};

// The coded notice of a file that is not shown as text, or of a cut list.
export function noticeOf(kind: FileNotice | "truncated"): CodedNotice {
  return { code: `taskdiff.${kind}`, text: NOTICES[kind] };
}

// Whether Monaco gave up on a diff (maxComputationTime ms): read from the diff
// editor's own computation result, whose quitEarly is Monaco's explicit
// early-exit status; nothing is inferred from the two texts. No result yet
// (the diff is still being computed) is not "gave up".
export function diffNotice(result: { quitEarly: boolean } | null | undefined, maxComputationTime: number): CodedNotice | null {
  if (result?.quitEarly !== true) return null;
  const seconds = String(Math.round(maxComputationTime / 1000));
  return { code: "taskdiff.diff_timeout", params: { seconds }, text: `The diff took longer than ${seconds} s and was not computed` };
}

// The index the selection lands on after moving by delta (±1) in a list of
// count files: it stops at the ends, and from no selection (-1) the first file
// is chosen. A delta of 0 is where the selection is when the list gets focus.
// An empty list selects nothing.
export function moveSelection(index: number, delta: number, count: number): number {
  if (count <= 0) return -1;
  if (index < 0) return 0;
  return Math.min(count - 1, Math.max(0, index + delta));
}
