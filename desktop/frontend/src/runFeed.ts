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
// an event of the same kind and task (or, both, of no task) already says is
// left out; a log line it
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
  /** A "denied" row's calls, shown only on request. */
  calls?: string[];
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

/** map[k], never a name every object has ("toString"). */
export const own = <T>(map: Record<string, T>, k: string): T | undefined => (Object.prototype.hasOwnProperty.call(map, k) ? map[k] : undefined);

type Extra = Record<string, unknown>;
const str = (x: Extra, k: string) => (typeof x[k] === "string" && (x[k] as string).trim() ? (x[k] as string) : undefined);
const num = (x: Extra, k: string) => (typeof x[k] === "number" && Number.isFinite(x[k]) ? (x[k] as number) : undefined);

// How long a wait lasted, in words; undefined when waited_s is no duration.
const waited = (x: Extra) => fmt.duration((num(x, "waited_s") ?? NaN) * 1000);

// A reset time in the person's clock, with its day when that is not from's;
// undefined when there is none.
function resetTime(iso: string | undefined, from: number | null): string | undefined {
  const at = iso ? when(iso) : NaN;
  if (!Number.isFinite(at)) return undefined;
  return from !== null && new Date(at).toDateString() !== new Date(from).toDateString() ? fmt.dateTime(at) : fmt.time(at);
}

// Every provider out of budget: the engine's budget_pause and its log line.
const pause = (time: string | undefined): { key: MessageKey; vars?: Vars } =>
  time ? { key: "runfeed.ev.budget_pause", vars: { time } } : { key: "runfeed.ev.budget_pause_unknown" };

/** An entry's part that depends on the event: its extra, then the event. */
type Per<T> = T | ((x: Extra, e: RunEvent) => T);
const per = <T extends string>(p: Per<T>, x: Extra, e: RunEvent): T => (typeof p === "function" ? p(x, e) : p);

type EventWords = { severity: Per<Severity>; key: Per<MessageKey>; kind?: string; vars?: (x: Extra, e: RunEvent) => Vars; detail?: (x: Extra) => string | undefined };

// One field each, the engine's (internal/state/eventfields.go); eventContract.test.ts checks it.
const field = (k: string) => (x: Extra) => str(x, k);
const reason = field("reason");
const prURL = field("pr_url");
const list = (k: string) => (x: Extra) => (Array.isArray(x[k]) ? (x[k] as unknown[]).filter((v) => typeof v === "string").join(", ") : "") || undefined;
const words = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(" ") || undefined;
const provider = (_: Extra, e: RunEvent) => ({ provider: e.backend || "?" });

// run_ended's words and weight by its reason; a newer orch's reads as news.
const RUN_END: Record<string, { key: MessageKey; severity: Severity }> = {
  finished: { key: "runfeed.ev.run_ended.finished", severity: "ok" },
  stopped: { key: "runfeed.ev.run_ended.stopped", severity: "warn" },
  stuck: { key: "runfeed.ev.run_ended.stuck", severity: "err" },
  failed: { key: "runfeed.ev.run_ended.failed", severity: "err" },
};
const runEnd = (x: Extra) => {
  const r = str(x, "reason");
  return (r ? own(RUN_END, r) : undefined) ?? { key: "runfeed.ev.run_ended.unknown" as const, severity: "info" as const };
};

// "from → to", or only from when there is no route to name.
const routeChange = (from: string | undefined, to: string | undefined) => words(from, to && "→", to);

