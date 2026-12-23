import { fmt, t, type MessageKey, type Vars } from "./i18n";
import "./i18n/runfeed";
import { logTime, type LogLine } from "./runLog";

// The run panel's activity feed: one row per thing the run did, in words.
//
// Two sources. orch.db's events of this run (the dashboard's /api/events,
// structured: dispatch, success with its cost and the CLI's denied calls,
// fail, block, PR opened, CI, merges, budget waits…) are the backbone; the
// run's log (runLog.ts) adds what only the log says (a dependency already
// merged, waiting on CI for N tasks, a stuck agent, any warning). A log line
// an event of the same kind and task already says is left out; a log line it
// has no words for shows its own message, its attributes readable, never
// dropped. Consecutive rows that say the same thing are one row naming every
// task. Pure: the component translates (rowText) and draws.

export type Severity = "ok" | "info" | "warn" | "err" | "muted";

/** One of /api/events' rows (internal/dashboard/events.go), the fields the feed reads. */
export type RunEvent = { ts: string; task_id?: string; event_type: string; backend?: string; raw?: { run_id?: string; extra?: Record<string, unknown> } };

export type FeedText = { key: MessageKey; vars?: Vars; groupKey?: MessageKey } | { text: string };

export type FeedRow = {
  /** When, ms since the epoch; null for a log line before any timestamped one. */
  at: number | null;
  severity: Severity;
  /** What it is about: an event type, a log message's kind, or "log:<msg>" / "text". */
  kind: string;
  /** The tasks it names, in order: chips. */
  tasks: string[];
  text: FeedText;
  /** A second line: a reason, the denied calls, cost and time, the attributes. */
  detail?: string;
  /** The log line(s) it came from, for the row's tooltip. */
  raw?: string;
  /** How many events or lines it stands for. */
  count: number;
  source: "event" | "log";
};

type Run = { run_id: string; started_at: string };

const when = (ts: string) => Date.parse(ts);

/** The events of run, oldest first: by run_id, or by time for an event that names none. */
export function runEvents(events: readonly RunEvent[], run: Run | null | undefined): RunEvent[] {
  if (!run) return [];
  const since = when(run.started_at);
  return events
    .filter((e) => (e.raw?.run_id ? e.raw.run_id === run.run_id : when(e.ts) >= since))
    .map((e, i) => [e, i] as const)
    .sort((a, b) => (when(a[0].ts) || 0) - (when(b[0].ts) || 0) || a[1] - b[1])
    .map(([e]) => e);
}

// ---- events --------------------------------------------------------------------

type Extra = Record<string, unknown>;
const str = (x: Extra, k: string) => (typeof x[k] === "string" && (x[k] as string).trim() ? (x[k] as string) : undefined);
const num = (x: Extra, k: string) => (typeof x[k] === "number" && Number.isFinite(x[k]) ? (x[k] as number) : undefined);

type EventWords = { severity: Severity; key: MessageKey; kind?: string; vars?: (e: RunEvent, x: Extra) => Vars; detail?: (x: Extra) => string | undefined };
const reason = (x: Extra) => str(x, "reason") ?? str(x, "error") ?? str(x, "detail");
const provider = (e: RunEvent, x: Extra) => ({ provider: e.backend || str(x, "provider") || "?" });

