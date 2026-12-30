import { lazy, Suspense, useEffect, useMemo, useReducer, useRef, useState } from "react";
import { Hourglass, ScrollText } from "lucide-react";
import { Events } from "@wailsio/runtime";
import { Projects, Servers as ServersApi } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { projectBase, type ProjectRef, type Task } from "../api";
import { causeOf, type CodeParams } from "../coded";
import { hostLabel, hostOf } from "../hosts";
import { nextRun, type NextRun, type RunOptions } from "../nextRun";
import { startRun } from "../runStart";
import { awaitingCI } from "../taskCard";
import { adviceLines } from "../taskSize";
import { codedToast, toasts } from "../toasts";
import { fmt, t as tr, useLanguage, useT, type MessageKey } from "../i18n";
import "../i18n/runfeed";
import { boardMark, buildFeed, own, runEvents } from "../runFeed";
import { hostOffset, macOffset, parseLog } from "../runLog";
import { buttons, guardRun, initRunPanel, noRunYet, runCode, runReducer, viewText, type RunOutputEvent } from "../runs";
import { summarize, type RunSummary } from "../runSummary";
import { initialServers, serversReducer, type ServerInfo } from "../servers";
import { withRunTrust } from "../runTrust";
import { visible } from "../agentTrust";
import { usePreRun } from "./perms/PreRun";
import { RunFeed } from "./RunFeed";
import { RunTrustPrompt, useRunTrust } from "./RunTrustPrompt";
import { useRunData } from "./useRunData";
import { STATE } from "../stateColors";

// C12's run panel (FR-36..FR-38): start, stop and follow `orch run` of a
// project, on its server or on this Mac. The state and the output rules live
// in runs.ts; this only wires the bound calls and the "run-output" events to
// it. A refusal or a failure of start and stop is a toast, worded for where
// the run is (runCode); a project no run has written a log for yet just shows
// no output.
//
// confirmRun (arch 004 D9): an Estimate's Run in the chat brought the
// operator here; the panel asks once, "Start the run?", and only its Start
// calls the panel's own start. Either answer calls onConfirmHandled, so the
// tab drops the flag and a later Run asks again.
//
// Either way to start goes through start, one at a time for a project, and
// there one whose files name commands nobody allowed yet is asked about first
// (runTrust.ts).
//
// What the run did is an activity feed (runFeed.ts: orch.db's events of the
// run, off the project's dashboard API, with the log's lines that say more),
// each task a chip that opens it (onOpenTask); the raw log is behind View
// log. The header says when the run started (its id in the tooltip) and where
// it stands (runSummary.ts): tasks done, spent against the estimate, time
// left, tasks a provider's budget holds. Whether the run goes on, for the
// header and the buttons alike, is the server's word (run.status), or the count
// of tasks in progress without it (runs.ts); a run that is over and says how it
// ended shows that, its detail below. A live run with no task in progress and
// some waiting for their PR's checks says that instead, and takes the person
// to the first one (onShowTask). While no run goes, a line under the
// header counts the todo tasks a run would start from and names the ones with
// advice (nextRun.ts); it only informs.

// Its chunk loads at the first Start run (scripts/chunk-budget.mjs).
const RunReview = lazy(() => import("./RunReview"));

const END: Record<string, { key: MessageKey; fg: string }> = {
  finished: { key: "runfeed.end.finished", fg: "text-emerald-400" },
  stopped: { key: "runfeed.end.stopped", fg: "text-muted-fg" },
  stuck: { key: "runfeed.end.stuck", fg: "text-red-400" },
  failed: { key: "runfeed.end.failed", fg: "text-red-400" },
  died: { key: "runfeed.end.died", fg: "text-red-400" },
};

