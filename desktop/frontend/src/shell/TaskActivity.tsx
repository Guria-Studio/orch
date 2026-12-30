import { useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, LoaderCircle, MessageSquare, Play, Wrench } from "lucide-react";
import { ago, projectBase, type ProjectRef, type ProjectTasks, type Task, type TaskComment } from "../api";
import { fmt, hasKey, t as tr, useT } from "../i18n";
import type { Severity } from "../runFeed";
import { NOTE_KINDS, taskComments } from "../taskOverview";
import { taskBase } from "../taskApi";
import { STATE } from "../stateColors";

// A task's activity as the dashboard's task page draws it: orch's events and
// the task's comments as one timeline, and the latest attempt's own log. The
// task page shows it full size; the right panel's Activity tab, compact. With
// no task, the panel shows the project's latest events (ProjectActivity).

type Event = { ts: string; task_id?: string; event_type: string; backend: string; raw?: { extra?: Record<string, unknown> } };
type Step = { kind: "start" | "text" | "tool" | "error" | "end"; tool?: string; detail?: string };

// Events, oldest first: a task's (taskId) or the project's (""). Re-read every
// `every` ms while live, and whenever stamp changes. They are the last `limit`
// events of that task, or of the project.
export function useEvents(project: ProjectRef, taskId: string, live: boolean, stamp: string, limit = 200, every = 5_000): Event[] {
  const base = projectBase(project); // /r/<sid>/p/<id> for a project on a server
  const [events, setEvents] = useState<Event[]>([]);
  useEffect(() => {
    let cancelled = false;
    let timer: number | undefined;
    const read = async () => {
      try {
        const q = taskId ? `task_id=${encodeURIComponent(taskId)}&` : "";
        const res = await fetch(`${base}/api/events?${q}limit=${limit}`);
        const body = res.ok ? ((await res.json()) as { events?: Event[] }) : null;
        if (!cancelled && body) setEvents([...(body.events ?? [])].sort((a, b) => Date.parse(a.ts) - Date.parse(b.ts)));
      } catch {
        // the timeline keeps what it had
      }
      if (live && !cancelled) timer = window.setTimeout(read, every);
    };
    void read();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [base, taskId, live, stamp, limit, every]);
  return events;
}

// The current attempt's steps off the agent's log, followed while live.
function useAgentLog(project: ProjectRef, taskId: string, live: boolean): { steps: Step[]; exists: boolean; loaded: boolean } {
  const url = taskBase(project, taskId);
  const [state, setState] = useState({ steps: [] as Step[], exists: false, loaded: false });
  useEffect(() => {
    let offset: number | null = null;
    let cancelled = false;
    let timer: number | undefined;
    const read = async () => {
      try {
        const res = await fetch(`${url}/activity${offset === null ? "" : `?offset=${offset}`}`);
        const data = (await res.json()) as { offset: number; steps: Step[]; exists: boolean };
        if (cancelled) return;
        const restarted = offset === null || data.offset < offset;
        offset = data.offset;
        setState((prev) => {
          const all = [...(restarted ? [] : prev.steps), ...(data.steps ?? [])];
          const start = all.map((s) => s.kind).lastIndexOf("start");
          return { steps: (start >= 0 ? all.slice(start) : all).slice(-200), exists: data.exists, loaded: true };
        });
      } catch {
        if (!cancelled) setState((prev) => ({ ...prev, loaded: true }));
      }
      if (live && !cancelled) timer = window.setTimeout(read, 2_000);
    };
    void read();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [url, live]);
  return state;
}

// What each event says, in words (web's task.ev.* strings): tasks.ev.<type>;
// a type orch adds later shows as its words.
const verbOf = (type: string): string | undefined => {
  const key = `tasks.ev.${type}`;
  return hasKey(key) ? tr(key) : undefined;
};
const GOOD = new Set(["success", "pr_merged", "pr_auto_merged", "ci_success", "verify_passed", "queue_merged", "issue_closed"]);
const BAD = new Set(["fail", "timeout"]);
const WARN = new Set(["verify_failed", "block", "ci_blocked", "ci_failure_retry", "ci_conflict_retry", "budget_pause", "agent_stalled", "agent_looping", "model_mismatch", "files_overlap", "branch_conflict", "semantic_collision", "queue_ejected", "issue_close_failed"]);

// An event with no words above has the run panel's feed's, and its weight
// (runFeed.ts, which has every event orch writes): a run's end, a budget wait
// that is over. It loads when one shows, so it stays out of the main entry.
type Feed = typeof import("../runFeed");
let feed: Feed | null = null;
const FEED_DOT: Record<Severity, string> = { ok: "bg-emerald-500", info: "bg-sky-500", warn: "bg-yellow-500", err: "bg-red-500", muted: "bg-muted-fg" };

function useEventItems(events: Event[]): Item[] {
  const [, setLoaded] = useState(false);
  const missing = events.some((e) => !verbOf(e.event_type));
  useEffect(() => {
    if (!missing) return;
    import("../runFeed").then(
      (m) => {
        feed = m;
        setLoaded(true);
      },
      () => {}, // the type's own words stay
    );
  }, [missing]);
  return events.map(eventItem);
}

type Item = { at: string; who: string; verb: string; body?: string; dot: string; muted: boolean; operator: boolean; comment: boolean };

function eventItem(e: Event): Item {
  const extra = e.raw?.extra ?? {};
  const str = (v: unknown) => (typeof v === "string" && v.trim() ? v : undefined);
  // A repeated call that may be ordinary work has its own words and is no warning.
  const t = e.event_type === "agent_looping" && extra.vague === true ? "agent_looping_vague" : e.event_type;
  const who = ["success", "fail", "timeout"].includes(t)
    ? e.backend || tr("tasks.who.agent")
    : t.startsWith("verify_")
      ? "verify"
      : t.startsWith("ci_") || t.startsWith("pr_")
        ? "CI"
        : ["operator_stop", "operator_sent_back", "task_edited", "task_added"].includes(t)
          ? tr("tasks.who.operator")
          : "orch";
  const said = verbOf(t) ? undefined : feed?.buildFeed({ events: [e], lines: [], offsetMin: 0 })[0];
  if (feed && said && "key" in said.text) {
    // A whole sentence, so nobody is named before it.
    return { at: e.ts, who: "", verb: feed.rowText(said), body: said.detail, dot: FEED_DOT[said.severity], muted: true, operator: false, comment: false };
  }
  const verb =
    t === "dispatch"
      ? tr("tasks.ev.dispatch", { attempt: String(extra.attempt ?? ""), model: String(extra.cli_model ?? e.backend ?? "") })
      : (verbOf(t) ?? t.replace(/_/g, " "));
  return {
    at: e.ts,
    who,
    verb,
    body: str(extra.reason) ?? str(extra.error) ?? str(extra.detail) ?? str(extra.note),
    dot: t === "dispatch" ? "bg-muted-fg" : GOOD.has(t) ? "bg-emerald-500" : BAD.has(t) ? "bg-red-500" : WARN.has(t) ? "bg-yellow-500" : "bg-sky-500",
    muted: who === "orch",
    operator: false,
    comment: false,
  };
}

function commentItem(c: TaskComment): Item {
  const operator = NOTE_KINDS.has(c.kind ?? "");
  const who = c.author || "—";
  return {
    at: c.at ?? "",
    who,
    verb: operator ? tr("tasks.ev.note") : tr("tasks.ev.commented"),
    body: c.body,
    dot: operator ? "bg-accent" : who === "orch" ? "bg-muted-fg" : "bg-sky-500",
    muted: who === "orch",
    operator,
    comment: true,
  };
}

const pill = (on: boolean, compact: boolean) =>
  `${compact ? "h-6 px-2 text-2xs" : "h-[26px] px-2.5 text-xs"} rounded-md border ${on ? "border-line-strong bg-muted text-fg" : "border-transparent text-muted-fg hover:text-fg"}`;

// The task's history as one timeline: orch's events interleaved with the
// comments by time; the Agent tab is the latest attempt's own log. Compact is
// the right panel's size: no heading (the panel's tab names it), smaller type.
export function TaskActivity({ project, task, compact = false }: { project: ProjectRef; task: Task; compact?: boolean }) {
  const t = useT();
  const [tab, setTab] = useState<"all" | "comments" | "agent">("all"); // callers key it by task id
  const live = task.status === "in-progress";
  const events = useEventItems(useEvents(project, task.id, live, task.last_updated));
  const cs = taskComments(task);
  // orch's own comments restate an event the timeline already shows.
  const timeline = [...events, ...cs.filter((c) => events.length === 0 || c.author !== "orch").map(commentItem)].sort(
    (a, b) => (Date.parse(a.at) || Infinity) - (Date.parse(b.at) || Infinity),
  );
  const shown = tab === "comments" ? cs.filter((c) => c.author !== "orch").map(commentItem) : timeline;
  return (
    <section className={compact ? "space-y-3 text-xs" : "space-y-3.5"}>
      <div className={`flex flex-wrap items-center border-b border-line ${compact ? "gap-1.5 pb-2" : "gap-2.5 pb-2.5"}`}>
        {!compact && <h2 className="text-sm font-semibold">{t("tasks.activity.title")}</h2>}
        <div role="tablist" className="flex gap-0.5">
          {(["all", "comments", "agent"] as const).map((x) => (
            <button key={x} type="button" role="tab" aria-selected={tab === x} onClick={() => setTab(x)} className={pill(tab === x, compact)}>
              {t(x === "all" ? "tasks.activity.all" : x === "comments" ? "tasks.activity.comments" : "tasks.activity.agent")}
            </button>
          ))}
        </div>
        {live && (
          <span className={`ml-auto inline-flex items-center gap-1.5 text-xs ${STATE["in-progress"].text}`}>
            <span className={`size-1.5 animate-pulse rounded-full ${STATE["in-progress"].dot}`} /> {t("tasks.activity.live")}
          </span>
        )}
      </div>
      {tab === "agent" ? (
        <AgentLog project={project} task={task} live={live} compact={compact} />
      ) : shown.length > 0 ? (
        <Timeline items={shown} compact={compact} />
      ) : (
        <p className="text-muted-fg">{t(tab === "comments" ? "tasks.activity.no_comments" : "tasks.activity.nothing")}</p>
      )}
      {tab === "all" && (
        <button type="button" onClick={() => setTab("agent")} className={`rounded-md border border-line-strong text-fg/90 hover:bg-muted ${compact ? "h-6 px-2 text-2xs" : "h-7 px-2.5 text-xs"}`}>
          {t("tasks.activity.full_log")}
        </button>
      )}
    </section>
  );
}

function Timeline({ items, compact }: { items: Item[]; compact: boolean }) {
  const t = useT();
  return (
    <ol className="flex flex-col">
      {items.map((x, i) => (
        <li key={`${x.at}-${i}`} className={`grid gap-x-2 ${compact ? "grid-cols-[12px_minmax(0,1fr)] pb-2.5" : "grid-cols-[24px_minmax(0,1fr)] gap-x-3 pb-3.5"}`}>
          <span className="flex justify-center pt-1">
            <span className={`size-2 rounded-full ${x.dot}`} />
          </span>
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-baseline gap-x-1.5">
              {x.who && <span className={`font-medium ${x.muted ? "text-muted-fg" : ""}`}>{x.who}</span>}
              <span className="text-muted-fg">{x.verb}</span>
              {x.operator && <span className="rounded border border-line-strong px-1 text-[10px] text-muted-fg">{t("tasks.activity.operator_note")}</span>}
              {x.at && (
                <time dateTime={x.at} title={fmt.dateTime(x.at)} className="text-xs text-muted-fg">
                  · {ago(x.at)}
                </time>
              )}
            </div>
            {x.body && (
              <p
                className={`break-words whitespace-pre-wrap ${compact ? "leading-4" : "leading-5"} ${
                  x.comment && !x.muted ? "rounded-lg border border-line-strong bg-card px-2.5 py-2 text-fg/90" : "rounded-md border border-line bg-sidebar px-2.5 py-1.5 font-mono text-xs text-muted-fg"
                }`}
              >
                {x.body}
              </p>
            )}
          </div>
        </li>
      ))}
    </ol>
  );
}

// What the agent is doing, step by step, as its console shows it.
function AgentLog({ project, task, live, compact }: { project: ProjectRef; task: Task; live: boolean; compact: boolean }) {
  const t = useT();
  const { steps, exists, loaded } = useAgentLog(project, task.id, live);
  const box = `rounded-md border border-line bg-sidebar font-mono ${compact ? "p-2 text-2xs" : "p-2.5 text-xs"}`;
  if (!loaded) return <div className={`${box} text-muted-fg`}>{t("tasks.log.reading")}</div>;
  if (!exists || steps.length === 0) return <div className={`${box} text-muted-fg`}>{t(live ? "tasks.log.waiting" : "tasks.log.none")}</div>;
  return (
    <ol className={`${box} space-y-1 ${compact ? "" : "max-h-[60vh] overflow-y-auto"}`}>
      {steps.map((s, i) => (
        <li key={i} className={`flex items-baseline gap-2 ${s.kind === "error" ? "text-red-400" : s.kind === "end" ? "text-emerald-400" : s.kind === "start" ? "text-muted-fg" : ""}`}>
          {s.kind === "tool" ? (
            <>
              <Wrench className="size-3 shrink-0 translate-y-0.5 text-sky-400" />
              <span className="shrink-0 font-medium">{s.tool}</span>
              <span className="min-w-0 break-all whitespace-pre-wrap text-muted-fg">{s.detail}</span>
            </>
          ) : s.kind === "text" ? (
            <>
              <MessageSquare className="size-3 shrink-0 translate-y-0.5 text-muted-fg" />
              <span className="min-w-0 font-sans break-words whitespace-pre-wrap text-fg/90">{s.detail}</span>
            </>
          ) : s.kind === "error" ? (
            <>
              <AlertTriangle className="size-3 shrink-0 translate-y-0.5" />
              <span className="min-w-0 break-all whitespace-pre-wrap">{s.detail}</span>
            </>
          ) : s.kind === "start" ? (
            <>
              <Play className="size-3 shrink-0 translate-y-0.5" /> {t("tasks.log.started")}
            </>
          ) : (
            <>
              <CheckCircle2 className="size-3 shrink-0 translate-y-0.5" /> {t("tasks.log.done")}
            </>
          )}
        </li>
      ))}
      {live && (
        <li className="flex items-center gap-2 text-muted-fg">
          <LoaderCircle className="size-3 animate-spin" /> {t("tasks.log.working")}
        </li>
      )}
    </ol>
  );
}

// The project's latest events, newest first, for the panel with no task
// selected: each names its task, which opens on a click. Read every 10 s
// while shown (the task list's own pace); SSE replaces both later.
export function ProjectActivity({ project, onOpenTask }: { project: ProjectTasks; onOpenTask: (id: string) => void }) {
  const t = useT();
  const events = useEvents(project, "", true, "", 30, 10_000);
  const items = useEventItems(events);
  const titles = new Map(project.tasks.map((x) => [x.id, x.title]));
  const latest = events.map((e, i) => ({ e, x: items[i] })).reverse();
  return (
    <div className="flex flex-col gap-2 px-3 py-3 text-xs">
      <h2 className="font-medium text-muted-fg">{t("shell.activity.latest", { name: project.project_name || project.project_id })}</h2>
      <p className="text-muted-fg/80">{t("shell.activity.hint")}</p>
      {latest.length === 0 ? (
        <p className="py-4 text-center text-muted-fg">{t("shell.activity.none")}</p>
      ) : (
        <ol className="flex flex-col">
          {latest.map(({ e, x }, i) => {
            const id = e.task_id ?? "";
            return (
              <li key={`${e.ts}-${i}`}>
                <button
                  type="button"
                  disabled={!id || !titles.has(id)}
                  onClick={() => onOpenTask(id)}
                  title={[titles.get(id), x.body].filter(Boolean).join("\n")}
                  className="flex min-h-7 w-full items-center gap-2 rounded-md px-1.5 py-1 text-left enabled:hover:bg-white/5"
                >
                  <span className={`size-1.5 shrink-0 rounded-full ${x.dot}`} />
                  {id && <span className="shrink-0 font-mono text-2xs text-muted-fg">{id}</span>}
                  <span className="min-w-0 flex-1 truncate">
                    {x.who && <span className={x.muted ? "text-muted-fg" : ""}>{x.who} </span>}
                    <span className="text-muted-fg">{x.verb}</span>
                  </span>
                  <time dateTime={e.ts} title={fmt.dateTime(e.ts)} className="shrink-0 text-2xs tabular-nums text-muted-fg">
                    {ago(e.ts)}
                  </time>
                </button>
              </li>
            );
          })}
        </ol>
      )}
    </div>
  );
}
