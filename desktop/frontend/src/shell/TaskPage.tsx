import { useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, ChevronDown, ChevronUp, FileText, GitMerge, GitPullRequest, LoaderCircle, MessageSquare, Play, Wrench } from "lucide-react";
import { ago, type ProjectTasks, type Task, type TaskComment } from "../api";
import { StatusDot } from "./bits";
import { Markdown } from "./Code";

// A task as the dashboard's task page draws it (web/src/pages/TaskPage.tsx):
// the brief in the middle with its activity and the operator's controls; the
// properties go to the right panel (TaskProperties). Same endpoints, served
// in-process under /p/<project>/.

const base = (projectId: string, taskId: string) => `/p/${encodeURIComponent(projectId)}/api/task/${encodeURIComponent(taskId)}`;

// A write the dashboard takes from its local operator; a refusal throws the
// server's detail.
async function post<T>(url: string, body: unknown): Promise<T> {
  const res = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  const text = await res.text();
  let data: unknown = text;
  try {
    data = JSON.parse(text);
  } catch {
    // not JSON: the text is the message
  }
  if (!res.ok) throw new Error((data as { detail?: string })?.detail || text || `failed (${res.status})`);
  return data as T;
}
const message = (r: unknown, fallback: string) => (r as { message?: string })?.message || fallback;
const errorText = (err: unknown) => String((err as Error)?.message ?? err);

type Event = { ts: string; event_type: string; backend: string; raw?: { extra?: Record<string, unknown> } };
type Step = { kind: "start" | "text" | "tool" | "error" | "end"; tool?: string; detail?: string };

