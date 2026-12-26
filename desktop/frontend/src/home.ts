import { projectBase, type Handover, type NeedsAttention, type NeedsAttentionItem, type ProjectRun, type ProjectTasks } from "./api";
import { byUrgency, newestFirst, shownReason, type ShownReason } from "./attention";
import type { CiConfig } from "./delivery";
import type { Quota } from "./shell/Usage";

// The home screen's figures, read off each project's dashboard API served
// in-process: /api/now (internal/dashboard/nowroutes.go), /api/ci and
// /api/quota. Pure, so the screen only draws.

export type NowRun = ProjectRun;
export type NowDispatch = {
  task_id: string;
  title: string;
  phase: number;
  provider: string;
  model: string;
  handover?: Handover | null;
  attempt: number;
  max_attempts: number; // config.yaml's retry.max_attempts; 0 when unset
  started_at: string;
  stalled: boolean; // the agent's log went silent (#533)
  looping?: boolean; // it keeps making the same call; an older server never says
};
// /api/sprint's blockers: a blocked task and its reason.
export type Blocker = { task_id: string; title: string; phase: number; reason: string; blocked_at: string | null; estimate_hours: number };
// internal/budget.Waiting: a ready task the scheduler holds for a capped provider.
export type BudgetWaiting = { task_id: string; provider: string; reset_at: string; reason: string };
export type Now = {
  project: string;
  run: NowRun | null; // null when the project never ran
  working: NowDispatch[] | null;
  slots: { used: number; max: number };
  attention: Blocker[] | null;
  waiting_for_budget: BudgetWaiting[] | null;
  needs_attention?: NeedsAttention; // absent from an older server, or a failed read
  summary?: { done: number; total: number }; // the project's tasks
};

// Whether orch is running the project: "live" while the server judges, from
// the processes (project.ReadRun), that a run or one of its agents is alive.
// null until /api/now answers.
export type Engine = { running: boolean; used: number; max: number };
export function engine(now: Now | null): Engine | null {
  if (!now) return null;
  return { running: now.run?.status === "live", used: now.slots?.used ?? 0, max: now.slots?.max ?? 0 };
}

// Where the project's PRs go (vcs.provider / vcs.host). The host only when
// it is not the forge's own; local is a project that merges here, no forge.
// null when /api/ci has not answered (or names no provider).
export type Forge = { name: string; host: string; local: boolean };
const FORGES: Record<string, [name: string, host: string]> = { github: ["GitHub", "github.com"], gitlab: ["GitLab", "gitlab.com"] };
export function forge(c: CiConfig | null | undefined): Forge | null {
  const provider = (c?.provider ?? "").toLowerCase();
  if (!c || !provider) return null;
  if (provider === "local") return { name: "", host: "", local: true };
  const [name, own] = FORGES[provider] ?? [provider.charAt(0).toUpperCase() + provider.slice(1), ""];
  return { name, host: c.host && c.host !== own ? c.host : "", local: false };
}

export type ProjectNow = { project: ProjectTasks; now: Now | null };
type Where = { projectId: string; projectBase: string; projectName: string; taskId: string; title: string }; // projectBase: what a task tab names its project by

const time = (iso: string) => Date.parse(iso) || 0;

// What needs a person, across projects. The list is the server's
// (needs_attention): by urgency, then newest first, a budget wait last. A
// server older than it gets olderServerAttention.
export type AttentionKind = "run_died" | "question" | "server_down" | "blocked" | "stalled" | "looping" | "ci" | "other" | "budget";
// taskId is "" for a run that died: it opens the folder.
export type Attention = Where & { projectRoot: string; kind: AttentionKind; detail: string; resetAt?: string; at: string };
const REASON: Record<AttentionKind, ShownReason> = {
  run_died: "run_died",
  question: "question",
  server_down: "server_down",
  blocked: "blocked",
  stalled: "stalled",
  looping: "looping",
  ci: "ci_failing",
  other: "other",
  budget: "budget_wait",
};
const KIND = Object.fromEntries(Object.entries(REASON).map(([kind, reason]) => [reason, kind])) as Record<ShownReason, AttentionKind>;

const at = (p: ProjectTasks) => ({ projectId: p.project_id, projectBase: projectBase(p), projectName: p.project_name || p.project_id, projectRoot: p.root });

function serverAttention(p: ProjectTasks, now: Now | null, items: NeedsAttentionItem[]): Attention[] {
  return items.map((i) => {
    const wait = i.reason === "budget_wait" ? now?.waiting_for_budget?.find((w) => w.task_id === i.task_id) : undefined;
    return {
      ...at(p),
      kind: KIND[shownReason(i.reason)],
      taskId: i.task_id,
      title: i.title || i.task_id,
      // A budget wait's detail is its provider, which the list does not say.
      detail: i.reason === "budget_wait" ? (wait?.provider ?? "") : i.detail,
      at: i.since,
      ...(wait?.reset_at ? { resetAt: wait.reset_at } : {}),
    };
  });
}

