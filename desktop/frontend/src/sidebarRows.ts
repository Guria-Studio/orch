import type { ProjectTasks, Task, Workspace } from "./api";
import { needsOperator } from "./attention";
import type { Conversation } from "./chat";
import type { FolderOverview } from "./models";
import { ACTIVE_WINDOW_MS } from "./sidebarModel";
import type { AgentGlyph, RowPR, SidebarInput, SidebarRow } from "./sidebarModel";

// The `at` of the last item that carries one (agent items do), in ms; 0 when none.
function lastItemAt(c: Conversation): number {
  for (let i = c.items.length - 1; i >= 0; i--) {
    const at = (c.items[i] as { at?: number }).at;
    if (typeof at === "number") return at;
  }
  return 0;
}

// One working chat glyph per busy conversation of the folder, by id.
function chatAgents(convs: Conversation[]): AgentGlyph[] {
  return convs
    .filter((c) => c.busy)
    .sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
    .map((c) => ({
      key: `chat:${c.id}`,
      kind: "chat" as const,
      brand: c.agentId ?? c.agent, // the id brandFor reads
      label: c.title,
      working: true,
      attention: null,
      conversationId: c.id,
    }));
}

// The glyph of a task whose agent is working or waiting on the person: in
// progress (working, stalled or looping flagged) or waiting on a question. Null otherwise.
function taskGlyph(t: Task, p: ProjectTasks | null): AgentGlyph | null {
  const attention = needsOperator(t, p);
  const working = t.status === "in-progress";
  if (!working && attention === null) return null;
  return {
    key: `task:${t.id}`,
    kind: "task",
    brand: (t.model ?? "").split("/")[0],
    label: t.title,
    working,
    attention,
    taskId: t.id,
  };
}

// The task's own pull request, for a listing the forge could not give.
function taskPR(t: Task | undefined, o: FolderOverview | undefined): RowPR[] {
  if (!t?.pr_url || (o?.prs?.state ?? "pending") === "ok") return [];
  if (t.status === "done" || t.merged_locally) return [];
  const n = Number.parseInt(t.pr_url.replace(/\/+$/, "").split("/").pop() ?? "", 10);
  return [{ number: Number.isNaN(n) ? 0 : n, url: t.pr_url, title: t.title, source: "task" }];
}

const millis = (s: string | undefined): number => {
  const n = s ? Date.parse(s) : NaN;
  return Number.isNaN(n) ? 0 : n;
};

// Open PRs whose head branch is the row's branch; none for a detached checkout.
function branchPRs(o: FolderOverview | undefined, branch: string): RowPR[] {
  if (!branch) return [];
  return (o?.prs?.open ?? [])
    .filter((p) => p.branch === branch)
    .map((p) => ({ number: p.number, url: p.url, title: p.title, source: "forge" as const }));
}

// The checkout row: branch, the busy conversations of the folder, the PRs of
// its branch, the last activity and whether it is idle (C10, D3, D10).
export function checkoutRow(w: Workspace, o: FolderOverview | undefined, input: SidebarInput): SidebarRow {
  const branch = o?.checkout?.branch ?? "";
  const convs = input.conversations.filter((c) => c.root === w.root);
  // A task with an agent to show and no worktree of its own (worktrees off).
  const onWorktree = new Set((o?.worktrees ?? []).map((t) => t.taskId));
  const tasks = (w.project?.tasks ?? [])
    .filter((t) => !onWorktree.has(t.id))
    .map((t) => taskGlyph(t, w.project))
    .filter((g): g is AgentGlyph => g !== null)
    .sort((a, b) => (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
  const agents = [...tasks, ...chatAgents(convs)];

  let last = 0;
  const head = o?.headAt ? Date.parse(o.headAt) : NaN;
  if (!Number.isNaN(head)) last = head;
  for (const c of convs) last = Math.max(last, lastItemAt(c));

  return {
    key: `checkout:${w.root}`,
    kind: "checkout",
    root: w.root,
    projectRoot: w.root,
    branch,
    repo: o?.checkout?.repo ?? false,
    agents,
    prs: branchPRs(o, branch),
    lastAt: last > 0 ? new Date(last).toISOString() : "",
    idle: agents.length === 0 && (last <= 0 || input.now - last > ACTIVE_WINDOW_MS),
  };
}

// One row per task worktree of an orch project, joined by task id with the
// project's tasks: agents (the task, busy chats rooted there), PRs, last
// activity and idle (C10, D9, D10). [] for a plain folder or no overview.
export function worktreeRows(w: Workspace, o: FolderOverview | undefined, input: SidebarInput): SidebarRow[] {
  if (!o?.orch) return [];
  const tasks = new Map((w.project?.tasks ?? []).map((t) => [t.id, t]));
  return (o.worktrees ?? []).map((wt) => {
    const task = tasks.get(wt.taskId);
    const convs = input.conversations.filter((c) => c.root === wt.root);
    const glyph = task ? taskGlyph(task, w.project) : null;
    const agents = [...(glyph ? [glyph] : []), ...chatAgents(convs)];

    const forge = branchPRs(o, wt.branch);
    const prs = [...forge, ...taskPR(task, o).filter((p) => !forge.some((f) => f.url === p.url))];

    let last = Math.max(millis(task?.last_updated), millis(wt.headAt));
    for (const c of convs) last = Math.max(last, lastItemAt(c));

    return {
      key: `worktree:${w.root}:${wt.root}`,
      kind: "worktree" as const,
      root: wt.root,
      projectRoot: w.root,
      branch: wt.branch,
      repo: true,
      taskId: wt.taskId,
      agents,
      prs,
      lastAt: last > 0 ? new Date(last).toISOString() : "",
      idle: agents.length === 0 && (last <= 0 || input.now - last > ACTIVE_WINDOW_MS),
    };
  });
}
