import { copyOrSay } from "../clipboard";
import { lazy, Suspense, useEffect, useState } from "react";
import { decide, useDecision, type DecisionKind } from "../decision";
import { DecisionLine } from "./DecisionLine";
import { AlertTriangle, ChevronDown, ChevronUp, FileText, GitMerge, GitPullRequest, LoaderCircle } from "lucide-react";
import { projectBase, type ProjectRef, type ProjectTasks, type Task } from "../api";
import { Git } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { shownModel } from "../handover";
import { ModelName, StatusDot } from "./bits";
import { statusLabel } from "../board";
import { fmt, hasKey, t as tr, useT, type MessageKey } from "../i18n";
import { Markdown } from "./Code";
import { TaskActivity } from "./TaskActivity";
import { TaskEvidence } from "./TaskEvidence";
import { blockReason } from "../taskOverview";
import { adviceLines, isSmall } from "../taskSize";
import { sourceState } from "../taskDiffView";
import { postJSON, replyMessage, taskBase } from "../taskApi";
import { causeOf } from "../coded";
import { codedToast, errorToast, refuseOffline, toast, toastError, toasts } from "../toasts";
import { canAct, type CanAct, type ServersState } from "../servers";
import type { TaskWorktree } from "../models";
import { taskWorktree } from "../worktrees";
import { useWorktrees } from "./Worktrees";
import { denials } from "../taskCard";
import { STATE } from "../stateColors";

// A refused task's notice, in the chunk the board's cards load it from.
const TaskRefusal = lazy(() => import("./perms/TaskRefusal"));

// A task as the dashboard's task page draws it (web/src/pages/TaskPage.tsx):
// the brief in the middle with its activity and the operator's controls; the
// properties go to the right panel (TaskProperties). Same endpoints, served
// in-process under /p/<project>/; the activity is its own module (TaskActivity),
// the right panel's too.

type Props = {
  project: ProjectTasks;
  task: Task;
  onOpenTask: (id: string) => void;
  onChanged: () => void;
  onOpenWorktree: (projectRoot: string, wt: TaskWorktree) => void;
  onOpenTerminal: (root: string) => void;
  onOpenTaskDiff: (project: string, task: string) => void;
  // The servers the page knows: a remote project's task page is read-only while its server is not connected (FR-33).
  servers?: ServersState;
};

// What an operator action on this project may do now: local projects and connected servers pass.
const guardOf = (root: string, servers?: ServersState): CanAct => (servers ? canAct(root, servers) : { ok: true });
// An action an offline server refuses (FR-33), as a toast.
const refuse = (r: Extract<CanAct, { ok: false }>) => void toasts.push(codedToast("warning", r.code, r.params, `${r.params.server} is offline`));

