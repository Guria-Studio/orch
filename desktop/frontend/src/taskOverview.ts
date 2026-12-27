import type { Task, TaskComment } from "./api";
import { t, type MessageKey } from "./i18n";

// The right panel's project overview, with no task selected: how many tasks
// are where, and the tasks by status, filtered. Pure: the panel only draws it.

export type OverviewStatus = "in-progress" | "blocked" | "todo" | "done";
export type OverviewGroup = { status: OverviewStatus; tasks: Task[]; folded: boolean };
export type Overview = { counts: Record<OverviewStatus, number>; groups: OverviewGroup[] };

// The groups' order: what needs eyes first. Backlog waits like todo does.
const ORDER: OverviewStatus[] = ["in-progress", "blocked", "todo", "done"];
const bucket = (task: Task): OverviewStatus => (task.status === "backlog" ? "todo" : ORDER.includes(task.status as OverviewStatus) ? (task.status as OverviewStatus) : "todo");

// The counts are the whole project's; the groups hold what matches the query
// (id or title), in the project's order, empty ones left out, done folded.
export function overview(tasks: Task[], query: string): Overview {
  const q = query.trim().toLowerCase();
  const counts: Record<OverviewStatus, number> = { "in-progress": 0, blocked: 0, todo: 0, done: 0 };
  const by: Record<OverviewStatus, Task[]> = { "in-progress": [], blocked: [], todo: [], done: [] };
  for (const task of tasks) {
    const b = bucket(task);
    counts[b]++;
    if (!q || task.id.toLowerCase().includes(q) || task.title.toLowerCase().includes(q)) by[b].push(task);
  }
  return { counts, groups: ORDER.filter((s) => by[s].length).map((s) => ({ status: s, tasks: by[s], folded: s === "done" })) };
}

const SUMMARY_KEY: Record<OverviewStatus, MessageKey> = {
  "in-progress": "shell.overview.in_progress",
  blocked: "shell.overview.blocked",
  todo: "shell.overview.todo",
  done: "shell.overview.done",
};

// "3 in progress · 1 blocked · 8 to do · 12 done", zeros left out.
export function overviewSummary(counts: Record<OverviewStatus, number>): string {
  const parts = ORDER.filter((s) => counts[s] > 0).map((s) => t(SUMMARY_KEY[s], { count: counts[s] }));
  return parts.length ? parts.join(" · ") : t("shell.overview.empty");
}

// An operator's own words to the agent, not the task's account of itself.
export const NOTE_KINDS = new Set(["operator_note", "operator_answer", "permissions_allowed", "operator_decision"]);

// A task's comments that say something.
export const taskComments = (task: Task): TaskComment[] => (task.comments ?? []).filter((c) => typeof c.body === "string" && c.body.trim() !== "");

// Why a blocked task is blocked: the latest comment that is not an operator's note.
export function blockReason(task: Task): string | undefined {
  if (task.status !== "blocked") return undefined;
  const own = taskComments(task).filter((c) => !NOTE_KINDS.has(c.kind ?? ""));
  return own[own.length - 1]?.body;
}