const EVENTS: Record<string, EventWords> = {
  success: {
    severity: "ok",
    key: "runfeed.ev.success",
    detail: (x) => {
      const d = num(x, "duration_s");
      const c = num(x, "cost_usd");
      return [d !== undefined ? fmt.duration(d * 1000) : undefined, c ? fmt.usd(c) : undefined].filter(Boolean).join(" · ") || undefined;
    },
  },
  fail: { severity: "err", key: "runfeed.ev.fail", detail: reason },
  timeout: { severity: "err", key: "runfeed.ev.timeout", detail: reason },
  retry: { severity: "warn", key: "runfeed.ev.retry", detail: reason },
  escalate: { severity: "warn", key: "runfeed.ev.escalate", detail: (x) => str(x, "to") ?? str(x, "model") },
  block: { severity: "warn", key: "runfeed.ev.block", detail: (x) => reason(x) ?? str(x, "blocked_dep") },
  pr_created: { severity: "info", key: "runfeed.ev.pr_created", kind: "ci_wait", detail: (x) => str(x, "pr_url") },
  ci_success: { severity: "ok", key: "runfeed.ev.ci_success" },
  ci_blocked: { severity: "err", key: "runfeed.ev.ci_blocked", detail: reason },
  ci_failure_retry: { severity: "warn", key: "runfeed.ev.ci_failure_retry", detail: reason },
  ci_redispatch: { severity: "info", key: "runfeed.ev.ci_redispatch" },
  ci_no_checks: { severity: "warn", key: "runfeed.ev.ci_no_checks" },
  ci_conflict_retry: { severity: "warn", key: "runfeed.ev.ci_conflict_retry" },
  pr_merged: { severity: "ok", key: "runfeed.ev.pr_merged", detail: (x) => str(x, "pr_url") },
  pr_auto_merged: { severity: "ok", key: "runfeed.ev.pr_merged", kind: "pr_merged", detail: (x) => str(x, "pr_url") },
  queue_merged: { severity: "ok", key: "runfeed.ev.pr_merged", kind: "pr_merged", detail: (x) => str(x, "pr_url") },
  pr_auto_merge_failed: { severity: "warn", key: "runfeed.ev.pr_auto_merge_failed", detail: reason },
  merged_locally: { severity: "ok", key: "runfeed.ev.merged_locally", detail: (x) => str(x, "commit") },
  budget_pause: { severity: "warn", key: "runfeed.ev.budget_pause", vars: provider },
  budget_skip: { severity: "warn", key: "runfeed.ev.budget_skip", vars: provider },
  provider_skip: { severity: "muted", key: "runfeed.ev.provider_skip", vars: provider, detail: reason },
  agent_stalled: { severity: "warn", key: "runfeed.ev.agent_stalled" },
  agent_resumed: { severity: "info", key: "runfeed.ev.agent_resumed" },
  agent_looping: { severity: "warn", key: "runfeed.ev.agent_looping", detail: (x) => str(x, "call") },
  agent_waiting: { severity: "muted", key: "runfeed.ev.agent_waiting", detail: reason },
  verify_started: { severity: "info", key: "runfeed.ev.verify_started" },
  verify_failed: { severity: "warn", key: "runfeed.ev.verify_failed", detail: reason },
  verify_passed: { severity: "ok", key: "runfeed.ev.verify_passed" },
  operator_stop: { severity: "info", key: "runfeed.ev.operator_stop" },
  sprint_done: { severity: "ok", key: "runfeed.ev.sprint_done" },
  files_overlap: { severity: "warn", key: "runfeed.ev.files_overlap", detail: (x) => str(x, "with") },
  branch_conflict: { severity: "warn", key: "runfeed.ev.branch_conflict", detail: (x) => str(x, "with") },
  semantic_collision: { severity: "warn", key: "runfeed.ev.semantic_collision", detail: reason },
  queue_enqueued: { severity: "info", key: "runfeed.ev.queue_enqueued" },
  queue_ejected: { severity: "warn", key: "runfeed.ev.queue_ejected", detail: reason },
  model_mismatch: { severity: "warn", key: "runfeed.ev.model_mismatch", detail: (x) => str(x, "detail") },
  issue_closed: { severity: "ok", key: "runfeed.ev.issue_closed" },
  issue_close_failed: { severity: "warn", key: "runfeed.ev.issue_close_failed", detail: reason },
  reconciled: { severity: "muted", key: "runfeed.ev.reconciled" },
  resume_adopt: { severity: "info", key: "runfeed.ev.resume_adopt" },
};

function eventRows(e: RunEvent): FeedRow[] {
  const x: Extra = e.raw?.extra ?? {};
  const at = when(e.ts);
  const base = { at: Number.isFinite(at) ? at : null, tasks: e.task_id && e.task_id !== "?" ? [e.task_id] : [], count: 1, source: "event" as const };
  const out: FeedRow[] = [];
  if (e.event_type === "dispatch") {
    const model = str(x, "cli_model") ?? e.backend ?? "?";
    const attempt = num(x, "attempt") ?? 1;
    out.push({
      ...base,
      severity: "info",
      kind: "dispatch",
      text: attempt > 1 ? { key: "runfeed.ev.dispatch_attempt", vars: { attempt, model } } : { key: "runfeed.ev.dispatch", vars: { model } },
    });
  } else {
    const w = EVENTS[e.event_type];
    out.push(
      w
        ? { ...base, severity: w.severity, kind: w.kind ?? e.event_type, text: { key: w.key, vars: w.vars?.(e, x) }, detail: w.detail?.(x) }
        : { ...base, severity: "muted", kind: e.event_type, text: { text: e.event_type.replace(/_/g, " ") }, detail: reason(x) },
    );
  }
  // An attempt's outcome carries the calls its CLI refused (engine/record.go).
  const denied = Array.isArray(x.permission_denials) ? x.permission_denials.filter((d): d is string => typeof d === "string") : [];
  if (denied.length > 0) out.push({ ...base, severity: "warn", kind: "denied", text: { key: "runfeed.denied" }, detail: denied.join(", ") });
  return out;
}