// Why a task was handed over (escalate's cause). A row from before F29 has
// none, and it, "attempt" (the third try) and a newer orch's cause read as an
// escalation always did.
const HANDOVER: Record<string, MessageKey> = {
  verify: "runfeed.ev.escalate_verify",
  failed: "runfeed.ev.escalate_failed",
  timeout: "runfeed.ev.escalate_timeout",
  stalled: "runfeed.ev.escalate_stalled",
  looping: "runfeed.ev.escalate_looping",
  ci: "runfeed.ev.escalate_ci",
};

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
  escalate: {
    severity: "warn",
    key: (x) => own(HANDOVER, str(x, "cause") ?? "") ?? "runfeed.ev.escalate",
    detail: (x) => {
      const to = str(x, "to_route");
      return to ? routeChange(str(x, "from_route"), to) : undefined;
    },
  },
  route_paused: {
    severity: "warn",
    key: (x) => {
      const r = str(x, "reason");
      return r === "key" ? "runfeed.ev.route_paused_key" : r === "failing" ? "runfeed.ev.route_paused_failing" : "runfeed.ev.route_paused";
    },
    detail: field("server"),
  },
  route_resumed: { severity: "info", key: "runfeed.ev.route_resumed", detail: field("server") },
  handover_capped: { severity: "err", key: "runfeed.ev.handover_capped", detail: (x) => routeChange(str(x, "from_route"), str(x, "route")) },
  block: { severity: "warn", key: "runfeed.ev.block", detail: reason },
  id_spoof_detected: { severity: "err", key: "runfeed.ev.id_spoof_detected", detail: reason },
  pr_created: { severity: "info", key: "runfeed.ev.pr_created", kind: "ci_wait", detail: prURL },
  ci_success: { severity: "ok", key: "runfeed.ev.ci_success" },
  ci_blocked: { severity: "err", key: "runfeed.ev.ci_blocked", detail: reason },
  ci_failure_retry: {
    severity: "warn",
    key: (x) => (num(x, "attempt") ? "runfeed.ev.ci_failure_retry_n" : "runfeed.ev.ci_failure_retry"),
    vars: (x) => ({ attempt: num(x, "attempt") ?? "" }),
  },
  ci_redispatch: { severity: "info", key: "runfeed.ev.ci_redispatch" },
  ci_no_checks: { severity: "warn", key: "runfeed.ev.ci_no_checks" },
  ci_conflict_retry: {
    severity: "warn",
    // agent false: orch brought the branch up to date and pushed it itself.
    // local: the merge into the base here, with no PR.
    key: (x) =>
      x.agent === false
        ? "runfeed.ev.ci_conflict_resolved"
        : x.verify_failed === true
          ? "runfeed.ev.ci_conflict_verify"
          : x.local === true
            ? "runfeed.ev.ci_conflict_local"
            : "runfeed.ev.ci_conflict_retry",
    detail: reason,
  },
  pr_merged: { severity: "ok", key: "runfeed.ev.pr_merged", detail: prURL },
  pr_auto_merged: { severity: "ok", key: "runfeed.ev.pr_merged", kind: "pr_merged", detail: prURL },
  queue_merged: { severity: "ok", key: "runfeed.ev.pr_merged", kind: "pr_merged", detail: prURL },
  pr_auto_merge_failed: { severity: "warn", key: "runfeed.ev.pr_auto_merge_failed", detail: field("error") },
  merged_locally: { severity: "ok", key: "runfeed.ev.merged_locally", detail: field("commit") },
  budget_pause: {
    severity: "warn",
    key: (x, e) => pause(resetTime(str(x, "reset_at"), when(e.ts))).key,
    vars: (x, e) => pause(resetTime(str(x, "reset_at"), when(e.ts))).vars ?? {},
  },
  budget_resumed: {
    severity: "info",
    key: (x) => (waited(x) ? "runfeed.ev.budget_resumed" : "runfeed.ev.budget_resumed_unknown"),
    vars: (x) => ({ time: waited(x) ?? "" }),
  },
  budget_skip: {
    severity: "warn",
    key: (x, e) => (resetTime(str(x, "reset_at"), when(e.ts)) ? "runfeed.ev.budget_skip_until" : "runfeed.ev.budget_skip"),
    vars: (x, e) => ({ ...provider(x, e), time: resetTime(str(x, "reset_at"), when(e.ts)) ?? "" }),
  },
  budget_alert: {
    severity: "warn",
    key: (x) => {
      const level = str(x, "level");
      return level === "capped" ? "runfeed.ev.budget_alert_capped" : level === "near" ? "runfeed.ev.budget_alert_near" : "runfeed.ev.budget_alert";
    },
    vars: provider,
    detail: (x) => {
      const pct = str(x, "level") === "near" ? num(x, "pct_of_cap") : undefined;
      return pct ? fmt.percent(pct / 100) : undefined;
    },
  },
  provider_skip: { severity: "muted", key: "runfeed.ev.provider_skip", vars: provider, detail: reason },
  agent_stalled: { severity: "warn", key: "runfeed.ev.agent_stalled", detail: reason },
  agent_resumed: { severity: "info", key: "runfeed.ev.agent_resumed", detail: reason },
  // vague: the call reads the same for different work, as five edits of a file do.
  agent_looping: {
    severity: (x) => (x.vague === true ? "info" : "warn"),
    key: (x) => (x.vague === true ? "runfeed.ev.agent_looping_vague" : "runfeed.ev.agent_looping"),
    detail: field("call"),
  },
  agent_waiting: { severity: "muted", key: "runfeed.ev.agent_waiting", detail: reason },
  spec_ref_warning: {
    severity: "warn",
    key: (x) => {
      const p = str(x, "problem");
      return p === "file_missing" ? "runfeed.ev.spec_ref_file" : p === "anchor_missing" ? "runfeed.ev.spec_ref_anchor" : "runfeed.ev.spec_ref_warning";
    },
    detail: field("file"),
  },
  e2e_approved: { severity: "ok", key: "runfeed.ev.e2e_approved" },
  verify_started: { severity: "info", key: "runfeed.ev.verify_started" },
  verify_failed: { severity: "warn", key: "runfeed.ev.verify_failed", detail: reason },
  verify_passed: { severity: "ok", key: "runfeed.ev.verify_passed" },
  e2e_report: {
    severity: (x) => (num(x, "failed") ? "warn" : "info"),
    key: (x) => (num(x, "passed") !== undefined && num(x, "failed") !== undefined ? "runfeed.ev.e2e_report" : "runfeed.ev.e2e_report_unknown"),
    vars: (x) => ({ passed: num(x, "passed") ?? "", failed: num(x, "failed") ?? "" }),
  },
  operator_stop: { severity: "info", key: "runfeed.ev.operator_stop" },
  operator_sent_back: { severity: "info", key: "runfeed.ev.operator_sent_back" },
  branch_salvaged: { severity: "warn", key: "runfeed.ev.branch_salvaged", detail: field("branch") },
  salvage_accepted: { severity: "ok", key: "runfeed.ev.salvage_accepted", detail: field("from") },
  task_added: { severity: "info", key: "runfeed.ev.task_added", detail: field("source") },
  task_edited: { severity: "info", key: "runfeed.ev.task_edited", detail: list("fields") },
  knowledge_edited: { severity: "info", key: "runfeed.ev.knowledge_edited", detail: (x) => words(str(x, "action"), str(x, "lesson")) },
  knowledge_used: { severity: "muted", key: "runfeed.ev.knowledge_used", detail: list("lessons") },
  sprint_done: { severity: "ok", key: "runfeed.ev.sprint_done" },
  run_started: { severity: "info", key: "runfeed.ev.run_started" },
  run_ended: { severity: (x) => runEnd(x).severity, key: (x) => runEnd(x).key, detail: field("detail") },
  files_overlap: { severity: "warn", key: "runfeed.ev.files_overlap", detail: field("with") },
  branch_conflict: { severity: "warn", key: "runfeed.ev.branch_conflict", detail: field("with") },
  semantic_collision: { severity: "warn", key: "runfeed.ev.semantic_collision", detail: reason },
  queue_enqueued: { severity: "info", key: "runfeed.ev.queue_enqueued" },
  queue_ejected: { severity: "warn", key: "runfeed.ev.queue_ejected", detail: reason },
  model_mismatch: { severity: "warn", key: "runfeed.ev.model_mismatch", detail: field("detail") },
  issue_closed: { severity: "ok", key: "runfeed.ev.issue_closed" },
  issue_close_failed: { severity: "warn", key: "runfeed.ev.issue_close_failed", detail: reason },
  reconciled: { severity: "muted", key: "runfeed.ev.reconciled", detail: reason },
  resume_adopt: { severity: "info", key: "runfeed.ev.resume_adopt" },
};