// The task's events, oldest first; re-read every few seconds while it runs.
function useEvents(projectId: string, taskId: string, live: boolean, stamp: string): Event[] {
  const [events, setEvents] = useState<Event[]>([]);
  useEffect(() => {
    let cancelled = false;
    let timer: number | undefined;
    const read = async () => {
      try {
        const res = await fetch(`/p/${encodeURIComponent(projectId)}/api/events?task_id=${encodeURIComponent(taskId)}&limit=200`);
        const body = res.ok ? ((await res.json()) as { events?: Event[] }) : null;
        if (!cancelled && body) setEvents([...(body.events ?? [])].sort((a, b) => Date.parse(a.ts) - Date.parse(b.ts)));
      } catch {
        // the timeline keeps what it had
      }
      if (live && !cancelled) timer = window.setTimeout(read, 5_000);
    };
    void read();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [projectId, taskId, live, stamp]);
  return events;
}

// The current attempt's steps off the agent's log, followed while live.
function useAgentLog(projectId: string, taskId: string, live: boolean): { steps: Step[]; exists: boolean; loaded: boolean } {
  const [state, setState] = useState({ steps: [] as Step[], exists: false, loaded: false });
  useEffect(() => {
    let offset: number | null = null;
    let cancelled = false;
    let timer: number | undefined;
    const read = async () => {
      try {
        const res = await fetch(`${base(projectId, taskId)}/activity${offset === null ? "" : `?offset=${offset}`}`);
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
  }, [projectId, taskId, live]);
  return state;
}

// What each event says, in words (web's task.ev.* strings).
const VERB: Record<string, string> = {
  dispatch: "dispatched attempt {attempt} to {model}",
  success: "finished",
  fail: "failed",
  timeout: "timed out",
  block: "blocked the task",
  retry: "queued a retry",
  verify_failed: "failed",
  verify_passed: "passed",
  files_overlap: "flags files this task shares with a running one",
  branch_conflict: "flags that this PR conflicts with another open one",
  semantic_collision: "flags a semantic collision",
  queue_enqueued: "put the green PR in the merge queue",
  queue_merged: "merged the PR from the merge queue",
  queue_ejected: "took the PR out of the merge queue",
  agent_stalled: "says the agent looks stuck: its log went silent",
  agent_looping: "says the agent looks stuck: it repeats the same call",
  model_mismatch: "ran something other than its route asked for",
  agent_waiting: "says the agent is silent but working",
  agent_resumed: "says the agent is writing again",
  operator_stop: "stopped the attempt",
  pr_created: "opened the pull request",
  ci_success: "passed",
  ci_failure_retry: "failed; sent it back to the agent",
  ci_conflict_retry: "conflicted with the base; brought it up to date",
  ci_blocked: "failed too often; blocked it",
  pr_merged: "merged the pull request",
  pr_auto_merged: "merged the pull request",
  budget_pause: "paused it for the budget",
  task_added: "added the task",
  task_edited: "edited the task",
  salvage_accepted: "accepted the earlier attempt's work",
  issue_closed: "closed the GitHub issue",
  issue_close_failed: "could not close the GitHub issue",
  knowledge_used: "put project lessons in its prompt",
  provider_skip: "is waiting: its provider is turned off",
};
const GOOD = new Set(["success", "pr_merged", "pr_auto_merged", "ci_success", "verify_passed", "queue_merged", "issue_closed"]);
const BAD = new Set(["fail", "timeout"]);
const WARN = new Set(["verify_failed", "block", "ci_blocked", "ci_failure_retry", "ci_conflict_retry", "budget_pause", "agent_stalled", "agent_looping", "model_mismatch", "files_overlap", "branch_conflict", "semantic_collision", "queue_ejected", "issue_close_failed"]);
const NOTE_KINDS = new Set(["operator_note", "operator_answer"]);

type Item = { at: string; who: string; verb: string; body?: string; dot: string; muted: boolean; operator: boolean; comment: boolean };

function eventItem(e: Event): Item {
  const extra = e.raw?.extra ?? {};
  const str = (v: unknown) => (typeof v === "string" && v.trim() ? v : undefined);
  const t = e.event_type;
  const who = ["success", "fail", "timeout"].includes(t)
    ? e.backend || "agent"
    : t.startsWith("verify_")
      ? "verify"
      : t.startsWith("ci_") || t.startsWith("pr_")
        ? "CI"
        : ["operator_stop", "task_edited", "task_added"].includes(t)
          ? "operator"
          : "orch";
  const verb = (VERB[t] ?? t.replace(/_/g, " ")).replace("{attempt}", String(extra.attempt ?? "")).replace("{model}", String(extra.cli_model ?? e.backend ?? ""));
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
    verb: operator ? "left a note" : "commented",
    body: c.body,
    dot: operator ? "bg-accent" : who === "orch" ? "bg-muted-fg" : "bg-sky-500",
    muted: who === "orch",
    operator,
    comment: true,
  };
}

const comments = (task: Task) => (task.comments ?? []).filter((c) => typeof c.body === "string" && c.body.trim() !== "");

// Why a blocked task is blocked: the latest comment that is not an operator's note.
function blockReason(task: Task): string | undefined {
  if (task.status !== "blocked") return undefined;
  return comments(task)
    .filter((c) => !NOTE_KINDS.has(c.kind ?? ""))
    .at(-1)?.body;
}

const pill = (on: boolean) => `h-[26px] rounded-md border px-2.5 text-xs ${on ? "border-line-strong bg-muted text-fg" : "border-transparent text-muted-fg hover:text-fg"}`;

export function TaskPage({ project, task, onOpenTask, onChanged }: { project: ProjectTasks; task: Task; onOpenTask: (id: string) => void; onChanged: () => void }) {
  const [copied, setCopied] = useState(false);
  const live = task.status === "in-progress";
  const events = useEvents(project.project_id, task.id, live, task.last_updated);
  const all = project.tasks;
  const index = all.findIndex((x) => x.id === task.id);
  const prev = index > 0 ? all[index - 1] : undefined;
  const next = index >= 0 && index < all.length - 1 ? all[index + 1] : undefined;
  const reason = blockReason(task);
  const arrow = "flex size-7 items-center justify-center rounded-md border border-line-strong bg-card text-fg/80 hover:text-fg disabled:opacity-40";

  const copyId = async () => {
    try {
      await navigator.clipboard.writeText(task.id);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // the id is on screen to copy by hand
    }
  };

  return (
    <div className="flex h-full flex-col text-[13px]">
      <div className="flex shrink-0 items-center gap-1.5 border-b border-line px-4 py-2">
        <span className="text-xs text-muted-fg">{project.project_name || project.project_id}</span>
        <span className="text-xs text-muted-fg">›</span>
        <span className="font-mono text-xs text-muted-fg select-text">{task.id}</span>
        <div className="ml-auto flex items-center gap-1.5">
          {index >= 0 && (
            <span className="text-xs tabular-nums text-muted-fg">
              {index + 1} of {all.length}
            </span>
          )}
          <button type="button" aria-label="Previous task" disabled={!prev} onClick={() => prev && onOpenTask(prev.id)} className={arrow}>
            <ChevronUp className="size-3.5" />
          </button>
          <button type="button" aria-label="Next task" disabled={!next} onClick={() => next && onOpenTask(next.id)} className={arrow}>
            <ChevronDown className="size-3.5" />
          </button>
          <button type="button" onClick={() => void copyId()} className="h-7 rounded-md border border-line-strong bg-card px-2.5 text-xs hover:bg-hover">
            {copied ? "Copied" : "Copy ID"}
          </button>
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto select-text">
        <div className="mx-auto flex max-w-[760px] flex-col gap-7 px-8 pt-8 pb-10">
          <div className="space-y-2.5">
            <h1 className="flex items-start gap-2 text-2xl leading-tight font-semibold tracking-[-0.02em]">
              <span className="mt-2.5">
                <StatusDot status={task.status} />
              </span>
              {task.title}
            </h1>
            {task.description ? <Markdown text={task.description} /> : <p className="text-sm text-muted-fg">No description.</p>}
          </div>

          {reason && (
            <div role="note" className="flex gap-2.5 rounded-lg border border-yellow-500/30 bg-yellow-500/10 px-3 py-2.5">
              <AlertTriangle className="mt-0.5 size-4 shrink-0 text-yellow-400" />
              <div className="space-y-0.5">
                <p className="font-medium text-yellow-400">Blocked</p>
                <p className="whitespace-pre-wrap">{reason}</p>
              </div>
            </div>
          )}

          {task.reason && (
            <section className="space-y-1">
              <h2 className="text-xs font-medium text-muted-fg">Why this model</h2>
              <p className="text-sm whitespace-pre-wrap text-muted-fg">{task.reason}</p>
            </section>
          )}

          {task.files.length > 0 && (
            <section className="space-y-2">
              <h2 className="text-xs font-medium text-muted-fg">Files it touches ({task.files.length})</h2>
              <ul className="flex flex-wrap gap-1.5">
                {task.files.map((f) => (
                  <li key={f} className="rounded-md border border-line-strong px-2 py-0.5 font-mono text-xs text-fg/85">
                    {f}
                  </li>
                ))}
              </ul>
            </section>
          )}

          <Activity key={task.id} projectId={project.project_id} task={task} events={events} live={live} />
          <Steer projectId={project.project_id} task={task} onChanged={onChanged} />
        </div>
      </div>
    </div>
  );
}

// The task's history as one timeline: orch's events interleaved with the
// comments by time; the Agent tab is the latest attempt's own log.
function Activity({ projectId, task, events, live }: { projectId: string; task: Task; events: Event[]; live: boolean }) {
  const [tab, setTab] = useState<"all" | "comments" | "agent">("all");
  const cs = comments(task);
  // orch's own comments restate an event the timeline already shows.
  const timeline = [...events.map(eventItem), ...cs.filter((c) => events.length === 0 || c.author !== "orch").map(commentItem)].sort(
    (a, b) => (Date.parse(a.at) || Infinity) - (Date.parse(b.at) || Infinity),
  );
  const shown = tab === "comments" ? cs.filter((c) => c.author !== "orch").map(commentItem) : timeline;
  return (
    <section className="space-y-3.5">
      <div className="flex flex-wrap items-center gap-2.5 border-b border-line pb-2.5">
        <h2 className="text-sm font-semibold">Activity</h2>
        <div role="tablist" className="flex gap-0.5">
          {(["all", "comments", "agent"] as const).map((x) => (
            <button key={x} type="button" role="tab" aria-selected={tab === x} onClick={() => setTab(x)} className={pill(tab === x)}>
              {x === "all" ? "All" : x === "comments" ? "Comments" : "Agent"}
            </button>
          ))}
        </div>
        {live && (
          <span className="ml-auto inline-flex items-center gap-1.5 text-xs text-emerald-400">
            <span className="size-1.5 animate-pulse rounded-full bg-emerald-500" /> Live
          </span>
        )}
      </div>
      {tab === "agent" ? (
        <AgentLog projectId={projectId} task={task} live={live} />
      ) : shown.length > 0 ? (
        <Timeline items={shown} />
      ) : (
        <p className="text-muted-fg">{tab === "comments" ? "No comments yet." : "Nothing has happened to this task yet."}</p>
      )}
      {tab === "all" && (
        <button type="button" onClick={() => setTab("agent")} className="h-7 rounded-md border border-line-strong px-2.5 text-xs text-fg/90 hover:bg-muted">
          See the agent's full log
        </button>
      )}
    </section>
  );
}

function Timeline({ items }: { items: Item[] }) {
  return (
    <ol className="flex flex-col">
      {items.map((x, i) => (
        <li key={`${x.at}-${i}`} className="grid grid-cols-[24px_minmax(0,1fr)] gap-x-3 pb-3.5">
          <span className="flex justify-center pt-1">
            <span className={`size-2 rounded-full ${x.dot}`} />
          </span>
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-baseline gap-x-1.5">
              <span className={`font-medium ${x.muted ? "text-muted-fg" : ""}`}>{x.who}</span>
              <span className="text-muted-fg">{x.verb}</span>
              {x.operator && <span className="rounded border border-line-strong px-1 text-[10px] text-muted-fg">operator note</span>}
              {x.at && (
                <time dateTime={x.at} title={new Date(x.at).toLocaleString()} className="text-xs text-muted-fg">
                  · {ago(x.at)}
                </time>
              )}
            </div>
            {x.body && (
              <p
                className={`leading-5 break-words whitespace-pre-wrap ${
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
function AgentLog({ projectId, task, live }: { projectId: string; task: Task; live: boolean }) {
  const { steps, exists, loaded } = useAgentLog(projectId, task.id, live);
  const box = "rounded-md border border-line bg-sidebar p-2.5 font-mono text-xs";
  if (!loaded) return <div className={`${box} text-muted-fg`}>Reading the log…</div>;
  if (!exists || steps.length === 0) return <div className={`${box} text-muted-fg`}>{live ? "Waiting for the agent's first words…" : "No log yet: the task has not been dispatched."}</div>;
  return (
    <ol className={`${box} max-h-[60vh] space-y-1 overflow-y-auto`}>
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
              <Play className="size-3 shrink-0 translate-y-0.5" /> Started
            </>
          ) : (
            <>
              <CheckCircle2 className="size-3 shrink-0 translate-y-0.5" /> Done
            </>
          )}
        </li>
      ))}
      {live && (
        <li className="flex items-center gap-2 text-muted-fg">
          <LoaderCircle className="size-3 animate-spin" /> working…
        </li>
      )}
    </ol>
  );
}

// The operator's controls (web's TaskSteer): a note for the next attempt;
// while it runs, stop and hold or stop and retry; once held, unblock; a
// question the agent asked, answered.
function Steer({ projectId, task, onChanged }: { projectId: string; task: Task; onChanged: () => void }) {
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState("");
  const [error, setError] = useState("");
  const running = task.status === "in-progress";
  const held = task.status === "blocked";
  const question = held ? task.question : undefined;
  const url = base(projectId, task.id);

  const run = async (action: () => Promise<string>) => {
    setBusy(true);
    setError("");
    setResult("");
    try {
      setResult(await action());
      setNote("");
      onChanged();
    } catch (err) {
      setError(`Couldn't send it: ${errorText(err)}`);
    } finally {
      setBusy(false);
    }
  };
  const stop = (hold: boolean) => run(async () => message(await post(`${url}/stop`, { hold, note }), "Stopped."));
  const answer = (text: string) => run(async () => message(await post(`${url}/answer`, { answer: text }), "Answered."));
  const btn = "h-7 rounded-md border border-line-strong px-2.5 text-xs hover:bg-muted disabled:opacity-40";

  return (
    <section className="space-y-2 rounded-[10px] border border-line-strong bg-card p-3">
      <h2 className="text-xs font-medium text-muted-fg">Steer this task</h2>
      {question && (
        <div className="space-y-1.5 rounded-md border border-yellow-500/40 bg-bg p-2.5">
          <p className="text-xs text-muted-fg">The agent asks, and waits for your answer:</p>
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
        aria-label="A note for its next attempt"
        placeholder="A note for its next attempt, e.g. do not touch the migration"
        rows={3}
        maxLength={2000}
        value={note}
        onChange={(e) => setNote(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && note.trim()) void run(async () => (await post(`${url}/note`, { note }), "Note added."));
        }}
        className="block min-h-16 w-full resize-y rounded-md border border-line-strong bg-bg px-2.5 py-2 text-[13px] outline-none placeholder:text-muted-fg/60 focus:border-accent/60"
      />
      <div className="flex flex-wrap items-center gap-2">
        <p className="text-xs text-muted-fg">The note reaches the prompt of its next attempt.</p>
        <div className="ml-auto flex flex-wrap gap-1.5">
          {running && (
            <>
              <button type="button" disabled={busy} onClick={() => void stop(true)} className={`${btn} border-red-500/40 text-red-400`}>
                Stop and hold
              </button>
              <button type="button" disabled={busy} onClick={() => void stop(false)} className={btn}>
                Stop and retry with the note
              </button>
            </>
          )}
          {question && (
            <button type="button" disabled={busy || !note.trim()} onClick={() => void answer(note)} className={btn}>
              Answer
            </button>
          )}
          {held && (
            <button type="button" disabled={busy} onClick={() => void run(async () => message(await post(`${url}/status`, { status: "todo", note }), "Unblocked."))} className={btn}>
              Unblock
            </button>
          )}
          <button
            type="button"
            disabled={busy || !note.trim()}
            onClick={() => void run(async () => (await post(`${url}/note`, { note }), "Note added."))}
            className="inline-flex h-7 items-center gap-1.5 rounded-md bg-accent px-2.5 text-xs font-medium text-white hover:bg-accent/90 disabled:opacity-40"
          >
            {busy && <LoaderCircle className="size-3 animate-spin" />} Add note
          </button>
        </div>
      </div>
      {result && <p className="text-xs">{result}</p>}
      {error && <p className="text-xs text-red-400">{error}</p>}
    </section>
  );
}

// What a task can be moved to by hand; in progress is the run's to set.
const MOVABLE = ["backlog", "todo", "blocked", "done"] as const;

// The task's properties, for the right panel (web's Properties aside).
export function TaskProperties({ project, task, onOpenTask, onChanged }: { project: ProjectTasks; task: Task; onOpenTask: (id: string) => void; onChanged: () => void }) {
  const [error, setError] = useState("");
  const byId = new Map(project.tasks.map((x) => [x.id, x]));
  const blocks = project.tasks.filter((x) => x.dependencies.includes(task.id));
  const running = task.status === "in-progress";
  const move = async (status: string) => {
    let note = "";
    if (status === "blocked") {
      note = window.prompt("Why is it blocked?")?.trim() ?? "";
      if (!note) return;
    }
    setError("");
    try {
      await post(`${base(project.project_id, task.id)}/status`, { status, note });
      onChanged();
    } catch (err) {
      setError(errorText(err));
    }
  };
  const prop = (label: string, value: React.ReactNode) => (
    <>
      <dt className="text-xs text-muted-fg">{label}</dt>
      <dd className="min-w-0 px-2">{value}</dd>
    </>
  );
  const ref = (id: string) => {
    const t = byId.get(id);
    return (
      <button key={id} type="button" onClick={() => onOpenTask(id)} className="flex min-w-0 items-center gap-2 rounded-md px-2 py-1 text-left hover:bg-muted">
        <StatusDot status={t?.status ?? "backlog"} />
        <span className="shrink-0 font-mono text-xs text-muted-fg">{id}</span>
        <span className="truncate">{t?.title ?? ""}</span>
      </button>
    );
  };

  return (
    <div className="flex flex-col gap-5 px-4 py-5 text-[13px] select-text">
      <h2 className="-mb-2 text-xs font-medium text-muted-fg">Properties</h2>
      <dl className="grid grid-cols-[96px_minmax(0,1fr)] items-center gap-x-2 gap-y-2">
        <dt className="text-xs text-muted-fg">Status</dt>
        <dd className="flex min-w-0 items-center gap-1 pl-2">
          <StatusDot status={task.status} />
          <select
            aria-label="Status"
            value={task.status}
            disabled={running}
            onChange={(e) => void move(e.target.value)}
            className="h-[26px] min-w-0 flex-1 cursor-pointer rounded-md bg-transparent px-1 text-[13px] outline-none disabled:cursor-default"
          >
            {running && <option value={task.status}>in progress</option>}
            {MOVABLE.map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </select>
        </dd>
        {prop("Model", <span className="font-mono text-xs">{task.model || "—"}</span>)}
        {prop("Phase", <span className="tabular-nums">{task.phase}</span>)}
        {prop("Estimate", <span className="tabular-nums">{task.estimate_hours ? `${task.estimate_hours}h` : "—"}</span>)}
        {task.max_attempts ? prop("Attempts", <span className="tabular-nums">max {task.max_attempts}</span>) : null}
        {prop("Critical path", <span className={task.on_critical_path ? "text-accent-soft" : "text-muted-fg"}>{task.on_critical_path ? "yes" : "no"}</span>)}
      </dl>
      {error && <p className="-mt-3 text-xs text-red-400">{error}</p>}

      <section className="flex flex-col gap-1.5 border-t border-line pt-4">
        <h3 className="text-xs font-medium text-muted-fg">Depends on</h3>
        {task.dependencies.length ? task.dependencies.map(ref) : <span className="px-2 text-xs text-muted-fg/60">none</span>}
        {blocks.length > 0 && (
          <>
            <h3 className="mt-2 text-xs font-medium text-muted-fg">Blocks</h3>
            {blocks.map((x) => ref(x.id))}
          </>
        )}
      </section>

      {(task.pr_url || task.spec_ref || task.merged_locally) && (
        <section className="flex flex-col gap-1.5 border-t border-line pt-4">
          <h3 className="text-xs font-medium text-muted-fg">Links</h3>
          {task.pr_url && (
            <a href={task.pr_url} target="_blank" rel="noopener noreferrer" className="flex items-center gap-2 rounded-md px-2 py-1 hover:bg-muted">
              <GitPullRequest className="size-3.5 text-muted-fg" /> Pull request
              {task.ci_status && (
                <span className={`ml-auto text-xs ${task.ci_status === "failure" ? "text-red-400" : task.ci_status === "success" ? "text-emerald-400" : "text-sky-400"}`}>
                  CI {task.ci_status}
                </span>
              )}
            </a>
          )}
          {task.merged_locally && (
            <span className="flex items-center gap-2 px-2 py-1">
              <GitMerge className="size-3.5 text-muted-fg" /> Merged locally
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
          <h3 className="flex items-center gap-1.5 text-xs font-medium text-emerald-400">
            <span className="size-1.5 animate-pulse rounded-full bg-emerald-500" /> Agent working
          </h3>
          <p className="font-mono text-xs text-muted-fg">{task.model}</p>
        </section>
      )}

      {task.last_updated && <p className="text-xs text-muted-fg">Updated {ago(task.last_updated)}</p>}
    </div>
  );
}