export function RunPanel({
  root,
  server,
  running,
  confirmRun = false,
  onConfirmHandled,
  project,
  onOpenTask,
  tasks,
  onBoardStale,
  onShowTask,
}: {
  root: string;
  server: string;
  running: boolean;
  confirmRun?: boolean;
  onConfirmHandled?: () => void;
  project?: ProjectRef; // whose dashboard API the feed and the header read
  onOpenTask?: (taskId: string) => void;
  tasks?: readonly Task[]; // the project's, for the line before a run
  onBoardStale?: () => void; // the run moved a task: read the tasks again now, not at the next poll
  onShowTask?: (taskId: string) => void; // show the task's card
}) {
  const t = useT();
  const lang = useLanguage();
  const [panel, dispatch] = useReducer(runReducer, undefined, () => initRunPanel(root, running));
  const [servers, onServer] = useReducer(serversReducer, initialServers);
  const local = hostOf(root) === "local";
  // The toast's code stays the Go side's, for Details; only its wording changes.
  const fail = (code: string | null | undefined, params: CodeParams, fallback: string) =>
    toasts.push({ ...codedToast("error", runCode(code, root), params, fallback), code: code || undefined });
  const failed = (e: unknown) => {
    const c = causeOf(e);
    // A refused run's commands (runTrust.ts) are for its question: a toast's
    // Details would show the whole list, with nothing escaped.
    fail(c?.code, c?.params ? { ...c.params, commands: undefined } : null, String((e as Error | null)?.message ?? e));
  };

  useEffect(() => {
    const off = Events.On("server", (ev: { data: ServerInfo }) => onServer(ev.data));
    ServersApi.List().then((list) => (list ?? []).forEach(onServer), () => {});
    return off;
  }, []);

  // The count of tasks in progress, so a run started elsewhere shows as running.
  useEffect(() => dispatch({ type: "dashboard", running }), [running]);

  useEffect(() => {
    const off = Events.On("run-output", (ev: { data: RunOutputEvent }) => dispatch({ type: "output", event: ev.data }));
    Projects.AttachRunOutput(root, 0).catch((e) => noRunYet(e) || failed(e));
    return off;
  }, [root]);

  // The latest: a start can run from a press made before the list was read.
  const serversNow = useRef(servers);
  serversNow.current = servers;

  // A start the server's absence refused says that first: the run did not start.
  const notStarted = (code: string | null | undefined, params: CodeParams, message = "") => {
    if (code !== "remote.offline") return false;
    const name = params?.server ?? server;
    const at = params?.since ?? "";
    const since = Number.isNaN(Date.parse(at)) ? at : fmt.time(at);
    toasts.push({ kind: "error", text: tr(since ? "perms.not_started_since" : "perms.not_started_offline", { server: name, since }), detail: message || undefined, code, params: params ?? undefined });
    return true;
  };

  const act = async (call: () => Promise<{ running: boolean; error?: string; errorCode?: string; params?: { [k: string]: string | undefined } | null }>, starting = false) => {
    const gate = guardRun(root, serversNow.current);
    if (!gate.ok) return void ((starting && notStarted(gate.code, gate.params)) || toasts.push(codedToast("warning", gate.code, gate.params, "")));
    try {
      const st = await call();
      if ((st.errorCode || st.error) && !(starting && notStarted(st.errorCode, st.params, st.error))) fail(st.errorCode, st.params, st.error ?? "");
      dispatch({ type: "dashboard", running: st.running });
    } catch (e) {
      const c = causeOf(e);
      if (!(starting && notStarted(c?.code, c?.params, String((e as Error | null)?.message ?? e)))) failed(e);
    }
  };

  const trust = useRunTrust(root);
  const startButton = useRef<HTMLButtonElement>(null); // the header's: focus returns to it
  const preRun = usePreRun(root, project ? projectBase(project) : undefined, { tasks: tasks?.filter((x) => x.status === "todo").length, back: () => startButton.current });
  const launch = async (options: RunOptions, answered = false) => {
    const go = answered || preRun.gate();
    if (go !== true && !(await go)) return { running: panel.running };
    // The server may have gone while the permissions were read or asked about.
    const still = guardRun(root, serversNow.current);
    if (!still.ok) {
      notStarted(still.code, still.params);
      return { running: panel.running };
    }
    const last = data.now?.run?.run_id;
    const st = await withRunTrust(() => startRun(root, options), { ask: trust.ask, trust: (hash) => Projects.TrustRunCommands(root, hash) });
    if (st.running && !st.error && !st.errorCode) dispatch({ type: "started", replaced: last });
    return st;
  };
  const starting = useRef(new Set<string>()); // the roots whose start has not ended, its question included
  const [pending, setPending] = useState(false); // from the press until the run answers
  const start = async (options: RunOptions = { small: false, stop_after_s: 0 }, answered = false) => {
    if (starting.current.has(root)) return;
    starting.current.add(root);
    setPending(true);
    await act(() => launch(options, answered), true).finally(() => {
      starting.current.delete(root);
      setPending(false);
    });
    await Projects.AttachRunOutput(root, 0).catch(() => {});
  };
  const stop = () => {
    dispatch({ type: "stop" });
    return act(() => Projects.StopRun(root, false));
  };
  const stopNow = () => act(() => Projects.StopRun(root, true));

  const [asking, setAsking] = useState(confirmRun);
  useEffect(() => {
    if (confirmRun) setAsking(true);
  }, [confirmRun]);
  const startRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (asking) startRef.current?.focus({ preventScroll: true });
  }, [asking]);
  // With something to ask about permissions, their card takes the confirmation's
  // place: one press, not two. Cancel there cancels the run.
  useEffect(() => {
    if (!asking) return;
    let live = true;
    void preRun.look().then(async (what) => {
      if (!live || !what) return;
      live = false;
      setAsking(false);
      const go = await preRun.ask(what);
      onConfirmHandled?.();
      if (go) void start(undefined, true);
    });
    return () => {
      live = false;
    };
  }, [asking, root, !!project]); // eslint-disable-line react-hooks/exhaustive-deps
  const answer = (go: boolean) => {
    setAsking(false);
    onConfirmHandled?.();
    if (go) void start();
  };

  const [showLog, setShowLog] = useState(false);
  // The count too: a change in it is read at once, whatever the server last said.
  const data = useRunData(project, running || panel.running);
  // The log is re-read only when its bytes (or the language of the gap marker) change.
  const text = useMemo(() => viewText(panel, (bytes) => t("remote.run.output.skipped", { bytes: String(bytes) })), [panel.view, lang]); // eslint-disable-line react-hooks/exhaustive-deps
  const lines = useMemo(() => parseLog(text), [text]);
  const run = data.now?.run ?? null;
  useEffect(() => dispatch({ type: "server", runId: run?.run_id, live: run?.status ? run.status === "live" : null }), [run?.run_id, run?.status]);
  const events = useMemo(() => runEvents(data.events, run), [data.events, run?.run_id, run?.started_at]); // eslint-disable-line react-hooks/exhaustive-deps
  // The tasks are polled more slowly than the run: one read for each move it shows.
  const mark = useMemo(() => boardMark(events), [events]);
  const seen = useRef("");
  useEffect(() => {
    if (!mark || mark === seen.current) return;
    seen.current = mark;
    onBoardStale?.();
  }, [mark]); // eslint-disable-line react-hooks/exhaustive-deps
  const startedAt = run?.started_at ? Date.parse(run.started_at) : undefined;
  const offset = useMemo(() => {
    const walls = lines.flatMap((l) => (l.kind === "slog" ? [l.wall] : []));
    return hostOffset(walls, startedAt, Date.now(), macOffset(startedAt));
  }, [lines, startedAt]);
  const rows = useMemo(() => buildFeed({ events, lines, offsetMin: offset }), [events, lines, offset, lang]); // eslint-disable-line react-hooks/exhaustive-deps
  const live = panel.running;
  const summary = summarize(data.now, data.estimate, events, live);
  const next = !live && tasks ? nextRun(tasks) : null;
  const waiting = live && !panel.stopping && !tasks?.some((x) => x.status === "in-progress") ? (tasks?.filter(awaitingCI) ?? []) : [];
  // A run row read before this panel started a run says nothing of the new one.
  const said = run && run.run_id !== panel.replaced ? run : null;
  const reason = live ? undefined : said?.end_reason;
  const end = reason ? own(END, reason) : undefined;
  const whereIs = (at: string) => (hostOf(at) === "local" ? t("runfeed.where_local") : t("runfeed.where", { server: hostLabel(hostOf(at), servers.servers) }));
  const startedTime = summary.startedAt ? fmt.time(summary.startedAt) : "";
  const title = startedTime ? t("runfeed.title_started", { time: startedTime }) : t("remote.run.title");
  const tip = [summary.runId && t("runfeed.title_tip", { run: summary.runId }), summary.startedAt && fmt.dateTime(summary.startedAt), !local && server].filter(Boolean).join(" · ");

  // The root whose sheet is open. With no project there is nothing to read,
  // and Start run starts.
  const [reviewing, setReviewing] = useState("");
  const on = { start: () => (project ? setReviewing(root) : void start()), stop, stopNow };
  const label = { start: "remote.run.start", stop: "remote.run.stop", stopNow: "remote.run.stop_now" } as const;
  const btn = "shrink-0 whitespace-nowrap rounded border border-line-strong px-2 py-0.5 hover:bg-white/8";
  return (
    <section aria-label={t("remote.run.title")} className="@container shrink-0 border-b border-line px-5 py-2 text-xs @max-[380px]:[&>*]:-mx-3">
      {/* One line at any width. Narrow, where it runs and the words "started at" go; the time and the buttons are never cut. */}
      <div className="flex items-center gap-2">
        <h3 aria-label={title} className="flex min-w-0 font-medium" title={tip || title}>
          <span className={`truncate ${startedTime ? "@max-[600px]:hidden" : ""}`}>{title}</span>
          {startedTime && (
            <span className="hidden min-w-0 @max-[600px]:flex">
              <span className="truncate">{t("remote.run.title")}</span>
              <span className="shrink-0 whitespace-pre"> · {startedTime}</span>
            </span>
          )}
        </h3>
        <span title={whereIs(root)} className="min-w-0 shrink-[3] truncate text-muted-fg @max-[600px]:hidden">{whereIs(root)}</span>
        {waiting.length === 0 && (
          <span className={"shrink-0 whitespace-nowrap @max-[340px]:sr-only " + (end?.fg ?? (live && !panel.stopping ? STATE["in-progress"].text : "text-muted-fg"))}>
            {t(end?.key ?? (!live ? "remote.run.state.stopped" : panel.stopping ? "remote.run.stopping" : "remote.run.state.running"))}
          </span>
        )}
        <span className="ml-auto flex shrink-0 gap-1">
          <button
            type="button"
            title={t(showLog ? "runfeed.hide_log" : "runfeed.view_log")}
            aria-expanded={showLog}
            onClick={() => setShowLog((v) => !v)}
            className="flex shrink-0 items-center gap-1 whitespace-nowrap rounded px-2 py-0.5 text-muted-fg hover:bg-white/8 hover:text-fg"
          >
            <ScrollText className="size-3.5" strokeWidth={1.75} aria-hidden />
            <span className="@max-[560px]:sr-only">{t(showLog ? "runfeed.hide_log" : "runfeed.view_log")}</span>
          </button>
          {buttons(panel).map((b) => (
            <button key={b} ref={b === "start" ? startButton : undefined} type="button" aria-disabled={(b === "start" && pending) || undefined} className={`${btn} aria-disabled:opacity-50`} onClick={() => (b === "start" && pending ? undefined : void on[b]())}>
              {t(label[b])}
            </button>
          ))}
        </span>
      </div>
      {end && said?.end_detail && (
        <p data-testid="run-end-detail" className="mt-1 truncate font-mono text-3xs text-muted-fg" title={said.end_detail}>
          {said.end_detail}
        </p>
      )}
      {/* A line of its own: the header has no room for it in a narrow pane. */}
      {waiting.length > 0 && (
        <button type="button" onClick={() => onShowTask?.(waiting[0].id)} className="mt-1 flex cursor-pointer items-center gap-1.5 text-sky-300 underline underline-offset-2 hover:text-sky-200">
          <Hourglass className="size-3" strokeWidth={1.75} aria-hidden />
          {t("tasks.run.waiting_ci", { count: waiting.length })}
        </button>
      )}
      {next && <Next next={next} onOpenTask={onOpenTask} />}
      {project && reviewing === root && !live && (
        <Suspense fallback={<></>}>
          <RunReview
            base={projectBase(project)}
            onStart={(options) => {
              setReviewing("");
              void start(options);
            }}
            onCancel={() => setReviewing("")}
            asked={preRun.asked}
            onPermissions={() => {
              setReviewing("");
              preRun.show();
            }}
          />
        </Suspense>
      )}
      {asking && (
        <div
          role="alertdialog"
          aria-labelledby="run-confirm-title"
          aria-describedby="run-confirm-body"
          onKeyDown={(e) => e.key === "Escape" && answer(false)}
          className="mt-2 flex flex-wrap items-center gap-2 rounded border border-accent/60 bg-accent/10 px-3 py-2"
        >
          <span id="run-confirm-title" className="font-medium">
            {t("show.run.confirm_title")}
          </span>
          <span id="run-confirm-body" className="text-muted-fg">
            {t("show.run.confirm_body")}
          </span>
          {preRun.left.length > 0 && (
            <span className="basis-full text-muted-fg">
              {preRun.left.map((a) => (
                <span key={a.agent} className="block">
                  {t("perms.run.left_waits", { count: a.blocked_tasks.length, agent: visible(a.agent) })}
                </span>
              ))}
              <button type="button" onClick={preRun.show} className="cursor-pointer text-sky-300 underline underline-offset-2 hover:text-sky-200">
                {t("perms.optional.title")}
              </button>
            </span>
          )}
          <span className="ml-auto flex gap-1">
            <button ref={startRef} type="button" className={`${btn} border-accent`} onClick={() => answer(true)}>
              {t("show.run.confirm_start")}
            </button>
            <button type="button" className={btn} onClick={() => answer(false)}>
              {t("show.run.confirm_cancel")}
            </button>
          </span>
        </div>
      )}
      {pending && !live && (
        <p role="status" className="mt-1 text-muted-fg">
          {t("perms.starting")}
        </p>
      )}
      {preRun.card}
      {trust.question && <RunTrustPrompt question={trust.question} where={whereIs(trust.question.folder)} onAnswer={trust.answer} />}
      {data.now && <Summary s={summary} />}
      <RunFeed rows={rows} onOpenTask={onOpenTask} logShown={showLog} onHideLog={() => setShowLog(false)} />
      {showLog && (
        <pre role="log" className="mt-1.5 max-h-[min(12rem,15vh)] overflow-auto whitespace-pre-wrap rounded border border-line bg-sidebar p-1.5 font-mono text-2xs">
          {text || t("remote.run.output.empty")}
        </pre>
      )}
    </section>
  );
}

