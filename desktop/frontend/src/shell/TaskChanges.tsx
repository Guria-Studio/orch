import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { decide, type DecisionKind } from "../decision";
import type { ThemedToken } from "shiki";
import { ChevronDown, ChevronRight, LoaderCircle, MessageSquareWarning, RefreshCw } from "lucide-react";
import type { GitLine } from "../models";
import type { ProjectRef, ProjectTasks, Task } from "../api";
import { tokenLines } from "../gitHighlight";
import { langFor } from "../highlight";
import { useT } from "../i18n";
import { UnreadFiles } from "./UnreadFiles";
import { needsPerson, placeFindings, verdicts, type Finding, type Verdict } from "../delivery";
import { foldRuns, highlightPlan, splitPath, type Fold } from "../scm";
import { errorText, postJSON, replyMessage, taskBase } from "../taskApi";
import { diffProblem, diffTotals, parsePatch, type DiffProblem, type TaskDiff, type TaskDiffFile } from "../taskDiff";
import { IconButton } from "./bits";
import { anchor, anchorId, draftsKey, openBox, useDrafts, type Anchor } from "../taskComments";
import { CommentBox, CommentDrafts, focusBox } from "./DiffComments";
import { toast, toastError } from "../toasts";
import { useEvents } from "./TaskActivity";

// The right panel's Changes tab: what the selected task's branch changed
// against its base (GET …/task/{id}/diff), file by file, each file's diff on a
// click in the diff tab's colours, folds and highlighting (scm.ts); and the
// operator's review — Accept, Send back with a note, Block with a reason —
// each confirmed first; and what the local verify said of each attempt, its
// reviewer's findings at their file and line in the diff.

type Load = { diff: TaskDiff | null; problem: { kind: DiffProblem; detail: string } | null; loading: boolean };

function useTaskDiff(project: ProjectRef, taskId: string, stamp: string) {
  const url = taskBase(project, taskId);
  const [state, setState] = useState<Load>({ diff: null, problem: null, loading: true });
  const seq = useRef(0);
  const load = useCallback(async () => {
    const n = ++seq.current;
    setState((s) => ({ ...s, loading: true }));
    try {
      const res = await fetch(`${url}/diff`);
      const text = await res.text();
      let data: unknown = null;
      try {
        data = JSON.parse(text);
      } catch {
        // not JSON: the text is the detail
      }
      if (n !== seq.current) return;
      if (res.ok) setState({ diff: { ...(data as TaskDiff), files: (data as TaskDiff)?.files ?? [] }, problem: null, loading: false });
      else {
        const detail = (data as { detail?: string })?.detail || text || String(res.status);
        setState({ diff: null, problem: { kind: diffProblem(res.status, detail), detail }, loading: false });
      }
    } catch (err) {
      if (n === seq.current) setState({ diff: null, problem: { kind: "other", detail: errorText(err) }, loading: false });
    }
  }, [url]);
  useEffect(() => {
    setState({ diff: null, problem: null, loading: true });
  }, [url]);
  useEffect(() => void load(), [load, stamp]);
  return { ...state, reload: load };
}

