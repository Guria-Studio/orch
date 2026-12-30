// Source Control's pure parts: how a status is grouped and drawn, when the
// commit button is off, how a diff's lines pair up side by side, which runs of
// unchanged lines fold. The panel (shell/SourceControl.tsx) and the diff tab
// (shell/GitDiff.tsx) only draw what these return.
import type { DiscardFacts, GitChange, GitCommitResult, GitDiff, GitHunk, GitLine, GitStatus } from "./models";
import { codedText, errorText, type CodeParams } from "./coded";
import { hasKey, t } from "./i18n";
import { codedToast, errorToast, type ToastInput } from "./toasts";

// The bindings type every Go slice as `T[] | null` (a nil slice). The Go side
// never sends one, but these are what the rest of the window works with, with
// the nulls made [] once, here.
export type ScmStatus = Omit<GitStatus, "staged" | "changes" | "untracked" | "conflicted"> & { staged: GitChange[]; changes: GitChange[]; untracked: GitChange[]; conflicted: GitChange[] };
export type ScmHunk = Omit<GitHunk, "lines"> & { lines: GitLine[] };
export type ScmDiff = Omit<GitDiff, "hunks"> & { hunks: ScmHunk[] };

export const tidyStatus = (s: GitStatus): ScmStatus => ({ ...s, staged: s.staged ?? [], changes: s.changes ?? [], untracked: s.untracked ?? [], conflicted: s.conflicted ?? [] });
export const tidyDiff = (d: GitDiff): ScmDiff => ({ ...d, hunks: (d.hunks ?? []).map((h) => ({ ...h, lines: h.lines ?? [] })) });

// A change's status word (git.go's GitChange.Status) in the current language;
// one this page does not know is shown as sent.
export function statusName(status: string): string {
  const key = `scm.status.${status}`;
  return hasKey(key) ? t(key) : status;
}

// The Go side's git reasons in the current language (desktop/git.go's git.*
// codes), else as sent: a commit's failure, a status's error, a thrown error
// (whose status param, as in git.whole_file_only, is said in words too).
export const commitErrorText = (r: GitCommitResult): string => codedText(r.errorCode, r.errorParams, r.error);
export const statusErrorText = (s: Pick<GitStatus, "error" | "errorCode">): string => codedText(s.errorCode, null, s.error);
const sayStatus = (p: CodeParams): CodeParams => (p?.status ? { ...p, status: statusName(p.status) } : p);
export const gitErrorText = (err: unknown): string => errorText(err, sayStatus);
/** A thrown git error as a toast, its status param in words as gitErrorText says it. */
export const gitErrorToast = (err: unknown): ToastInput => errorToast(err, undefined, sayStatus);
/** A commit that failed (GitCommitResult.error), as a toast. */
export const commitErrorToast = (r: GitCommitResult): ToastInput => codedToast("error", r.errorCode, r.errorParams, r.error);

// What discarding will lose, by its summary code with the counts it embeds.
export const discardSummary = (f: DiscardFacts): string => codedText(f.summaryCode, { added: String(f.added), deleted: String(f.deleted) }, f.summary);

const letters: Record<string, string> = { modified: "M", added: "A", deleted: "D", renamed: "R", copied: "C", typechange: "T", untracked: "U", conflicted: "!" };
const colors: Record<string, string> = {
  modified: "text-amber-300",
  added: "text-emerald-400",
  deleted: "text-red-400",
  renamed: "text-sky-300",
  copied: "text-sky-300",
  typechange: "text-amber-300",
  untracked: "text-emerald-300",
  conflicted: "text-red-500",
};

// The letter VS Code puts at the end of a changed file's row.
export const statusLetter = (status: string): string => letters[status] ?? "?";
export const statusColor = (status: string): string => colors[status] ?? "text-muted-fg";

export function splitPath(path: string): { name: string; dir: string } {
  const i = path.lastIndexOf("/");
  return i < 0 ? { name: path, dir: "" } : { name: path.slice(i + 1), dir: path.slice(0, i) };
}

export type GroupId = "conflicted" | "staged" | "changes" | "untracked";
export type Group = { id: GroupId; label: string; items: GitChange[] };