// ---- log lines -----------------------------------------------------------------

type Slog = Extract<LogLine, { kind: "slog" }>;
type LogWords = {
  msg: string;
  prefix?: boolean;
  when?: (a: Record<string, string>) => boolean;
  kind: string;
  severity: Severity;
  key: MessageKey;
  groupKey?: MessageKey;
  vars?: (a: Record<string, string>) => Vars;
  detail?: (a: Record<string, string>, l: Slog) => string | undefined;
};

// The engine's log messages the feed has words for (internal/engine). A kind
// shared with an event (ci_wait, denied, merged_locally…) is left out when the
// run's events say it for the same task.
const LOG: LogWords[] = [
  {
    msg: "not merging a dependency's branch: its PR is merged, so its work is in the base",
    kind: "dep_merged",
    severity: "muted",
    key: "runfeed.log.dep_merged",
    groupKey: "runfeed.log.dep_merged_group",
    vars: (a) => ({ dep: a.dep ?? "?" }),
  },
  { msg: "the CLI denied tool calls; `orch doctor` says how to allow them if the task needs them", kind: "denied", severity: "warn", key: "runfeed.denied", detail: (a) => a.denied },
  { msg: "waiting on CI", when: (a) => "task" in a, kind: "ci_wait", severity: "info", key: "runfeed.ev.pr_created", detail: (a) => a.pr },
  { msg: "waiting on CI", when: (a) => "tasks" in a, kind: "ci_wait_n", severity: "info", key: "runfeed.log.ci_wait_n", vars: (a) => ({ count: Number(a.tasks) || 0 }) },
  { msg: "the CI retry pushed to its PR; waiting on CI again", kind: "ci_wait_again", severity: "info", key: "runfeed.log.ci_wait_again", detail: (a) => a.pr },
  { msg: "the PR was merged outside orch; finishing the task", kind: "pr_merged", severity: "ok", key: "runfeed.log.merged_outside", detail: (a) => a.pr },
  { msg: "merged locally", kind: "merged_locally", severity: "ok", key: "runfeed.ev.merged_locally", detail: (a) => a.commit },
  {
    msg: "the agent may be stuck: ",
    prefix: true,
    kind: "agent_stalled",
    severity: "warn",
    key: "runfeed.ev.agent_stalled",
    detail: (_, l) => l.msg.slice("the agent may be stuck: ".length).split(";")[0],
  },
  { msg: "no PR was opened", kind: "no_pr", severity: "warn", key: "runfeed.log.no_pr" },
  { msg: "orch run has made no progress", kind: "no_progress", severity: "warn", key: "runfeed.log.no_progress", detail: (a) => readable(a) },
  { msg: "deferred: provider turned off", kind: "provider_skip", severity: "muted", key: "runfeed.ev.provider_skip", vars: (a) => ({ provider: a.backend ?? "?" }), detail: (a) => a.reason },
  { msg: "the provider is out of quota; failing over", kind: "quota_failover", severity: "warn", key: "runfeed.log.quota_failover", detail: (a) => readable(a) },
  { msg: "draining in-flight work; signal again to kill it", kind: "draining", severity: "warn", key: "runfeed.log.draining" },
  { msg: "tasks.json changed; this run takes it", kind: "tasks_changed", severity: "info", key: "runfeed.log.tasks_changed" },
  { msg: "auto-merge failed; the PR is green and still open", kind: "pr_auto_merge_failed", severity: "warn", key: "runfeed.ev.pr_auto_merge_failed", detail: (a) => a.err },
  { msg: "no CI check was reported; finishing the task without CI and without merging", kind: "ci_no_checks", severity: "warn", key: "runfeed.ev.ci_no_checks" },
  { msg: "the local verify failed; sending the task back to its agent", kind: "verify_failed", severity: "warn", key: "runfeed.ev.verify_failed" },
  { msg: "the task's files overlap a running task's", kind: "files_overlap", severity: "warn", key: "runfeed.ev.files_overlap", detail: (a) => a.with },
  { msg: "the PR conflicts with another open task PR; whichever merges second needs a rebase", kind: "branch_conflict", severity: "warn", key: "runfeed.ev.branch_conflict", detail: (a) => a.with },
];