export function TaskChanges({ project, task, onChanged }: { project: ProjectTasks; task: Task; onChanged: () => void }) {
  const t = useT();
  const { diff, problem, loading, reload } = useTaskDiff(project, task.id, task.last_updated);
  const [openPath, setOpenPath] = useState("");
  useEffect(() => setOpenPath(""), [task.id]);
  const totals = diffTotals(diff?.files ?? []);
  // ponytail: the events read windows the project's last 1000 events before
  // its task filter, so an older verdict is not shown; a per-task read on the
  // Go side lifts that if a busy project hits it.
  const events = useEvents(project, task.id, task.status === "in-progress", task.last_updated, 1000);
  const verify = useMemo(() => verdicts(events), [events]);
  const check = needsPerson(verify, task.status);
  const placed = useMemo(() => placeFindings(verify, (diff?.files ?? []).map((f) => f.path)), [verify, diff]);

  const body = (() => {
    if (problem) {
      const words =
        problem.kind === "no-branch"
          ? t("shell.changes.no_branch", { branch: `orch/${task.id}` })
          : problem.kind === "no-base"
            ? t("shell.changes.no_base")
            : problem.kind === "no-task"
              ? t("shell.changes.unknown_task")
              : t("shell.changes.failed", { error: problem.detail });
      return (
        <div className="px-3 py-6 text-center text-xs text-muted-fg">
          <p className={problem.kind === "other" ? "text-red-300" : ""}>{words}</p>
          {problem.kind === "other" && (
            <button type="button" onClick={() => void reload()} className="mt-2 rounded-md border border-line-strong px-2 py-1 text-2xs hover:bg-white/8">
              {t("common.retry")}
            </button>
          )}
        </div>
      );
    }
    if (!diff) return <p className="px-3 py-6 text-center text-xs text-muted-fg">{t("shell.changes.loading")}</p>;
    if (diff.files.length === 0) return <p className="px-3 py-6 text-center text-xs text-muted-fg">{t("shell.changes.empty", { base: diff.base })}</p>;
    return (
      <ul className="flex flex-col px-1.5 pb-3">
        {diff.files.map((f) => {
          const open = openPath === f.path;
          const { name, dir } = splitPath(f.path);
          const found = placed.byFile.get(f.path) ?? [];
          return (
            <li key={f.path} className="flex flex-col">
              <button
                type="button"
                aria-expanded={open}
                aria-label={t("shell.changes.show_diff", { path: f.path })}
                title={f.old_path ? `${f.old_path} → ${f.path}` : f.path}
                onClick={() => setOpenPath(open ? "" : f.path)}
                className={`flex h-7 min-w-0 items-center gap-1.5 rounded-md px-1.5 text-left text-xs ${open ? "bg-white/8" : "hover:bg-white/5"}`}
              >
                {open ? <ChevronDown className="size-3 shrink-0 text-muted-fg" /> : <ChevronRight className="size-3 shrink-0 text-muted-fg" />}
                <span className="min-w-0 truncate text-fg/90">{name}</span>
                <span className="min-w-0 flex-1 shrink-[100] truncate text-2xs text-muted-fg">{dir}</span>
                {found.length > 0 && <span className="shrink-0 rounded border border-amber-500/40 px-1 text-3xs text-amber-300">{t("delivery.findings", { count: found.length })}</span>}
                <span className="shrink-0 font-mono text-2xs tabular-nums">
                  <span className="text-emerald-400">+{f.additions}</span> <span className="text-red-400">−{f.deletions}</span>
                </span>
              </button>
              {open && <FileDiff file={f} findings={found} comments={draftsKey(project, task.id)} />}
            </li>
          );
        })}
      </ul>
    );
  })();

  return (
    <div className="flex flex-col text-xs">
      <div className="flex min-h-9 items-center gap-2 border-b border-line px-3 py-1">
        <div className="min-w-0 flex-1">
          {diff ? (
            <>
              <p className="truncate font-mono text-2xs text-muted-fg" title={t("shell.changes.against", { branch: diff.branch, base: diff.base })}>
                {t("shell.changes.against", { branch: diff.branch, base: diff.base })}
              </p>
              <p className="tabular-nums">
                {t("common.files", { count: totals.files })} · <span className="text-emerald-400">+{totals.additions}</span> <span className="text-red-400">−{totals.deletions}</span>
              </p>
            </>
          ) : (
            <span className="font-mono text-2xs text-muted-fg">{task.id}</span>
          )}
        </div>
        {loading && <LoaderCircle className="size-3.5 shrink-0 animate-spin text-muted-fg" />}
        <IconButton label={t("common.refresh")} onClick={() => void reload()}>
          <RefreshCw className="size-3.5" strokeWidth={1.75} />
        </IconButton>
      </div>
      <Review project={project} task={task} canAccept={!!diff && !task.merged_locally} check={check} onChanged={onChanged} />
      <Verify verify={verify} loose={placed.loose} check={check} />
      {body}
      <CommentDrafts project={project} task={task} diff={diff} onChanged={onChanged} />
    </div>
  );
}