// Fallback for older servers: the blocked tasks with their reason, agents gone
// silent or repeating themselves, PRs whose CI failed on a task not done, and tasks held for a
// provider's budget. A task is listed once, by the first of those that applies
// (a reason says more than a CI reading).
function olderServerAttention(p: ProjectTasks, now: Now | null): Attention[] {
  const out: Attention[] = [];
  const tasks = new Map(p.tasks.map((x) => [x.id, x]));
  const seen = new Set<string>();
  const add = (kind: AttentionKind, taskId: string, title: string, detail: string, since: string, resetAt?: string) => {
    if (seen.has(taskId)) return;
    seen.add(taskId);
    const tk = tasks.get(taskId);
    out.push({
      ...at(p),
      kind,
      taskId,
      title: title || tk?.title || taskId,
      detail,
      at: since || tk?.last_updated || "",
      ...(resetAt ? { resetAt } : {}),
    });
  };
  for (const b of now?.attention ?? []) add("blocked", b.task_id, b.title, b.reason ?? "", b.blocked_at ?? "");
  for (const d of now?.working ?? []) if (d.stalled) add("stalled", d.task_id, d.title, "", d.started_at);
  for (const d of now?.working ?? []) if (d.looping) add("looping", d.task_id, d.title, "", d.started_at);
  for (const x of p.tasks) if (x.ci_status === "failure" && x.status !== "done") add("ci", x.id, x.title, "", x.last_updated);
  for (const w of now?.waiting_for_budget ?? []) add("budget", w.task_id, "", w.provider, "", w.reset_at);
  return out;
}

// The server's list for a project: /api/now's, else the one its portfolio row
// brought, which is at hand before /api/now answers or when it fails.
const listOf = ({ project, now }: ProjectNow): NeedsAttention | undefined => now?.needs_attention ?? project.needs_attention;

export function needsAttention(list: ProjectNow[]): Attention[] {
  const out = list.flatMap((x) => {
    const served = listOf(x);
    return served ? serverAttention(x.project, x.now, served.items) : olderServerAttention(x.project, x.now);
  });
  const served = list.some(listOf);
  return out.sort((a, b) => (served ? byUrgency(REASON[a.kind], REASON[b.kind]) : 0) || newestFirst(a.at, b.at));
}

// How many items the server's cap left out, across projects.
export const attentionHidden = (list: ProjectNow[]): number =>
  list.reduce((n, x) => {
    const served = listOf(x);
    return n + (served ? served.total - served.items.length : 0);
  }, 0);

// The projects whose last run ended stuck or failed with work left: with nothing
// on the list, nothing goes on there until a person starts a run again. The
// notice of that end reads the same reason (desktop/notices.go), which an older
// server does not give.
export const unfinishedRuns = (list: ProjectNow[]): ProjectTasks[] =>
  list.flatMap(({ project: p, now }) => {
    const end = (now ? now.run : p.run)?.end_reason;
    const left = now?.summary ? now.summary.done < now.summary.total : p.tasks.some((x) => x.status !== "done");
    return (end === "stuck" || end === "failed") && left ? [p] : [];
  });

// The agents at work across projects, newest first. A stalled or looping one
// that Needs attention shows is there instead.
export type Working = Where & { model: string; handover?: Handover | null; provider: string; attempt: number; maxAttempts: number; startedAt: string };
export function workingNow(list: ProjectNow[]): Working[] {
  // A paused server's item is not about the agent of the task that found it.
  const shown = new Set(needsAttention(list).flatMap((a) => (a.kind === "server_down" ? [] : [`${a.projectBase}/${a.taskId}`])));
  return list
    .flatMap(({ project: p, now }) =>
      (now?.working ?? [])
        .filter((d) => !((d.stalled || d.looping) && shown.has(`${projectBase(p)}/${d.task_id}`)))
        .map((d) => ({
          projectId: p.project_id,
          projectBase: projectBase(p),
          projectName: p.project_name || p.project_id,
          taskId: d.task_id,
          title: d.title || d.task_id,
          provider: d.provider,
          model: d.model,
          handover: d.handover,
          attempt: d.attempt,
          maxAttempts: d.max_attempts,
          startedAt: d.started_at,
        })),
    )
    .sort((a, b) => time(b.startedAt) - time(a.startedAt));
}

// The conversations to offer: the busy ones first, then the sidebar's order
// (chatOrder), at most `max`.
// ponytail: a Conversation (chat.ts) carries no time, so "recent" is the
// sidebar's order; a last-activity timestamp on it would sort by recency.
export function homeConversations<C extends { id: string; busy: boolean }>(all: C[], order: string[], max = 5): C[] {
  const rank = new Map(order.map((id, i) => [id, i]));
  const pos = (c: C) => rank.get(c.id) ?? order.length;
  return [...all].sort((a, b) => Number(b.busy) - Number(a.busy) || pos(a) - pos(b)).slice(0, max);
}

// Each provider's 5-hour and weekly windows as whole percents, those two only
// and in that order; a provider with neither is left out unless it is paused
// (`orch provider disable`), which is worth saying.
export type QuotaChip = { backend: string; disabled: boolean; windows: { window: "five_hour" | "seven_day"; pct: number }[] };
const WINDOWS = ["five_hour", "seven_day"] as const;
export function quotaChips(quotas: Quota[]): QuotaChip[] {
  return quotas
    .map((q) => ({
      backend: q.backend,
      disabled: q.disabled,
      windows: WINDOWS.flatMap((name) => {
        const w = q.windows.find((x) => x.window === name);
        return w ? [{ window: name, pct: Math.round(w.utilization * 100) }] : [];
      }),
    }))
    .filter((c) => c.windows.length > 0 || c.disabled);
}

// What the middle of the window shows. The first-run landing stands in only
// for the empty middle and for Settings (but its Servers section, how someone
// with no folder starts), and only while the window has no folder at all once
// the projects are read: a server folder counts, so someone who works only on
// a server is past the first run. An open tab always shows what it holds: a
// file of a server folder opened with no folder on this Mac is that file.
export type Middle = "landing" | "settings" | "home" | "tab";
export function middleView(o: { loaded: boolean; folders: number; tab: string | null; section: string }): Middle {
  const none = o.loaded && o.folders === 0;
  if (o.tab === "setup") return none && o.section !== "servers" ? "landing" : "settings";
  if (o.tab === null) return none ? "landing" : "home";
  return "tab";
}
