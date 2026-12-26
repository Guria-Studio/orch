import type { Task } from "./api";
import { drawGraph, type Drawing } from "./board";
import { t } from "./i18n";

// What happens to a task's work after its agent exits, read off the dashboard
// API served in-process under /p/<project>/api: the local verify's verdicts
// and its reviewer's findings (the task's verify_* events), the CI pipeline as
// the project configured it (/api/ci), and how the agents' work has held up
// (/api/agent-metrics, the attempts table). After the dashboard's own
// (web/src/components/TaskChanges.tsx, web/src/lib/ci.ts), without its page.

// ---- the local verify and its review ----

const LEVELS = ["critical", "high", "medium", "low"] as const;
export type Level = (typeof LEVELS)[number];

export type Finding = { file?: string; line?: number; severity?: string; level?: Level; category?: string; title: string; detail?: string };

export type Verdict = {
  at: string;
  attempt?: number;
  passed: boolean;
  // False when the attempt had no send-back left and the task was blocked.
  sentBack: boolean;
  reason: string;
  // True when the findings came structured, not parsed out of the reason.
  structured: boolean;
  findings: Finding[];
  reviewer?: string;
  // Why the configured reviewer did not run, when another one reviewed.
  fallback?: string;
  // Files Open Code Review did not read, and who else read the change.
  notRead?: unknown;
  second?: unknown;
  // The E2E test files a person has to look at before the work goes on.
  needsPerson: string[];
  commands: { command: string; duration_s: number }[];
};

export type VerifyEvent = { ts: string; event_type: string; raw?: { extra?: Record<string, unknown> } };

const str = (v: unknown) => (typeof v === "string" && v ? v : undefined);