// A review finding, where the reviewer put it.
function FindingNote({ f, withFile }: { f: Finding; withFile?: boolean }) {
  const t = useT();
  const where = [withFile ? f.file : "", f.line ? t("delivery.finding.line", { line: f.line }) : ""].filter(Boolean).join(" · ");
  return (
    <div role="note" className="flex gap-1.5 border-y border-amber-500/30 bg-amber-500/10 px-2 py-1.5 font-sans text-xs leading-snug whitespace-normal select-text">
      <MessageSquareWarning className="mt-0.5 size-3.5 shrink-0 text-amber-300" strokeWidth={1.75} />
      <span className="min-w-0 break-words">
        {f.level && <span className="mr-1 rounded border border-amber-500/40 px-1 text-3xs text-amber-300">{t(`delivery.level_${f.level}`)}</span>}
        {f.category && <span className="mr-1 rounded border border-line-strong px-1 text-3xs break-all text-muted-fg">{f.category}</span>}
        {where && <span className="font-mono text-2xs text-muted-fg">{where} · </span>}
        <span className="text-fg/90">{f.title}</span>
        {f.detail && <span className="block text-muted-fg">{f.detail}</span>}
      </span>
    </div>
  );
}

// What the local verify said of each attempt, oldest first, and the latest
// review's findings that are about no changed file. Nothing when the verify
// never ran on the task.
function Verify({ verify, loose, check }: { verify: Verdict[]; loose: Finding[]; check: string[] }) {
  const t = useT();
  if (verify.length === 0) return null;
  return (
    <section aria-label={t("delivery.verify.title")} className="flex flex-col gap-1.5 border-b border-line px-3 py-2.5">
      <h3 className="text-2xs font-medium text-muted-fg">{t("delivery.verify.title")}</h3>
      {check.length > 0 && (
        <p className="max-h-32 overflow-y-auto rounded-md border border-amber-500/30 bg-amber-500/10 px-2 py-1.5 break-all text-amber-300 select-text">{t("tasks.needs_person", { files: check.join(", ") })}</p>
      )}
      {verify.map((v, i) => {
        const attempt = String(v.attempt ?? "?");
        return (
          <div key={i} className="flex flex-col gap-0.5">
            {v.passed ? (
              <p className="text-emerald-400">
                {t("delivery.verify.passed", { attempt })}
                {v.reviewer && <span className="text-muted-fg"> · {t("delivery.verify.reviewer", { reviewer: v.reviewer })}</span>}
              </p>
            ) : (
              <p className={v.sentBack ? "text-amber-300" : "text-red-400"}>{t(v.needsPerson.length > 0 ? "delivery.verify.needs_person" : v.sentBack ? "delivery.verify.sent_back" : "delivery.verify.blocked", { attempt })}</p>
            )}
            {v.fallback && <p className="text-2xs break-words text-muted-fg select-text">{t("delivery.fallback", { reason: v.fallback })}</p>}
            <UnreadFiles notRead={v.notRead} second={v.second} />
            {v.commands.length > 0 && (
              <ul className="font-mono text-2xs text-muted-fg">
                {v.commands.map((c, j) => (
                  <li key={j} className="truncate" title={c.command}>
                    {c.command} <span className="tabular-nums">{c.duration_s}s</span>
                  </li>
                ))}
              </ul>
            )}
            {v.structured && v.findings.length > 0 ? (
              <p className="text-2xs text-muted-fg">{t("delivery.findings", { count: v.findings.length })}</p>
            ) : (
              v.reason && <p className="font-mono text-2xs break-words whitespace-pre-wrap text-muted-fg select-text">{v.reason}</p>
            )}
          </div>
        );
      })}
      {loose.length > 0 && (
        <div className="mt-1 flex flex-col gap-1">
          <p className="text-2xs text-muted-fg">{t("delivery.finding.elsewhere")}</p>
          {loose.map((f, i) => (
            <FindingNote key={i} f={f} withFile />
          ))}
        </div>
      )}
    </section>
  );
}

type Action = "accept" | "send_back" | "block";

