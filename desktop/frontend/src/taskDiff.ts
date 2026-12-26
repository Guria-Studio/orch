import type { GitLine } from "./models";
import type { ScmHunk } from "./scm";

// A task's change as the dashboard serves it (GET /p/<project>/api/task/{id}/diff,
// internal/dashboard/reviewroutes.go): the task's branch against its base,
// file by file, each with its hunks as git prints them. These turn a file's
// patch into the hunks the diff view draws (scm.ts's shapes).

export type TaskDiffFile = {
  path: string;
  old_path?: string;
  additions: number;
  deletions: number;
  binary?: boolean;
  // The file's hunks, from its first @@ line.
  patch: string;
  truncated?: boolean;
};

// commit is set for a merged task: the diff is what that commit changed.
export type TaskDiff = { task_id: string; base: string; branch: string; commit?: string; files: TaskDiffFile[] };

const HUNK = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@/;

// One file's patch as hunks: each line numbered on the side(s) it is on (0
// where it has none), a "\ No newline" marker as a meta line. Lines before the
// first @@ are not hunk lines and are left out.
export function parsePatch(patch: string): ScmHunk[] {
  const hunks: ScmHunk[] = [];
  let cur: ScmHunk | null = null;
  let o = 0;
  let n = 0;
  const lines = patch.split("\n");
  if (lines[lines.length - 1] === "") lines.pop();
  for (const raw of lines) {
    const line = raw.replace(/\r$/, "");
    const m = HUNK.exec(line);
    if (m) {
      o = Number(m[1]);
      n = Number(m[3]);
      cur = { header: line, oldStart: o, oldLines: m[2] === undefined ? 1 : Number(m[2]), newStart: n, newLines: m[4] === undefined ? 1 : Number(m[4]), lines: [] };
      hunks.push(cur);
      continue;
    }
    if (!cur) continue;
    let l: GitLine;
    if (line.startsWith("+")) l = { kind: "add", oldNo: 0, newNo: n++, text: line.slice(1) };
    else if (line.startsWith("-")) l = { kind: "del", oldNo: o++, newNo: 0, text: line.slice(1) };
    else if (line.startsWith("\\")) l = { kind: "meta", oldNo: 0, newNo: 0, text: line };
    else l = { kind: "context", oldNo: o++, newNo: n++, text: line.slice(1) };
    cur.lines.push(l);
  }
  return hunks;
}

// The change's size: files, lines added, lines removed.
export type DiffTotals = { files: number; additions: number; deletions: number };
export function diffTotals(files: Pick<TaskDiffFile, "additions" | "deletions">[]): DiffTotals {
  return files.reduce<DiffTotals>((s, f) => ({ files: s.files + 1, additions: s.additions + f.additions, deletions: s.deletions + f.deletions }), { files: 0, additions: 0, deletions: 0 });
}

export type DiffProblem = "no-branch" | "no-base" | "no-task" | "other";

// Which refusal the server's answer is, by its own words (reviewroutes.go):
// each gets its own explanation in the panel.
export function diffProblem(status: number, detail: string): DiffProblem {
  if (status !== 404) return "other";
  if (detail.includes("on no branch here")) return "no-branch";
  if (detail.startsWith("the base branch ")) return "no-base";
  if (detail.startsWith("no task ")) return "no-task";
  return "other";
}