const byFolderThenName = (a: GitChange, b: GitChange) => {
  const x = splitPath(a.path);
  const y = splitPath(b.path);
  return x.dir.toLowerCase().localeCompare(y.dir.toLowerCase()) || x.name.toLowerCase().localeCompare(y.name.toLowerCase()) || a.path.localeCompare(b.path);
};

// The panel's lists, in VS Code's order, empty ones left out.
export function groupChanges(s: ScmStatus): Group[] {
  const all: Group[] = [
    { id: "conflicted", label: t("scm.group.conflicts"), items: s.conflicted },
    { id: "staged", label: t("scm.group.staged"), items: s.staged },
    { id: "changes", label: t("scm.group.changes"), items: s.changes },
    { id: "untracked", label: t("scm.group.untracked"), items: s.untracked },
  ];
  return all.filter((g) => g.items.length).map((g) => ({ ...g, items: [...g.items].sort(byFolderThenName) }));
}

// The badge: files with changes. One edited both staged and unstaged is one.
export function totalChanges(s: ScmStatus): number {
  return new Set([...s.conflicted, ...s.staged, ...s.changes, ...s.untracked].map((c) => c.path)).size;
}

// Why the commit button is off, or null when it is on.
export function commitBlock(s: ScmStatus, message: string, busy: boolean): string | null {
  if (!s.isRepo) return t("scm.not_repo");
  if (s.gitMissing) return t("scm.block.git_missing");
  if (s.conflicted.length) return t("scm.block.conflicts");
  if (busy) return t("scm.block.committing");
  if (!s.staged.length) return t("scm.block.nothing_staged");
  if (!message.trim()) return t("scm.block.no_message");
  return null;
}

export type Row = { left?: GitLine; right?: GitLine };

// A hunk's lines as the side-by-side view's rows: context on both sides; a run
// of deletions next to the run of additions that follows, line for line, the
// longer run's tail against an empty side; a "\ No newline" marker on the
// side(s) of the line it follows.
export function pairRows(lines: GitLine[]): Row[] {
  const rows: Row[] = [];
  let i = 0;
  while (i < lines.length) {
    const l = lines[i];
    if (l.kind === "context") {
      rows.push({ left: l, right: l });
      i++;
      if (lines[i]?.kind === "meta") rows.push({ left: lines[i], right: lines[i++] });
    } else if (l.kind === "del" || l.kind === "add") {
      const dels: GitLine[] = [];
      const adds: GitLine[] = [];
      let leftMeta: GitLine | undefined;
      let rightMeta: GitLine | undefined;
      while (lines[i]?.kind === "del") {
        dels.push(lines[i++]);
        if (lines[i]?.kind === "meta") leftMeta = lines[i++];
      }
      while (lines[i]?.kind === "add") {
        adds.push(lines[i++]);
        if (lines[i]?.kind === "meta") rightMeta = lines[i++];
      }
      for (let k = 0; k < Math.max(dels.length, adds.length); k++) rows.push({ left: dels[k], right: adds[k] });
      if (leftMeta || rightMeta) rows.push({ left: leftMeta, right: rightMeta });
    } else {
      rows.push({ left: l, right: l }); // a marker with nothing before it
      i++;
    }
  }
  return rows;
}

export type Fold<T> = { fold: T[] };

// Folds runs of unchanged items: `keep` of them stay next to a change, the
// rest of a run becomes one Fold (when that is at least two items). Nothing is
// dropped: the Folds' items and the others, in order, are the input.
export function foldRuns<T>(items: T[], isChange: (item: T) => boolean, keep: number): (T | Fold<T>)[] {
  const out: (T | Fold<T>)[] = [];
  let i = 0;
  while (i < items.length) {
    if (isChange(items[i])) {
      out.push(items[i++]);
      continue;
    }
    let j = i;
    while (j < items.length && !isChange(items[j])) j++;
    const head = i > 0 ? keep : 0; // kept after the change above
    const tail = j < items.length ? keep : 0; // kept before the change below
    const run = items.slice(i, j);
    if (run.length - head - tail >= 2) {
      out.push(...run.slice(0, head), { fold: run.slice(head, run.length - tail) }, ...run.slice(run.length - tail));
    } else out.push(...run);
    i = j;
  }
  return out;
}

