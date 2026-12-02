import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ThemedToken } from "shiki";
import { ChevronDown, ChevronRight, LoaderCircle, RefreshCw } from "lucide-react";
import type { GitLine } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import type { ProjectTasks, Task } from "../api";
import { tokenLines } from "../gitHighlight";
import { langFor } from "../highlight";
import { useT } from "../i18n";
import { foldRuns, highlightPlan, splitPath, type Fold } from "../scm";
import { errorText, postJSON, replyMessage, taskBase } from "../taskApi";
import { diffProblem, diffTotals, parsePatch, type DiffProblem, type TaskDiff, type TaskDiffFile } from "../taskDiff";
import { IconButton } from "./bits";

// The right panel's Changes tab: what the selected task's branch changed
// against its base (GET …/task/{id}/diff), file by file, each file's diff on a
// click in the diff tab's colours, folds and highlighting (scm.ts); and the
// operator's review — Accept, Send back with a note, Block with a reason —
// each confirmed first. CI and the verify's evidence are the task page's, later.

type Load = { diff: TaskDiff | null; problem: { kind: DiffProblem; detail: string } | null; loading: boolean };

function useTaskDiff(projectId: string, taskId: string, stamp: string) {
  const [state, setState] = useState<Load>({ diff: null, problem: null, loading: true });
  const seq = useRef(0);
  const load = useCallback(async () => {
    const n = ++seq.current;
    setState((s) => ({ ...s, loading: true }));
    try {
      const res = await fetch(`${taskBase(projectId, taskId)}/diff`);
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
  }, [projectId, taskId]);
  useEffect(() => {
    setState({ diff: null, problem: null, loading: true });
  }, [projectId, taskId]);
  useEffect(() => void load(), [load, stamp]);
  return { ...state, reload: load };
}

export function TaskChanges({ project, task, onChanged }: { project: ProjectTasks; task: Task; onChanged: () => void }) {
  const t = useT();
  const { diff, problem, loading, reload } = useTaskDiff(project.project_id, task.id, task.last_updated);
  const [openPath, setOpenPath] = useState("");
  useEffect(() => setOpenPath(""), [task.id]);
  const totals = diffTotals(diff?.files ?? []);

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
                <span className="shrink-0 text-fg/90">{name}</span>
                <span className="min-w-0 flex-1 truncate text-2xs text-muted-fg">{dir}</span>
                <span className="shrink-0 font-mono text-2xs tabular-nums">
                  <span className="text-emerald-400">+{f.additions}</span> <span className="text-red-400">−{f.deletions}</span>
                </span>
              </button>
              {open && <FileDiff file={f} />}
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
      <Review project={project} task={task} canAccept={!!diff && !task.merged_locally} onChanged={onChanged} />
      {body}
    </div>
  );
}

type Action = "accept" | "send_back" | "block";

// Accept, Send back, Block: the dashboard's operator writes, which refuse a
// window that is not the local operator. Each opens its confirmation first;
// Send back and Block take the note the agent or the next person reads.
function Review({ project, task, canAccept, onChanged }: { project: ProjectTasks; task: Task; canAccept: boolean; onChanged: () => void }) {
  const t = useT();
  const [pending, setPending] = useState<Action | null>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    setPending(null);
    setNote("");
    setResult("");
    setError("");
  }, [task.id]);
  if (task.status === "in-progress") return <p className="border-b border-line px-3 py-2 text-muted-fg">{t("shell.changes.running")}</p>;

  const url = taskBase(project.project_id, task.id);
  const needsNote = pending === "send_back" || pending === "block";
  const confirm = async () => {
    if (!pending || (needsNote && !note.trim())) return;
    setBusy(true);
    setError("");
    setResult("");
    try {
      const reply =
        pending === "accept"
          ? replyMessage(await postJSON(`${url}/accept`, {}), t("shell.changes.accepted"))
          : pending === "send_back"
            ? replyMessage(await postJSON(`${url}/note`, { note: note.trim(), retry: true }), t("shell.changes.sent_back"))
            : replyMessage(await postJSON(`${url}/status`, { status: "blocked", note: note.trim() }), t("shell.changes.blocked"));
      setResult(reply);
      setPending(null);
      setNote("");
      onChanged();
    } catch (err) {
      setError(t("tasks.steer.send_failed", { error: errorText(err) }));
    } finally {
      setBusy(false);
    }
  };
  const pick = (a: Action) => {
    setPending(pending === a ? null : a);
    setError("");
    setResult("");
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
          <p className="text-fg/90">{t(`shell.changes.${pending}_confirm`)}</p>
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
      {result && (
        <p role="status" className="text-fg/90">
          {result}
        </p>
      )}
      {error && (
        <p role="alert" className="text-red-400">
          {error}
        </p>
      )}
    </div>
  );
}

// ---- one file's diff: unified, compact, after GitDiff's ----

type Tokens = { old: ThemedToken[][] | null; new: ThemedToken[][] | null };
type Item = { li: number; line: GitLine };

const KEEP = 3; // unchanged lines kept beside a change
const PAGE = 1500; // lines drawn before "show more"
const isChange = (i: Item) => i.line.kind !== "context";
const bg = (k: string) => (k === "add" ? "bg-emerald-500/10" : k === "del" ? "bg-red-500/10" : "");
const gutter = (k: string) => (k === "add" ? "bg-emerald-500/20 text-emerald-200/70" : k === "del" ? "bg-red-500/20 text-red-200/70" : "text-muted-fg/50");

function FileDiff({ file }: { file: TaskDiffFile }) {
  const t = useT();
  const hunks = useMemo(() => parsePatch(file.patch ?? ""), [file.patch]);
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
  if (file.binary) return <p className={note}>{t("shell.changes.binary")}</p>;
  if (!hunks.length) return <p className={note}>{t("shell.changes.no_lines")}</p>;

  let budget = limit;
  let total = 0;
  let cut = false;
  const rows: React.ReactNode[] = [];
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
      rows.push(
        <div key={`${hi}:${li}`} className={`flex ${bg(line.kind)}`}>
          <span className={`w-9 shrink-0 px-1 text-right select-none ${gutter(line.kind)}`}>{line.newNo || line.oldNo || ""}</span>
          <span className={`w-3.5 shrink-0 text-center select-none ${line.kind === "add" ? "text-emerald-300" : "text-red-300"}`}>{line.kind === "add" ? "+" : line.kind === "del" ? "−" : ""}</span>
          <span className={`pr-3 whitespace-pre ${line.kind === "meta" ? "text-muted-fg/70 italic" : ""}`}>{text(hi, li, line)}</span>
        </div>,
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
      <div className="overflow-x-auto py-1 font-mono text-2xs leading-4 select-text">
        <div className="w-max min-w-full">{rows}</div>
        {cut && (
          <button type="button" onClick={() => setLimit(limit + PAGE)} className="sticky left-0 mx-2 my-1 rounded border border-line-strong px-2 py-0.5 text-2xs text-muted-fg hover:bg-white/8">
            {t("shell.changes.show_more", { count: Math.max(total - limit, 1) })}
          </button>
        )}
      </div>
    </div>
  );
}