// Accept, Send back, Block: the dashboard's operator writes, which refuse a
// window that is not the local operator. Each opens its confirmation first;
// on a task stopped over its tests (check), Accept approves the change and
// merges nothing, and both its words say so;
// Send back and Block take the note the agent or the next person reads. How
// it went is a toast.
function Review({ project, task, canAccept, check, onChanged }: { project: ProjectTasks; task: Task; canAccept: boolean; check: string[]; onChanged: () => void }) {
  const t = useT();
  const [pending, setPending] = useState<Action | null>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    setPending(null);
    setNote("");
  }, [task.id]);
  if (task.status === "in-progress") return <p className="border-b border-line px-3 py-2 text-muted-fg">{t("shell.changes.running")}</p>;

  const url = taskBase(project, task.id);
  const needsNote = pending === "send_back" || pending === "block";
  const send = (kind: DecisionKind, path: string, body: object) =>
    decide(url, task, kind, note, () => postJSON(`${url}/${path}`, { ...body, client: "desktop" }), (reply) => (replyMessage(reply, "").includes("queued to merge") ? "merge_queued" : kind));
  const confirm = async () => {
    if (!pending || (needsNote && !note.trim())) return;
    setBusy(true);
    try {
      const reply =
        pending === "accept" && check.length > 0
          ? // Our words, not the server's: they are in the person's language.
            (await send("approved_tests", "accept", {}), t("shell.changes.accept_checks_done"))
          : pending === "accept"
          ? replyMessage(await send("approved", "accept", {}), t("shell.changes.accepted"))
          : pending === "send_back"
            ? replyMessage(await send("sent_back", "note", { note: note.trim(), retry: true }), t("shell.changes.sent_back"))
            : replyMessage(await send("blocked", "status", { status: "blocked", note: note.trim() }), t("shell.changes.blocked"));
      toast("success", reply);
      setPending(null);
      setNote("");
      onChanged();
    } catch (err) {
      toastError(err, (error) => t("tasks.steer.send_failed", { error }));
    } finally {
      setBusy(false);
    }
  };
  const pick = (a: Action) => {
    setPending(pending === a ? null : a);
  };
  const btn = (on: boolean) => `h-7 rounded-md border px-2.5 text-xs disabled:opacity-40 ${on ? "border-accent/60 bg-white/8 text-fg" : "border-line-strong hover:bg-white/8"}`;

  return (
    <div className="flex flex-col gap-2 border-b border-line px-3 py-2.5">
      <div className="flex flex-wrap gap-1.5">
        <button type="button" disabled={busy || !canAccept} aria-pressed={pending === "accept"} onClick={() => pick("accept")} className={btn(pending === "accept")}>
          {t("shell.changes.accept")}
        </button>
        <button type="button" disabled={busy} aria-pressed={pending === "send_back"} onClick={() => pick("send_back")} className={btn(pending === "send_back")}>
          {t("shell.changes.send_back")}
        </button>
        <button type="button" disabled={busy} aria-pressed={pending === "block"} onClick={() => pick("block")} className={`${btn(pending === "block")} text-red-300`}>
          {t("shell.changes.block")}
        </button>
      </div>
      {task.merged_locally && <p className="text-muted-fg">{t("shell.changes.landed")}</p>}
      {pending && (
        <div role="dialog" aria-label={t(`shell.changes.${pending}`)} className="flex flex-col gap-2 rounded-md border border-line-strong bg-bg p-2.5">
          {pending === "accept" && check.length > 0 ? (
            <p className="max-h-32 overflow-y-auto break-all text-fg/90 select-text">{t("shell.changes.accept_checks_confirm", { files: check.join(", ") })}</p>
          ) : (
            <p className="text-fg/90">{t(`shell.changes.${pending}_confirm`)}</p>
          )}
          {needsNote && (
            <textarea
              autoFocus
              rows={3}
              maxLength={2000}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void confirm();
                if (e.key === "Escape") setPending(null);
              }}
              aria-label={t(pending === "block" ? "shell.changes.reason_placeholder" : "shell.changes.note_placeholder")}
              placeholder={t(pending === "block" ? "shell.changes.reason_placeholder" : "shell.changes.note_placeholder")}
              className="block min-h-14 w-full resize-y rounded-md border border-line-strong bg-card px-2 py-1.5 text-xs outline-none select-text placeholder:text-muted-fg/60 focus:border-accent/60"
            />
          )}
          <div className="flex justify-end gap-1.5">
            <button type="button" disabled={busy} onClick={() => setPending(null)} className="h-7 rounded-md px-2.5 text-xs text-muted-fg hover:text-fg">
              {t("common.cancel")}
            </button>
            <button
              type="button"
              disabled={busy || (needsNote && !note.trim())}
              onClick={() => void confirm()}
              className={`inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium text-white disabled:opacity-40 ${pending === "block" ? "bg-red-600 hover:bg-red-600/90" : "bg-accent hover:bg-accent/90"}`}
            >
              {busy && <LoaderCircle className="size-3 animate-spin" />} {t("shell.changes.confirm")}
            </button>
          </div>
        </div>
      )}
    </div>

  );
}