// A type the map does not know may say why in any of these.
const anyReason = (x: Extra) => str(x, "reason") ?? str(x, "error") ?? str(x, "detail");

// The events that are an attempt's outcome: they carry the calls its CLI refused (engine/record.go).
const OUTCOMES = new Set(["success", "fail", "timeout", "operator_stop"]);

// "-" is the run's own event, "?" the dashboard's word for no task, and
// budget:<provider> the id an alert is filed under.
const isTask = (id: string) => id !== "-" && id !== "?" && !id.startsWith("budget:");

function eventRows(e: RunEvent): FeedRow[] {
  const x: Extra = e.raw?.extra ?? {};
  const at = when(e.ts);
  const base = { at: Number.isFinite(at) ? at : null, tasks: e.task_id && isTask(e.task_id) ? [e.task_id] : [], count: 1, source: "event" as const };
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
    const w = own(EVENTS, e.event_type);
    out.push(
      w
        ? { ...base, severity: per(w.severity, x, e), kind: w.kind ?? e.event_type, text: { key: per(w.key, x, e), vars: w.vars?.(x, e) }, detail: w.detail?.(x) }
        : { ...base, severity: "muted", kind: e.event_type, text: { text: e.event_type.replace(/_/g, " ") }, detail: anyReason(x) },
    );
  }
  const refused = OUTCOMES.has(e.event_type) ? x.permission_denials : undefined;
  const denied = Array.isArray(refused) ? refused.filter((d): d is string => typeof d === "string") : [];
  if (denied.length > 0)
    out.push({ ...base, severity: "warn", kind: "denied", text: { key: "runfeed.denied_calls", vars: { count: denied.length } }, detail: denied.join(", "), calls: denied });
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
  /** The words, when the line's attributes and time pick them; key is then unused. */
  words?: (a: Record<string, string>, at: number | null) => { key: MessageKey; vars?: Vars };
};

