import type { MessageKey } from "./i18n";
import { projectBase, type AttentionReason, type NeedsAttention, type Project, type ProjectTasks, type Task } from "./api";

// docs/arch/005-orca-style-sidebar.md C6 and decision D9. Signatures from F12.1.
export type { AttentionReason } from "./api";
export type AttentionItem = { projectBase: string; projectName: string; projectRoot: string; taskId: string; title: string; reason: ShownReason; at: string; detail: string; more?: boolean }; // more: urgent items may be missing
export type OperatorReason = "question" | "stalled" | "looping";
// "other": a reason a newer server has and this app does not.
export type ShownReason = AttentionReason | "other";

// What needs a person is decided by the server (internal/project/attention.go),
// whose list each project carries. Its reasons, the most urgent first; one
// this app does not know goes last among the urgent ones.
const URGENCY: ShownReason[] = ["run_died", "question", "server_down", "blocked", "stalled", "looping", "ci_failing", "other", "budget_wait"];
export const byUrgency = (a: ShownReason, b: ShownReason): number => URGENCY.indexOf(a) - URGENCY.indexOf(b);
export const shownReason = (r: string): ShownReason => URGENCY.find((known) => known === r) ?? "other";

// A server_down detail is "<server> (<reason>): <routes>": the reason is a code,
// said here in words, the web page's. A text of another shape is shown as it is.
export function serverDownDetail(detail: string, t: (key: MessageKey) => string): string {
  const m = /^(\S+) \((down|key|failing)\): (.*)$/.exec(detail);
  return m ? `${m[1]} (${t(`agentsPanel.attention.server_reason.${m[2] as "down" | "key" | "failing"}`)}): ${m[3]}` : detail;
}

// Unparseable timestamps sort last, so a bad value never throws the order off.
const millis = (s: string): number => {
  const n = Date.parse(s);
  return Number.isNaN(n) ? Number.NEGATIVE_INFINITY : n;
};
export const newestFirst = (a: string, b: string): number => {
  const [x, y] = [millis(a), millis(b)];
  return x === y ? 0 : x > y ? -1 : 1;
};

// Whether the server's cut left out items that may be urgent. A budget wait
// sorts last, so a list holding one lost only waits.
const mayHideUrgent = (list: NeedsAttention) => list.total > list.items.length && !list.items.some((i) => i.reason === "budget_wait");

// Fallback for older servers, which send no list: the page's own rules for
// one task, by precedence question > stalled > looping > ci_failing.
function olderServerReason(t: Task): OperatorReason | "ci_failing" | null {
  if (t.status === "blocked" && t.question) return "question";
  if (t.status === "in-progress" && t.stalled) return "stalled";
  if (t.status === "in-progress" && t.looping) return "looping";
  return t.ci_status === "failure" && t.status !== "done" ? "ci_failing" : null;
}

// Why a task's agent needs the operator now: a question it is blocked on, or an
// agent that went silent (#533) or repeats itself. Null for everything else.
export function needsOperator(t: Task, p?: Pick<Project, "needs_attention"> | null): OperatorReason | null {
  const list = p?.needs_attention;
  // A paused server's item names the task that found it, and asks nothing of its agent.
  const item = list?.items.find((i) => i.task_id === t.id && i.reason !== "server_down");
  // A task the cut may have left out is read by the page's rules.
  const reason = item ? item.reason : !list || mayHideUrgent(list) ? olderServerReason(t) : null;
  return reason === "question" || reason === "stalled" || reason === "looping" ? reason : null;
}

// What needs a person across the projects. A budget wait is left out: it asks
// nothing of anyone. By urgency then newest first; newest first alone when
// every project is on an older server, as before.
export function railAttention(projects: ProjectTasks[]): AttentionItem[] {
  const items: AttentionItem[] = [];
  for (const p of projects) {
    const where = { projectBase: projectBase(p), projectName: p.project_name, projectRoot: p.root };
    if (p.needs_attention) {
      const more = mayHideUrgent(p.needs_attention) ? { more: true } : {};
      for (const i of p.needs_attention.items) {
        if (i.reason === "budget_wait") continue;
        items.push({ ...where, taskId: i.task_id, title: i.title, reason: shownReason(i.reason), at: i.since, detail: i.detail, ...more });
      }
      continue;
    }
    for (const t of p.tasks) {
      const reason = olderServerReason(t);
      if (reason !== null) items.push({ ...where, taskId: t.id, title: t.title, reason, at: t.last_updated, detail: "" });
    }
  }
  const served = projects.some((p) => p.needs_attention);
  return items.sort((a, b) => (served ? byUrgency(a.reason, b.reason) : 0) || newestFirst(a.at, b.at));
}