const MAX_REVIEW = 5;

// The todo tasks, how many are small, and the advised ones, each a chip that
// opens it, as the feed's are.
function Next({ next, onOpenTask }: { next: NextRun; onOpenTask?: (taskId: string) => void }) {
  const t = useT();
  const more = next.review.length - MAX_REVIEW;
  return (
    <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-2xs tabular-nums text-muted-fg">
      <span>{t("runfeed.next.todo", { count: next.todo, small: next.small })}</span>
      {next.review.length > 0 && (
        <span className="flex flex-wrap items-center gap-1.5">
          <span>{t("runfeed.next.review")}</span>
          {next.review.slice(0, MAX_REVIEW).map((task) => {
            const why = adviceLines(task);
            return (
              <button
                key={task.id}
                type="button"
                disabled={!onOpenTask}
                onClick={() => onOpenTask?.(task.id)}
                title={[t("runfeed.open_task", { task: task.id }), ...why].join("\n")}
                className="rounded border border-line-strong bg-card px-1 font-mono text-3xs leading-4 text-fg/90 enabled:hover:border-accent/60 enabled:hover:text-fg"
              >
                {task.id}
                <span className="sr-only">{why.join(" ")}</span>
              </button>
            );
          })}
          {more > 0 && <span>+{more}</span>}
        </span>
      )}
    </div>
  );
}