// ---- one file's diff: unified, compact, after GitDiff's ----

type Tokens = { old: ThemedToken[][] | null; new: ThemedToken[][] | null };
type Item = { li: number; line: GitLine };

const KEEP = 3; // unchanged lines kept beside a change
const PAGE = 1500; // lines drawn before "show more"
const bg = (k: string) => (k === "add" ? "bg-emerald-500/10" : k === "del" ? "bg-red-500/10" : "");
const gutter = (k: string) => (k === "add" ? "bg-emerald-500/20 text-emerald-200/70" : k === "del" ? "bg-red-500/20 text-red-200/70" : "text-muted-fg/50");

// comments names the task's drafts; with none the lines take no comments.
export function FileDiff({ file, findings, comments }: { file: TaskDiffFile; findings: Finding[]; comments?: string }) {
  const t = useT();
  const { entries } = useDrafts(comments ?? "");
  const drafts = useMemo(() => new Map(entries.filter((e) => e.path === file.path).map((e) => [e.id, e])), [entries, file.path]);
  const hunks = useMemo(() => parsePatch(file.patch ?? ""), [file.patch]);
  // A finding sits under its line when the diff has that line on the new
  // side; the rest (no line, or a line outside the hunks) head the file.
  const { at, rest } = useMemo(() => {
    const shown = new Set(hunks.flatMap((h) => h.lines.filter((l) => l.kind !== "del" && l.newNo).map((l) => l.newNo)));
    const at = new Map<number, Finding[]>();
    const rest: Finding[] = [];
    for (const f of findings) {
      if (f.line && shown.has(f.line)) at.set(f.line, [...(at.get(f.line) ?? []), f]);
      else rest.push(f);
    }
    return { at, rest };
  }, [hunks, findings]);
  // A line with a finding stays out of the folds, like a changed one.
  const isChange = (i: Item) => {
    if (i.line.kind !== "context" || at.has(i.line.newNo)) return true;
    const a = drafts.size ? anchor(file.path, i.line) : null;
    return !!a && drafts.has(anchorId(a));
  };
  const plan = useMemo(() => highlightPlan(hunks), [hunks]);
  const [tokens, setTokens] = useState<Tokens>({ old: null, new: null });
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [limit, setLimit] = useState(PAGE);
  useEffect(() => {
    setTokens({ old: null, new: null });
    if (!hunks.length) return;
    const lang = langFor(file.path);
    let live = true;
    void Promise.all([tokenLines(plan.oldText, lang), tokenLines(plan.newText, lang)]).then(([o, n]) => live && setTokens({ old: o, new: n }));
    return () => {
      live = false;
    };
  }, [hunks, plan, file.path]);

  const note = "px-3 py-2 text-2xs text-muted-fg";
  const heading = rest.map((f, i) => <FindingNote key={i} f={f} />);
  if (file.binary || !hunks.length) {
    return (
      <>
        {heading}
        <p className={note}>{t(file.binary ? "shell.changes.binary" : "shell.changes.no_lines")}</p>
      </>
    );
  }

  let budget = limit;
  let total = 0;
  let cut = false;
  const rows: React.ReactNode[] = [];
  // The lines drawn, by side and number: one click and one key handler serve
  // them all.
  const anchors = new Map<string, Anchor>();
  const addLabel = comments ? t("tasks.comment_add") : "";
  const text = (hi: number, li: number, line: GitLine) => {
    const ref = plan.refs[hi]?.[li];
    const toks = ref ? tokens[ref.side]?.[ref.i] : undefined;
    if (!toks) return line.text.replace(/\r$/, "");
    return toks.map((tk, k) => (
      <span key={k} style={{ color: tk.color, fontStyle: tk.fontStyle && tk.fontStyle & 1 ? "italic" : undefined }}>
        {tk.content}
      </span>
    ));
  };
  hunks.forEach((h, hi) => {
    total += h.lines.length;
    if (cut) return;
    rows.push(
      <div key={`h${hi}`} className="sticky left-0 w-max bg-sky-500/10 px-2 text-sky-200/80">
        {h.header}
      </div>,
    );
    const draw = ({ li, line }: Item) => {
      if (cut) return;
      if (budget-- <= 0) {
        cut = true;
        return;
      }
      const a = comments ? anchor(file.path, line) : null;
      const spot = a ? `${a.side}:${a.line}` : "";
      const draft = a ? drafts.get(anchorId(a)) : undefined;
      const no = line.newNo || line.oldNo || "";
      const numbers = `w-9 shrink-0 px-1 text-right select-none ${gutter(line.kind)}`;
      // One line in the Tab order; the arrows move between the rest.
      const first = anchors.size === 0;
      if (a) anchors.set(spot, a);
      rows.push(
        <div key={`${hi}:${li}`} className={`flex ${bg(line.kind)}`}>
          {a ? (
            <button type="button" data-row={spot} tabIndex={first ? 0 : -1} title={addLabel} aria-label={`${addLabel} (${a.side === "old" ? "−" : ""}${a.line})`} className={`${numbers} cursor-pointer hover:bg-accent/30 focus-visible:bg-accent/40 ${draft?.text ? "font-bold underline" : ""}`}>
              {no}
            </button>
          ) : (
            <span className={numbers}>{no}</span>
          )}
          <span className={`w-3.5 shrink-0 text-center select-none ${line.kind === "add" ? "text-emerald-300" : "text-red-300"}`}>{line.kind === "add" ? "+" : line.kind === "del" ? "−" : ""}</span>
          <span className={`pr-3 whitespace-pre ${line.kind === "meta" ? "text-muted-fg/70 italic" : ""}`}>{text(hi, li, line)}</span>
        </div>,
      );
      // Pinned to the panel's width (100cqw), not the widest line's.
      if (comments && draft && draft.typing !== undefined)
        rows.push(
          <div key={`c${draft.id}`} className="sticky left-0 w-[100cqw]">
            <CommentBox owner={comments} entry={draft} done={(el) => el.closest("[data-rows]")?.querySelector<HTMLElement>(`[data-row="${spot}"]`)?.focus()} />
          </div>,
        );
      if (line.kind !== "del")
        (at.get(line.newNo) ?? []).forEach((f, k) =>
          rows.push(
            <div key={`${hi}:${li}:f${k}`} className="sticky left-0 w-[100cqw]">
              <FindingNote f={f} />
            </div>,
          ),
        );
    };
    foldRuns(
      h.lines.map((line, li) => ({ li, line })),
      isChange,
      KEEP,
    ).forEach((it) => {
      if (!("fold" in it)) return draw(it);
      const f = it as Fold<Item>;
      const key = `${hi}:${f.fold[0].li}`;
      if (open.has(key)) return f.fold.forEach(draw);
      if (cut) return;
      rows.push(
        <button key={`f${key}`} type="button" onClick={() => setOpen(new Set(open).add(key))} className="sticky left-0 block w-max bg-muted/20 px-3 text-muted-fg/80 hover:text-fg">
          ⋯ {t("shell.changes.unchanged", { count: f.fold.length })}
        </button>,
      );
    });
  });

  return (
    <div className="my-1 ml-1.5 overflow-hidden rounded-md border border-line bg-bg">
      {file.truncated && <p className="border-b border-line px-2 py-1 text-2xs text-amber-300">{t("shell.changes.truncated")}</p>}
      {heading}
      <div className="@container overflow-x-auto py-1 font-mono text-2xs leading-4 select-text">
        <div
          data-rows
          className="w-max min-w-full"
          onClick={(e) => {
            const a = anchors.get((e.target as HTMLElement).closest<HTMLElement>("[data-row]")?.dataset.row ?? "");
            if (!a || !comments) return;
            focusBox(anchorId(a));
            openBox(comments, a);
          }}
          onKeyDown={(e) => {
            const from = e.target as HTMLElement;
            if (!from.dataset.row || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
            e.preventDefault();
            const all = [...e.currentTarget.querySelectorAll<HTMLElement>("[data-row]")];
            all[all.indexOf(from) + (e.key === "ArrowUp" ? -1 : 1)]?.focus();
          }}
        >
          {rows}
        </div>
        {cut && (
          <button type="button" onClick={() => setLimit(limit + PAGE)} className="sticky left-0 mx-2 my-1 rounded border border-line-strong px-2 py-0.5 text-2xs text-muted-fg hover:bg-white/8">
            {t("shell.changes.show_more", { count: Math.max(total - limit, 1) })}
          </button>
        )}
      </div>
    </div>
  );
}