export function TaskPage({ project, task, onOpenTask, onChanged, onOpenWorktree, onOpenTerminal, onOpenTaskDiff, servers }: Props) {
  const t = useT();
  const guard = guardOf(project.root, servers);
  const [copied, setCopied] = useState(false);
  // Whether there is anything to compare (FR-21, sourceState): a source, none
  // yet (its reason kept as the hint), or a failed lookup, whose reason is a
  // toast, never "nothing yet".
  const [source, setSource] = useState<{ state: "some" | "none" | "error"; reason: string } | null>(null);
  useEffect(() => {
    setSource(null);
    let live = true;
    Git.TaskSource(project.root, task.id).then(
      (s) => {
        if (!live) return;
        const state = sourceState(s);
        setSource({ state, reason: s.error ?? "" });
        if (state === "error") toasts.push(codedToast("error", s.errorCode, s.params, s.error ?? ""));
      },
      (err) => {
        if (!live) return;
        setSource({ state: "error", reason: "" });
        toasts.push(causeOf(err) ? errorToast(err) : { ...errorToast(err), text: tr("taskdiff.failed") });
      },
    );
    return () => {
      live = false;
    };
  }, [project.root, task.id, task.status]);
  // The project's worktrees, kept fresh; the actions show only when this task has one (FR-1).
  const wts = useWorktrees(project.root);
  const wt = taskWorktree(task.id, wts.list);
  const all = project.tasks;
  const index = all.findIndex((x) => x.id === task.id);
  const prev = index > 0 ? all[index - 1] : undefined;
  const next = index >= 0 && index < all.length - 1 ? all[index + 1] : undefined;
  const decision = useDecision(taskBase(project, task.id), task);
  const reason = decision ? undefined : blockReason(task);
  const advice = adviceLines(task);
  const arrow = "flex size-7 items-center justify-center rounded-md border border-line-strong bg-card text-fg/80 hover:text-fg disabled:opacity-40";

  const copyId = async () => {
    if (!(await copyOrSay(task.id))) return;
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1500);
  };

  return (
    <div className="flex h-full flex-col text-[13px]">
      <div className="flex shrink-0 items-center gap-1.5 border-b border-line px-4 py-2">
        <span className="text-xs text-muted-fg">{project.project_name || project.project_id}</span>
        <span className="text-xs text-muted-fg">›</span>
        <span className="font-mono text-xs text-muted-fg select-text">{task.id}</span>
        <div className="ml-auto flex items-center gap-1.5">
          {wt && (
            <>
              <button type="button" onClick={() => onOpenWorktree(project.root, wt)} className="h-7 rounded-md border border-line-strong bg-card px-2.5 text-xs hover:bg-hover">
                {t("worktrees.open")}
              </button>
              <button type="button" onClick={() => onOpenTerminal(wt.root)} className="h-7 rounded-md border border-line-strong bg-card px-2.5 text-xs hover:bg-hover">
                {t("worktrees.open_terminal")}
              </button>
            </>
          )}
          {source?.state === "some" && (
            <button type="button" onClick={() => onOpenTaskDiff(projectBase(project), task.id)} className="h-7 rounded-md border border-line-strong bg-card px-2.5 text-xs hover:bg-hover">
              {t("taskdiff.action")}
            </button>
          )}
          {source?.state === "none" && (
            <span title={source.reason || undefined} className="text-xs text-muted-fg">
              {t("taskdiff.nothing")}
            </span>
          )}
          {index >= 0 && (
            <span className="text-xs tabular-nums text-muted-fg">
              {t("tasks.page.position", { index: index + 1, total: all.length })}
            </span>
          )}
          <button type="button" aria-label={t("tasks.page.prev")} title={t("tasks.page.prev")} disabled={!prev} onClick={() => prev && onOpenTask(prev.id)} className={arrow}>
            <ChevronUp className="size-3.5" />
          </button>
          <button type="button" aria-label={t("tasks.page.next")} title={t("tasks.page.next")} disabled={!next} onClick={() => next && onOpenTask(next.id)} className={arrow}>
            <ChevronDown className="size-3.5" />
          </button>
          <button type="button" onClick={() => void copyId()} className="h-7 rounded-md border border-line-strong bg-card px-2.5 text-xs hover:bg-hover">
            {copied ? t("common.copied") : t("tasks.page.copy_id")}
          </button>
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto select-text">
        <div className="mx-auto flex max-w-[760px] flex-col gap-7 px-8 pt-8 pb-10">
          {!guard.ok && (
            <div role="status" data-testid="task-offline" className="flex gap-2 rounded-lg border border-yellow-500/30 bg-yellow-500/10 px-3 py-2 text-xs text-yellow-200">
              <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
              <span>{t("remote.offline.page", { server: guard.params.server, since: guard.params.since || "—" })}</span>
            </div>
          )}
          <div className="space-y-2.5">
            <h1 className="flex items-start gap-2 text-2xl leading-tight font-semibold tracking-[-0.02em]">
              <span className="mt-2.5">
                <StatusDot status={task.status} />
              </span>
              {task.title}
            </h1>
            {task.description ? <Markdown text={task.description} /> : <p className="text-sm text-muted-fg">{t("tasks.page.no_description")}</p>}
          </div>

          {decision && (
            <div role="note" className="rounded-lg border border-sky-500/30 bg-sky-500/10 px-3 py-2.5">
              <DecisionLine task={task} decision={decision} project={project} layout="page" />
            </div>
          )}

          {denials(task) && (
            <Suspense fallback={null}>
              <TaskRefusal project={project} task={task} guard={() => guard.ok || (refuseOffline(guard), false)} onChanged={onChanged} />
            </Suspense>
          )}

          {reason && (
            <div role="note" className={`flex gap-2.5 rounded-lg border px-3 py-2.5 ${STATE.blocked.box}`}>
              <AlertTriangle className={`mt-0.5 size-4 shrink-0 ${STATE.blocked.text}`} />
              <div className="space-y-0.5">
                <p className={`font-medium ${STATE.blocked.text}`}>{statusLabel("blocked")}</p>
                <p className="whitespace-pre-wrap">{reason}</p>
              </div>
            </div>
          )}

          {advice.length > 0 && (
            <div role="note" className="flex gap-2.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2.5">
              <AlertTriangle className="mt-0.5 size-4 shrink-0 text-amber-300" />
              <div className="space-y-0.5">
                <p className="font-medium text-amber-300">{t("tasks.advice.title")}</p>
                <ul>
                  {advice.map((line, i) => (
                    <li key={i}>{line}</li>
                  ))}
                </ul>
              </div>
            </div>
          )}

          {task.reason && (
            <section className="space-y-1">
              <h2 className="text-xs font-medium text-muted-fg">{t("tasks.page.why_model")}</h2>
              <p className="text-sm whitespace-pre-wrap text-muted-fg">{task.reason}</p>
            </section>
          )}

          {task.files.length > 0 && (
            <section className="space-y-2">
              <h2 className="text-xs font-medium text-muted-fg">{t("tasks.page.files", { count: task.files.length })}</h2>
              <ul className="flex flex-wrap gap-1.5">
                {task.files.map((f) => (
                  <li key={f} className="rounded-md border border-line-strong px-2 py-0.5 font-mono text-xs text-fg/85">
                    {f}
                  </li>
                ))}
              </ul>
            </section>
          )}

          <TaskEvidence project={project} taskId={task.id} />
          <TaskActivity key={task.id} project={project} task={task} />
          <Steer project={project} task={task} onChanged={onChanged} guard={guard} />
        </div>
      </div>
    </div>
  );
}