// The header's second line: tasks done as a bar, spent against the estimate,
// the estimate's time left, the tasks a provider's budget holds.
function Summary({ s }: { s: RunSummary }) {
  const t = useT();
  const progress = t("runfeed.progress", { done: s.done, total: s.total });
  const left = s.remainingS !== undefined ? fmt.duration(s.remainingS * 1000) : undefined;
  return (
    <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-2xs tabular-nums text-muted-fg">
      {s.total > 0 && (
        <span className="flex items-center gap-1.5">
          <span role="progressbar" aria-label={progress} aria-valuemin={0} aria-valuemax={s.total} aria-valuenow={s.done} className="h-1.5 w-24 overflow-hidden rounded-full bg-muted @max-[380px]:hidden">
            <span className="block h-full bg-emerald-500" style={{ width: `${(s.done / s.total) * 100}%` }} />
          </span>
          <span>{progress}</span>
        </span>
      )}
      <span>
        {s.estimateUSD !== undefined
          ? t("runfeed.spent_of", { spent: fmt.usd(s.spentUSD), estimate: fmt.usd(s.estimateUSD) })
          : t("runfeed.spent", { spent: fmt.usd(s.spentUSD) })}
      </span>
      {s.unpriced > 0 && <span>{t("runfeed.unpriced", { count: s.unpriced })}</span>}
      {s.incomplete && <span>{t("runfeed.incomplete")}</span>}
      {left && <span>{t("runfeed.left", { time: left })}</span>}
      {s.waitingBudget > 0 && <span className="text-yellow-400">{t("runfeed.budget_waiting", { count: s.waitingBudget })}</span>}
    </div>
  );
}
