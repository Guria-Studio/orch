import type { Workspace } from "./api";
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
  const agents = chatAgents(convs);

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

// One row per task worktree of an orch project. Minimal body (F14.1): no agents,
// PRs or activity yet; F14.2 fills them. [] for a plain folder or no overview.
export function worktreeRows(w: Workspace, o: FolderOverview | undefined, _input: SidebarInput): SidebarRow[] {
  if (!o?.orch) return [];
  return (o.worktrees ?? []).map((t) => ({
    key: `worktree:${w.root}:${t.root}`,
    kind: "worktree" as const,
    root: t.root,
    projectRoot: w.root,
    branch: t.branch,
    repo: true,
    taskId: t.taskId,
    agents: [],
    prs: [],
    lastAt: "",
    idle: false,
  }));
}