// The operator's controls (web's TaskSteer): a note for the next attempt;
// while it runs, stop and hold or stop and retry; once held, unblock; a
// question the agent asked, answered. How each went is a toast.
function Steer({ project, task, onChanged, guard }: { project: ProjectRef; task: Task; onChanged: () => void; guard: CanAct }) {
  const t = useT();
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const running = task.status === "in-progress";
  const held = task.status === "blocked";
  const question = held ? task.question : undefined;
  const url = taskBase(project, task.id);

  const run = async (action: () => Promise<string>) => {
    // An offline server refuses before any request is made (FR-33); the action is dropped, never queued.
    if (!guard.ok) return refuse(guard);
    setBusy(true);
    try {
      toast("success", await action());
      setNote("");
      onChanged();
    } catch (err) {
      toastError(err, (error) => t("tasks.steer.send_failed", { error }));
    } finally {
      setBusy(false);
    }
  };
  // A write that decides something shows on the task before it is answered.
  const send = (kind: DecisionKind, said: string, path: string, body: object) => decide(url, task, kind, said, () => postJSON(`${url}/${path}`, { ...body, client: "desktop" }));
  const stop = (hold: boolean) => run(async () => replyMessage(await send(hold ? "held" : "stopped", note, "stop", { hold, note }), t("tasks.steer.stopped")));
  const answer = (text: string) => run(async () => replyMessage(await send("answered", text, "answer", { answer: text }), t("tasks.steer.answered")));
  const btn = "h-7 rounded-md border border-line-strong px-2.5 text-xs hover:bg-muted disabled:opacity-40";

  return (
    <section className="space-y-2 rounded-[10px] border border-line-strong bg-card p-3">
      <h2 className="text-xs font-medium text-muted-fg">{t("tasks.steer.title")}</h2>
      {question && (
        <div className="space-y-1.5 rounded-md border border-yellow-500/40 bg-bg p-2.5">
          <p className="text-xs text-muted-fg">{t("tasks.steer.asks")}</p>
          <p className="text-[13px] font-medium whitespace-pre-wrap">{question.text}</p>
          {question.options?.length ? (
            <div className="flex flex-wrap gap-1.5">
              {question.options.map((o) => (
                <button key={o} type="button" disabled={busy} className={btn} onClick={() => void answer(o)}>
                  {o}
                </button>
              ))}
            </div>
          ) : null}
        </div>
      )}
      <textarea
        aria-label={t("tasks.steer.note_label")}
        placeholder={t("tasks.steer.note_placeholder")}
        rows={3}
        maxLength={2000}
        value={note}
        onChange={(e) => setNote(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && note.trim()) void run(async () => (await postJSON(`${url}/note`, { note }), t("tasks.steer.note_added")));
        }}
        className="block min-h-16 w-full resize-y rounded-md border border-line-strong bg-bg px-2.5 py-2 text-[13px] outline-none placeholder:text-muted-fg/70 focus:border-accent"
      />
      <div className="flex flex-wrap items-center gap-2">
        <p className="text-xs text-muted-fg">{t("tasks.steer.note_hint")}</p>
        <div className="ml-auto flex flex-wrap gap-1.5">
          {running && (
            <>
              <button type="button" disabled={busy} onClick={() => void stop(true)} className={`${btn} border-red-500/40 text-red-400`}>
                {t("tasks.steer.stop_hold")}
              </button>
              <button type="button" disabled={busy} onClick={() => void stop(false)} className={btn}>
                {t("tasks.steer.stop_retry")}
              </button>
            </>
          )}
          {question && (
            <button type="button" disabled={busy || !note.trim()} onClick={() => void answer(note)} className={btn}>
              {t("tasks.steer.answer")}
            </button>
          )}
          {held && (
            <button type="button" disabled={busy} onClick={() => void run(async () => replyMessage(await send("unblocked", note, "status", { status: "todo", note }), t("tasks.steer.unblocked")))} className={btn}>
              {t("tasks.steer.unblock")}
            </button>
          )}
          <button
            type="button"
            disabled={busy || !note.trim()}
            onClick={() => void run(async () => (await postJSON(`${url}/note`, { note }), t("tasks.steer.note_added")))}
            className="inline-flex h-7 items-center gap-1.5 rounded-md bg-accent px-2.5 text-xs font-medium text-white hover:bg-accent/90 disabled:opacity-40"
          >
            {busy && <LoaderCircle className="size-3 animate-spin" />} {t("tasks.steer.add_note")}
          </button>
        </div>
      </div>
    </section>
  );
}