// The first index of each run of changed items, for prev/next change.
export function changeStarts<T>(items: T[], isChange: (item: T) => boolean): number[] {
  const out: number[] = [];
  items.forEach((item, i) => {
    if (isChange(item) && (i === 0 || !isChange(items[i - 1]))) out.push(i);
  });
  return out;
}

// Which change is next (dir 1) or previous (-1) from cur, an index into
// starts (-1 before any); it stops at the ends.
export function nextStart(starts: number[], cur: number, dir: 1 | -1): number {
  if (!starts.length) return -1;
  return dir === 1 ? Math.min(cur + 1, starts.length - 1) : Math.max(cur - 1, 0);
}

export type DiffMode = "unified" | "split";
export const DIFF_MODE_KEY = "orch.diffMode";

// The remembered view, unified when nothing usable is stored or storage throws.
export function readDiffMode(storage: Pick<Storage, "getItem"> | undefined): DiffMode {
  try {
    return storage?.getItem(DIFF_MODE_KEY) === "split" ? "split" : "unified";
  } catch {
    return "unified";
  }
}

export type SideRef = { side: "old" | "new"; i: number };

// What to syntax-highlight for a diff: the old side (context and deleted
// lines) and the new side (context and added lines) as two texts, so a
// highlighter sees code and not diff markers, and for each hunk line where its
// own text sits in them (a context line is read from the new side; a "\ No
// newline" marker has none). A trailing CR is dropped from the text, not from
// the diff.
export function highlightPlan(hunks: { lines: GitLine[] }[]): { oldText: string; newText: string; refs: (SideRef | null)[][] } {
  const oldLines: string[] = [];
  const newLines: string[] = [];
  const refs = hunks.map((h) =>
    h.lines.map((l): SideRef | null => {
      const text = l.text.replace(/\r$/, "");
      if (l.kind === "del") return { side: "old", i: oldLines.push(text) - 1 };
      if (l.kind === "add") return { side: "new", i: newLines.push(text) - 1 };
      if (l.kind !== "context") return null;
      oldLines.push(text);
      return { side: "new", i: newLines.push(text) - 1 };
    }),
  );
  return { oldText: oldLines.join("\n"), newText: newLines.join("\n"), refs };
}

// The lines of a diff header that say more than "this file": similarity, the
// rename, mode changes, a new or deleted file's mode.
export function headerNotes(header: string): string[] {
  return header.split("\n").filter((l) => l && !/^(diff --git |index |--- |\+\+\+ )/.test(l));
}

// Fired after anything that changes a repository (stage, commit, discard), so
// the panel and every open diff re-read it.
export const GIT_CHANGED_EVENT = "orch:git-changed";
export const notifyGitChanged = () => window.dispatchEvent(new Event(GIT_CHANGED_EVENT));

// Fired after each status read, with { root, status }: an open diff reads
// again when its file's entry moved (staged or committed from a terminal).
export const GIT_STATUS_EVENT = "orch:git-status";

// What a status says about one file: the lists it is in, how, and HEAD.
export function statusMark(s: ScmStatus, path: string): string {
  const lists = [s.conflicted, s.staged, s.changes, s.untracked];
  return [s.head, ...lists.map((l) => l.find((c) => c.path === path)?.status ?? "")].join(" ");
}

// One name per line of a diff, made of what it says and not of where it is, so
// a line keeps its row (and a selection on it) when lines are added above.
export function lineKeys(hunks: { lines: GitLine[] }[]): Map<GitLine, string> {
  const seen = new Map<string, number>();
  const keys = new Map<GitLine, string>();
  for (const h of hunks)
    for (const l of h.lines) {
      const what = `${l.kind} ${l.text}`;
      const n = seen.get(what) ?? 0;
      seen.set(what, n + 1);
      keys.set(l, `${n} ${what}`);
    }
  return keys;
}