// The engine's log messages the feed has words for (internal/engine). A kind
// shared with an event (ci_wait, denied, merged_locally…) is left out when the
// run's events say it for the same task.
const LOG: LogWords[] = [
  {
    msg: "every provider is capped; waiting for the window to reset",
    kind: "budget_pause",
    severity: "warn",
    key: "runfeed.ev.budget_pause_unknown",
    words: (a, at) => pause(resetTime(a.resets_at, at)),
  },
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
  // Before the stall's, whose message it starts with too.
  {
    msg: "the agent may be stuck: it made the same call ",
    prefix: true,
    kind: "agent_looping",
    severity: "warn",
    key: "runfeed.ev.agent_looping",
    detail: (_, l) => l.msg.slice("the agent may be stuck: ".length).split("; `")[0],
  },
  {
    msg: "the agent may be stuck: ",
    prefix: true,
    kind: "agent_stalled",
    severity: "warn",
    key: "runfeed.ev.agent_stalled",
    detail: (_, l) => l.msg.slice("the agent may be stuck: ".length).split(";")[0],
  },
  {
    msg: "the agent repeats a call, which may be ordinary work: ",
    prefix: true,
    kind: "agent_looping",
    severity: "info",
    key: "runfeed.ev.agent_looping_vague",
    detail: (_, l) => l.msg.slice("the agent repeats a call, which may be ordinary work: ".length),
  },
  {
    msg: "the agent is moving again: ",
    prefix: true,
    kind: "agent_resumed",
    severity: "info",
    key: "runfeed.ev.agent_resumed",
    detail: (_, l) => l.msg.slice("the agent is moving again: ".length),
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
    const detail = w.detail?.(a, l);
    const calls = w.kind === "denied" && detail ? [detail] : undefined;
    return { at, severity: w.severity, kind: w.kind, tasks, text: w.words?.(a, at) ?? { key: w.key, vars: w.vars?.(a), groupKey: w.groupKey }, detail, calls, raw: l.raw, count: 1, source: "log" };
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
// A denial is one task's own: its row says how many of its calls were refused.
const sameRow = (a: FeedRow, b: FeedRow) =>
  a.kind === b.kind && a.severity === b.severity && a.detail === b.detail && sameText(a.text, b.text) && (a.kind !== "denied" || a.tasks.join() === b.tasks.join());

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
  // A row naming no task is keyed by its kind alone.
  const keys = (r: FeedRow) => (r.tasks.length > 0 ? r.tasks.map((x) => `${r.kind}|${x}`) : [r.kind]);
  const said = new Set(fromEvents.flatMap(keys));
  const fromLog: FeedRow[] = [];
  let at: number | null = null;
  for (const l of lines) {
    if (l.kind === "slog") at = logTime(l.wall, offsetMin);
    const r = logRow(l, at);
    if (r && !(r.tasks.length <= 1 && said.has(keys(r)[0]))) fromLog.push(r);
  }
  const all = [...fromLog, ...fromEvents].map((r, i) => [r, i] as const);
  all.sort((a, b) => (a[0].at ?? -Infinity) - (b[0].at ?? -Infinity) || a[1] - b[1]);
  return groupRows(all.map(([r]) => r));
}

/** How many tasks of the feed had calls refused. */
export const deniedTasks = (rows: readonly FeedRow[]): number => new Set(rows.flatMap((r) => (r.kind === "denied" ? r.tasks : []))).size;

// What says a task got past an earlier failure.
const RECOVERED = new Set(["success", "ci_success", "pr_merged", "merged_locally", "verify_passed", "salvage_accepted"]);

/** How many tasks of the feed failed and have not succeeded since. */
export function failedTasks(rows: readonly FeedRow[]): number {
  const failed = new Set<string>();
  for (const r of rows) {
    const bad = r.severity === "err" || r.kind === "verify_failed";
    for (const id of r.tasks) {
      if (bad) failed.add(id);
      else if (RECOVERED.has(r.kind)) failed.delete(id);
    }
  }
  return failed.size;
}

// The events after which a task is not where it was: a dispatch and an outcome.
const MOVES = new Set([...OUTCOMES, "dispatch", "block", "verify_failed", "ci_blocked", "ci_success", "pr_merged", "pr_auto_merged", "queue_merged", "merged_locally"]);

/** The run's latest move as one string ("" with none): when it changes, the board is behind. */
export function boardMark(events: readonly RunEvent[]): string {
  const moves = events.filter((e) => MOVES.has(e.event_type));
  const last = moves[moves.length - 1];
  return last ? `${moves.length}|${last.ts}|${last.task_id ?? ""}|${last.event_type}` : "";
}

/** A row in words, in the current language. */
export function rowText(r: FeedRow): string {
  if ("text" in r.text) return r.text.text;
  if (r.text.groupKey && r.tasks.length > 1) return t(r.text.groupKey, { ...r.text.vars, count: r.tasks.length });
  return t(r.text.key, r.text.vars);
}
