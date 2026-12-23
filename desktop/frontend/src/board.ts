import type { Task, TaskStatus } from "./api";
import { t, type MessageKey } from "./i18n";
import { awaitingCI } from "./taskCard";
// The dashboard's own layered layout, shared rather than copied, so the
// window's graph and the dashboard's never drift apart.
import { layoutGraph, NODE_WIDTH } from "../../../web/src/lib/graphLayout";

// The kanban's columns, in the dashboard's order.
export const COLUMNS: { status: TaskStatus }[] = [{ status: "backlog" }, { status: "todo" }, { status: "in-progress" }, { status: "blocked" }, { status: "done" }];

const STATUS_KEY: Record<TaskStatus, MessageKey> = {
  backlog: "tasks.status.backlog",
  todo: "tasks.status.todo",
  "in-progress": "tasks.status.in_progress",
  blocked: "tasks.status.blocked",
  done: "tasks.status.done",
};

// A status's name in the window's language; an unknown one as it came.
export const statusLabel = (s: TaskStatus) => (STATUS_KEY[s] ? t(STATUS_KEY[s]) : s);

export function kanban(tasks: Task[]): Record<TaskStatus, Task[]> {
  const out = Object.fromEntries(COLUMNS.map((c) => [c.status, [] as Task[]])) as Record<TaskStatus, Task[]>;
  for (const t of tasks) (out[t.status] ?? out.backlog).push(t);
  return out;
}

// The kanban's columns that hold a task, in the board's order: an empty
// column is left out, as the overview leaves out an empty group, so the
// ones with work share the width.
export function visibleColumns(tasks: Task[]): { status: TaskStatus }[] {
  const cols = kanban(tasks);
  return COLUMNS.filter((c) => cols[c.status].length > 0);
}

export type Phase = { phase: number; tasks: Task[]; done: number };

// Tasks by phase, in phase order, each with how many are done.
export function phases(tasks: Task[]): Phase[] {
  const by = new Map<number, Task[]>();
  for (const t of tasks) by.set(t.phase, [...(by.get(t.phase) ?? []), t]);
  return [...by.entries()]
    .sort(([a], [b]) => a - b)
    .map(([phase, ts]) => ({ phase, tasks: ts, done: ts.filter((t) => t.status === "done").length }));
}

// Card and gap sizes of the dashboard's graph (web/src/pages/GraphPage.tsx).
export const CARD_W = 220;
export const CARD_H = 64; // two lines of title
const COL_GAP = 70;
const ROW_GAP = 24;
const LAYOUT_STEP = NODE_WIDTH + 32;

export type Drawing = {
  pos: Map<string, { x: number; y: number }>;
  edges: { source: string; target: string; d: string }[];
  width: number;
  height: number;
};

// The task graph left to right: a task one column after the deepest task it
// depends on. A dependency on a task not in the list draws no edge.
export function drawing(tasks: Task[]): Drawing {
  return drawGraph(
    tasks.map((t) => ({ id: t.id, label: t.title })),
    tasks.flatMap((t) => t.dependencies.map((d) => ({ source: d, target: t.id }))),
  );
}

// Any DAG in the task graph's cards and elbows (the CI view's jobs too): a
// link whose end is not a node draws no edge.
export function drawGraph(nodes: { id: string; label: string }[], links: { source: string; target: string }[]): Drawing {
  const ids = new Set(nodes.map((n) => n.id));
  const layout = layoutGraph(
    nodes,
    links.filter((l) => ids.has(l.source) && ids.has(l.target)),
  );
  const layers = [...new Set(layout.nodes.map((n) => n.y))].sort((a, b) => a - b);
  const pos = new Map(
    layout.nodes.map((n) => [n.id, { x: layers.indexOf(n.y) * (CARD_W + COL_GAP), y: Math.round((n.x / LAYOUT_STEP) * (CARD_H + ROW_GAP)) }]),
  );
  const edges = layout.edges.map((e) => {
    const s = pos.get(e.source)!;
    const d = pos.get(e.target)!;
    const x1 = s.x + CARD_W;
    const y1 = s.y + CARD_H / 2;
    const x2 = d.x;
    const y2 = d.y + CARD_H / 2;
    const mx = Math.round((x1 + x2) / 2);
    return { source: e.source, target: e.target, d: `M${x1},${y1} H${mx} V${y2} H${x2}` };
  });
  const width = Math.max(layers.length * (CARD_W + COL_GAP) - COL_GAP, CARD_W);
  const height = Math.max(CARD_H, ...[...pos.values()].map((p) => p.y + CARD_H));
  return { pos, edges, width, height };
}

// The list's tasks: what matches the search (id or title), done ones left
// out unless asked for — but not one still waiting on its PR's CI, which is
// not finished; most recently updated first.
export function filterTasks(tasks: Task[], query: string, showDone: boolean): Task[] {
  const q = query.trim().toLowerCase();
  return tasks
    .filter((t) => (showDone || t.status !== "done" || awaitingCI(t)) && (!q || t.id.toLowerCase().includes(q) || t.title.toLowerCase().includes(q)))
    .sort((a, b) => (Date.parse(b.last_updated) || 0) - (Date.parse(a.last_updated) || 0));
}