// The verify's verdicts, in the events' order. Findings are the event's own;
// an older verify_failed has only its reason (cut at 500 characters), whose
// "- `file:line` **title**" lines are read instead.
export function verdicts(events: VerifyEvent[]): Verdict[] {
  return events
    .filter((e) => e.event_type === "verify_failed" || e.event_type === "verify_passed")
    .map((e) => {
      const extra = e.raw?.extra ?? {};
      const reason = str(extra.reason) ?? "";
      const structured = Array.isArray(extra.findings);
      const findings: Finding[] = structured
        ? (extra.findings as Record<string, unknown>[]).map((f) => ({
            file: str(f.file),
            line: Number(f.line) || undefined,
            severity: str(f.severity),
            level: LEVELS.find((l) => l === f.level),
            category: str(f.category),
            title: str(f.title) ?? "",
            detail: str(f.detail),
          }))
        : [];
      if (!structured) {
        for (const line of reason.split("\n")) {
          const m = /^- (?:`([^`]+?)(?::(\d+))?` )?(.+)$/.exec(line.trim());
          if (m && (m[1] || line.includes("**"))) findings.push({ file: m[1], line: m[2] ? Number(m[2]) : undefined, title: m[3].replace(/\*\*/g, "") });
        }
      }
      return {
        at: e.ts,
        attempt: Number(extra.attempt) || undefined,
        passed: e.event_type === "verify_passed",
        sentBack: extra.sent_back !== false,
        reason,
        structured,
        findings,
        reviewer: str(extra.reviewer),
        fallback: str(extra.review_fallback),
        notRead: extra.not_read,
        second: extra.second_reviewer,
        needsPerson: Array.isArray(extra.needs_person) ? extra.needs_person.filter((f): f is string => !!str(f)) : [],
        commands: Array.isArray(extra.commands) ? (extra.commands as Verdict["commands"]) : [],
      };
    });
}

// The files the task is waiting on a person for: the newest verdict's, while
// the task is still blocked. Accepting or retrying it moves it on.
export function needsPerson(all: Verdict[], status: string): string[] {
  return status === "blocked" ? (all[all.length - 1]?.needsPerson ?? []) : [];
}

// The findings about the diff on screen: the latest verdict's (the diff is the
// latest attempt's), split into those of each changed file and the rest
// (about no file, or about one the branch did not change).
export function placeFindings(all: Verdict[], paths: string[]): { byFile: Map<string, Finding[]>; loose: Finding[] } {
  const byFile = new Map<string, Finding[]>();
  const loose: Finding[] = [];
  const changed = new Set(paths);
  for (const f of all[all.length - 1]?.findings ?? []) {
    if (f.file && changed.has(f.file)) byFile.set(f.file, [...(byFile.get(f.file) ?? []), f]);
    else loose.push(f);
  }
  return { byFile, loose };
}

// ---- the CI pipeline (/api/ci, internal/dashboard/ciroute.go) ----

export type CiConfig = {
  worktree_mode: boolean;
  base_branch: string;
  provider: string;
  host: string;
  auto_pr: boolean;
  ci_max_retries: number;
  ci_poll_interval_s: number;
  auto_merge: boolean;
  test_command: string;
  merge_queue?: boolean;
};

export type CiJob = { id: string; name: string; needs: string[] | null; steps: string[] | null; parse_error?: string };
export type CiWorkflow = { file: string; name: string; triggers: string[] | null; jobs: CiJob[] | null; runs_on_pull_requests: boolean; parse_error?: string };
export type CiQueueEntry = { task_id: string; pr_url: string; state: "queued" | "merged" | "ejected"; position?: number; requeues: number; reason?: string; enqueued_at: string; updated_at: string };
export type CiResponse = { config: CiConfig; workflows: CiWorkflow[]; warnings: string[]; merge_queue?: { enabled: boolean; reverify: string; entries: CiQueueEntry[] } };

// The engine's defaults when config.yaml leaves a value at zero
// (internal/engine/cipoll.go).
const DEFAULT_MAX_RETRIES = 2;
const DEFAULT_POLL_S = 30;
export const maxRetries = (c: CiConfig) => (c.ci_max_retries > 0 ? c.ci_max_retries : DEFAULT_MAX_RETRIES);

export type Stage = { key: "branch" | "pr" | "checks" | "retry" | "merge"; title: string; state: "on" | "off" | "missing"; detail: string };

// The path a task's work takes after its agent finishes, each step as this
// project configured it.
export function pipelineStages({ config, workflows }: CiResponse): Stage[] {
  const poll = config.ci_poll_interval_s > 0 ? config.ci_poll_interval_s : DEFAULT_POLL_S;
  const onPRs = workflows.filter((w) => w.runs_on_pull_requests);
  const jobs = onPRs.reduce((n, w) => n + (w.jobs?.length ?? 0), 0);
  const base = config.base_branch || "main";
  const prs = config.worktree_mode && config.auto_pr;
  return [
    { key: "branch", title: t("ci.branch.title"), state: config.worktree_mode ? "on" : "off", detail: config.worktree_mode ? t("ci.branch.on", { base }) : t("ci.branch.off") },
    { key: "pr", title: t("ci.pr.title"), state: prs ? "on" : "off", detail: prs ? t("ci.pr.on", { base }) : t("ci.pr.off") },
    {
      key: "checks",
      title: t("ci.checks.title"),
      state: !prs ? "off" : onPRs.length > 0 ? "on" : "missing",
      detail: !prs
        ? t("ci.checks.off")
        : onPRs.length > 0
          ? t("ci.checks.on", { jobs: t("ci.checks.jobs", { count: jobs }), workflows: t("ci.checks.workflows", { count: onPRs.length }), poll })
          : t("ci.checks.missing"),
    },
    { key: "retry", title: t("ci.retry.title"), state: prs ? "on" : "off", detail: prs ? t("ci.retry.on", { times: t("ci.retry.times", { count: maxRetries(config) }) }) : t("ci.retry.off") },
    {
      key: "merge",
      title: t("ci.merge.title"),
      state: prs && config.auto_merge ? "on" : "off",
      detail: prs && config.auto_merge ? t("ci.merge.auto") : prs ? t("ci.merge.manual") : t("ci.merge.off"),
    },
  ];
}

// A workflow's jobs as a graph, left to right: a job one column after the
// last job it `needs`.
export function jobGraph(w: CiWorkflow): { jobs: CiJob[]; drawing: Drawing } {
  const jobs = w.jobs ?? [];
  return {
    jobs,
    drawing: drawGraph(
      jobs.map((j) => ({ id: j.id, label: j.name || j.id })),
      jobs.flatMap((j) => (j.needs ?? []).map((n) => ({ source: n, target: j.id }))),
    ),
  };
}

// The tasks with a pull request: those still under review (failures first,
// then running, by id), and the done ones, whose PR is history whatever its
// last CI reading says.
export function prTasks(tasks: Task[]): { active: Task[]; finished: Task[] } {
  const order: Record<string, number> = { failure: 0, pending: 1, success: 2, skipped: 3 };
  const rank = (x: Task) => order[x.ci_status ?? "pending"] ?? 1;
  const withPR = tasks.filter((x) => x.pr_url);
  return {
    active: withPR.filter((x) => x.status !== "done").sort((a, b) => rank(a) - rank(b) || a.id.localeCompare(b.id)),
    finished: withPR.filter((x) => x.status === "done").sort((a, b) => a.id.localeCompare(b.id)),
  };
}

// "#277" for a GitHub PR's URL, else the URL's last segment.
export function prLabel(url: string): string {
  const m = url.match(/\/pull\/(\d+)/);
  return m ? `#${m[1]}` : (url.split("/").filter(Boolean).pop() ?? url);
}

// ---- how the work held up (/api/agent-metrics, internal/project/metrics.go) ----

export type MetricsRow = {
  key?: string;
  attempts: number;
  tasks: number;
  done_tasks: number;
  first_attempt: number;
  first_attempt_rate: number;
  retries_per_done: number;
  cost_per_done_usd: number;
  verified: number;
  sent_back: number;
  send_back_rate: number;
  findings_fixed: number;
  findings_ignored: number;
  ci_after_verify: number;
  ci_failed_after_verify: number;
  ci_fail_rate: number;
  model_mismatches: number;
  // Whether a route pays off (F31). Absent from an orch older than them.
  handed_over?: number;
  cost_per_finished_usd?: number;
  estimated_per_finished_usd?: number;
  agent_s_per_finished?: number;
  unpriced_attempts?: number;
};

// by_reviewer rows carry only what a review answers for: attempts is the
// attempts that provider reviewed, sent_back those it blocked, the findings
// its own and the CI figures those of what it approved; the rest is 0. Absent
// from an orch older than the field.
export type Metrics = { total: MetricsRow; by_route: MetricsRow[] | null; by_tier: MetricsRow[] | null; by_reviewer?: MetricsRow[] | null };

// Of the review's findings that are settled, the share the agent fixed;
// undefined when none is settled yet.
export function fixedRate(r: Pick<MetricsRow, "findings_fixed" | "findings_ignored">): number | undefined {
  const settled = r.findings_fixed + r.findings_ignored;
  return settled ? r.findings_fixed / settled : undefined;
}