const LEVEL: Record<string, Severity> = { ERROR: "err", WARN: "warn", INFO: "info" };

// The attributes but the task, as `key=value · key=value`.
function readable(a: Record<string, string>, keys: readonly string[] = Object.keys(a)): string | undefined {
  return keys.filter((k) => k !== "task").map((k) => `${k}=${a[k]}`).join(" · ") || undefined;
}

function logRow(l: LogLine, at: number | null): FeedRow | null {
  if (l.kind === "text") {
    const text = l.raw.trim();
    // The run's estimate is the header's now (runSummary.ts); the log keeps it.
    if (text.startsWith("estimate:")) return null;
    return { at, severity: "muted", kind: "text", tasks: [], text: { text }, raw: l.raw, count: 1, source: "log" };
  }
  const a = l.attrs;
  const tasks = a.task ? [a.task] : [];
  const w = LOG.find((x) => (x.prefix ? l.msg.startsWith(x.msg) : l.msg === x.msg) && (!x.when || x.when(a)));
  if (w) {
    return { at, severity: w.severity, kind: w.kind, tasks, text: { key: w.key, vars: w.vars?.(a), groupKey: w.groupKey }, detail: w.detail?.(a, l), raw: l.raw, count: 1, source: "log" };
  }
  return {
    at,
    severity: (l.level && LEVEL[l.level]) || "muted",
    kind: `log:${l.msg}`,
    tasks,
    text: { text: l.msg },
    detail: readable(a, l.keys),
    raw: l.raw,
    count: 1,
    source: "log",
  };
}

// ---- the feed ------------------------------------------------------------------

const sameText = (a: FeedText, b: FeedText) => JSON.stringify(a) === JSON.stringify(b);
const sameRow = (a: FeedRow, b: FeedRow) => a.kind === b.kind && a.severity === b.severity && a.detail === b.detail && sameText(a.text, b.text);

/** Rows next to each other that say the same thing, one row naming every task. */
export function groupRows(rows: readonly FeedRow[]): FeedRow[] {
  const out: FeedRow[] = [];
  for (const r of rows) {
    const last = out[out.length - 1];
    if (last && sameRow(last, r)) {
      out[out.length - 1] = {
        ...last,
        tasks: [...last.tasks, ...r.tasks.filter((x) => !last.tasks.includes(x))],
        count: last.count + r.count,
        raw: last.raw && r.raw ? `${last.raw}\n${r.raw}` : (last.raw ?? r.raw),
      };
    } else out.push(r);
  }
  return out;
}

/**
 * The feed, oldest first. offsetMin is the log clock's timezone (runLog's
 * hostOffset); a log line with no time of its own takes the line before's.
 */
export function buildFeed({ events, lines, offsetMin }: { events: readonly RunEvent[]; lines: readonly LogLine[]; offsetMin: number }): FeedRow[] {
  const fromEvents = events.flatMap(eventRows);
  const said = new Set(fromEvents.flatMap((r) => r.tasks.map((x) => `${r.kind}|${x}`)));
  const fromLog: FeedRow[] = [];
  let at: number | null = null;
  for (const l of lines) {
    if (l.kind === "slog") at = logTime(l.wall, offsetMin);
    const r = logRow(l, at);
    if (r && !(r.tasks.length === 1 && said.has(`${r.kind}|${r.tasks[0]}`))) fromLog.push(r);
  }
  const all = [...fromLog, ...fromEvents].map((r, i) => [r, i] as const);
  all.sort((a, b) => (a[0].at ?? -Infinity) - (b[0].at ?? -Infinity) || a[1] - b[1]);
  return groupRows(all.map(([r]) => r));
}

/** A row in words, in the current language. */
export function rowText(r: FeedRow): string {
  if ("text" in r.text) return r.text.text;
  if (r.text.groupKey && r.tasks.length > 1) return t(r.text.groupKey, { ...r.text.vars, count: r.tasks.length });
  return t(r.text.key, r.text.vars);
}