// A CI status in words when it is one orch names; else as it came.
const ciStatus = (s: string) => {
  const key = `tasks.props.ci.${s}`;
  return hasKey(key) ? tr(key as MessageKey) : s;
};

// What a task can be moved to by hand; in progress is the run's to set.
const MOVABLE = ["backlog", "todo", "blocked", "done"] as const;

// The task's properties, for the right panel (web's Properties aside).
export function TaskProperties({ project, task, onOpenTask, onChanged, servers }: { project: ProjectTasks; task: Task; onOpenTask: (id: string) => void; onChanged: () => void; servers?: ServersState }) {
  const t = useT();
  const guard = guardOf(project.root, servers);
  const byId = new Map(project.tasks.map((x) => [x.id, x]));
  const blocks = project.tasks.filter((x) => x.dependencies.includes(task.id));
  const running = task.status === "in-progress";
  const move = async (status: string) => {
    if (!guard.ok) return refuse(guard);
    let note = "";
    if (status === "blocked") {
      note = window.prompt(t("tasks.props.block_prompt"))?.trim() ?? "";
      if (!note) return;
    }
    try {
      const url = taskBase(project, task.id);
      const kind = status === "todo" && task.status === "blocked" ? "unblocked" : (status as DecisionKind);
      await decide(url, task, kind, note, () => postJSON(`${url}/status`, { status, note, client: "desktop" }));
      onChanged();
    } catch (err) {
      toastError(err);
    }
  };
  const prop = (label: string, value: React.ReactNode) => (
    <>
      <dt className="text-xs text-muted-fg">{label}</dt>
      <dd className="min-w-0 px-2">{value}</dd>
    </>
  );
  const ref = (id: string) => {
    const dep = byId.get(id);
    return (
      <button key={id} type="button" onClick={() => onOpenTask(id)} className="flex min-w-0 items-center gap-2 rounded-md px-2 py-1 text-left hover:bg-muted">
        <StatusDot status={dep?.status ?? "backlog"} />
        <span className="shrink-0 font-mono text-xs text-muted-fg">{id}</span>
        <span className="truncate">{dep?.title ?? ""}</span>
      </button>
    );
  };

  return (
    <div className="flex flex-col gap-5 px-4 py-5 text-[13px] select-text">
      <h2 className="-mb-2 text-xs font-medium text-muted-fg">{t("tasks.props.title")}</h2>
      <dl className="grid grid-cols-[96px_minmax(0,1fr)] items-center gap-x-2 gap-y-2">
        <dt className="text-xs text-muted-fg">{t("tasks.props.status")}</dt>
        <dd className="flex min-w-0 items-center gap-1 pl-2">
          <StatusDot status={task.status} />
          <select
            aria-label={t("tasks.props.status")}
            value={task.status}
            disabled={running}
            onChange={(e) => void move(e.target.value)}
            className="h-[26px] min-w-0 flex-1 cursor-pointer rounded-md bg-transparent px-1 text-[13px] outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-accent disabled:cursor-default"
          >
            {running && <option value={task.status}>{statusLabel("in-progress")}</option>}
            {MOVABLE.map((s) => (
              <option key={s} value={s}>
                {statusLabel(s)}
              </option>
            ))}
          </select>
        </dd>
        {prop(t("tasks.props.model"), <ModelName task={task} className="font-mono text-xs" />)}
        {shownModel(task).note && <dd className="col-span-2 text-xs text-muted-fg">{shownModel(task).note}</dd>}
        {isSmall(task) && prop(t("tasks.size.label"), t("tasks.size.small"))}
        {prop(t("tasks.props.phase"), <span className="tabular-nums">{task.phase}</span>)}
        {prop(t("tasks.props.estimate"), <span className="tabular-nums">{task.estimate_hours ? fmt.unit(task.estimate_hours, "hour") : "—"}</span>)}
        {task.max_attempts ? prop(t("tasks.props.attempts"), <span className="tabular-nums">{t("tasks.props.attempts_max", { count: task.max_attempts })}</span>) : null}
        {prop(t("tasks.props.critical"), <span className={task.on_critical_path ? "text-accent-soft" : "text-muted-fg"}>{t(task.on_critical_path ? "tasks.props.yes" : "tasks.props.no")}</span>)}
      </dl>

      <section className="flex flex-col gap-1.5 border-t border-line pt-4">
        <h3 className="text-xs font-medium text-muted-fg">{t("tasks.props.depends")}</h3>
        {task.dependencies.length ? task.dependencies.map(ref) : <span className="px-2 text-xs text-muted-fg/70">{t("tasks.props.none")}</span>}
        {blocks.length > 0 && (
          <>
            <h3 className="mt-2 text-xs font-medium text-muted-fg">{t("tasks.props.blocks")}</h3>
            {blocks.map((x) => ref(x.id))}
          </>
        )}
      </section>

      {(task.pr_url || task.spec_ref || task.merged_locally) && (
        <section className="flex flex-col gap-1.5 border-t border-line pt-4">
          <h3 className="text-xs font-medium text-muted-fg">{t("tasks.props.links")}</h3>
          {task.pr_url && (
            <a href={task.pr_url} target="_blank" rel="noopener noreferrer" className="flex items-center gap-2 rounded-md px-2 py-1 hover:bg-muted">
              <GitPullRequest className="size-3.5 text-muted-fg" /> {t("tasks.props.pr")}
              {task.ci_status && (
                <span className={`ml-auto text-xs ${task.ci_status === "failure" ? STATE.blocked.text : task.ci_status === "success" ? STATE.done.text : STATE.ci.text}`}>
                  {t("tasks.props.ci", { status: ciStatus(task.ci_status) })}
                </span>
              )}
            </a>
          )}
          {task.merged_locally && (
            <span className="flex items-center gap-2 px-2 py-1">
              <GitMerge className="size-3.5 text-muted-fg" /> {t("tasks.props.merged_locally")}
            </span>
          )}
          {task.spec_ref && (
            <span className="flex min-w-0 items-center gap-2 px-2 py-1">
              <FileText className="size-3.5 shrink-0 text-muted-fg" />
              <span className="truncate font-mono text-xs">{task.spec_ref}</span>
            </span>
          )}
        </section>
      )}

      {running && (
        <section className="space-y-1 rounded-lg border border-line-strong bg-bg p-3">
          <h3 className={`flex items-center gap-1.5 text-xs font-medium ${STATE["in-progress"].text}`}>
            <span className={`size-1.5 animate-pulse rounded-full ${STATE["in-progress"].dot}`} /> {t("tasks.props.agent_working")}
          </h3>
          <ModelName task={task} className="font-mono text-xs text-muted-fg" />
        </section>
      )}

      {task.last_updated && <p className="text-xs text-muted-fg">{t("tasks.props.updated", { when: fmt.relative(task.last_updated) })}</p>}
    </div>
  );
}
