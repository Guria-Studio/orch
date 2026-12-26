import type { Workspace } from "./api";
import type { OperatorReason } from "./attention";
import type { Conversation } from "./chat";
import { codedText } from "./coded";
import type { HostId } from "./hosts";
import type { FolderOverview, PRSummary } from "./models";
import { avatar } from "./avatar";
import { groupProjects } from "./sidebarHosts";
import { partitionWorktrees } from "./folding";
import { checkoutRow, worktreeRows } from "./sidebarRows";
import type { SearchHits } from "./sidebarSearch";
import type { Overviews } from "./sidebarSnapshot";
import type { ConnState, ServersState } from "./servers";

// What the project tree renders, built from the window's data in one place
// (docs/arch/005-orca-style-sidebar.md C10, decision D1). Pure.

export const ACTIVE_WINDOW_MS = 24 * 60 * 60 * 1000; // fixed (D7)

export type Avatar = { initials: string; hue: number };

export type AgentGlyph = {
  key: string;
  kind: "task" | "chat";
  brand: string; // brandFor id
  label: string;
  working: boolean;
  attention: OperatorReason | null;
  taskId?: string;
  conversationId?: string;
};

export type RowPR = { number: number; url: string; title: string; source: "forge" | "task" };

export type SidebarRow = {
  key: string;
  kind: "checkout" | "worktree";
  root: string;
  projectRoot: string;
  branch: string;
  repo: boolean;
  taskId?: string;
  agents: AgentGlyph[];
  prs: RowPR[];
  lastAt: string;
  idle: boolean;
};

export type ProjectEntry = {
  root: string;
  name: string;
  host: HostId;
  orch: boolean;
  // Either a coded message key (remote.offline, files.*) or a raw reason
  // text: show it with warningText(), never as is.
  warning: string | null;
  avatar: Avatar;
  checkout: SidebarRow;
  worktrees: SidebarRow[];
  hidden: SidebarRow[];
  showHint: boolean;
  conversations: string[];
  prState: PRSummary["state"];
  prDetail?: string;
};

export type HostGroupModel = { host: HostId; label: string; state?: ConnState; projects: ProjectEntry[]; stale: boolean; since?: string };

export type SidebarModel = { groups: HostGroupModel[] };

export type Dismissal = { seen: string[]; hidden: string[] }; // worktree task ids when × was pressed (D6)
export type Dismissals = Record<string /* project root */, Dismissal>;

export type SidebarInput = {
  workspaces: Workspace[];
  overviews: Overviews;
  conversations: Conversation[];
  servers: ServersState;
  hits: SearchHits | null;
  expanded: ReadonlySet<string>;
  dismissed: Dismissals;
  now: number;
  localLabel: string;
};

// The project row's warning as the person reads it: a coded message key
// (remote.offline, files.*) in the current language, a raw reason as it is.
export const warningText = (warning: string): string => codedText(warning, null, warning);

// The ids of a folder's conversations, newest first: by the last timestamp an
// item carries (agent items have one), ties by the store's order, later first.
function conversationIds(root: string, all: Conversation[]): string[] {
  const lastAt = (c: Conversation) => {
    for (let i = c.items.length - 1; i >= 0; i--) {
      const at = (c.items[i] as { at?: number }).at;
      if (typeof at === "number") return at;
    }
    return 0;
  };
  return all
    .filter((c) => c.projectId === root)
    .map((c, i) => ({ id: c.id, i, at: lastAt(c) }))
    .sort((a, b) => b.at - a.at || b.i - a.i)
    .map((x) => x.id);
}

export function buildSidebar(input: SidebarInput): SidebarModel {
  const byRoot = new Map(input.workspaces.map((w) => [w.root, w]));
  const groups = groupProjects(input).map((g) => ({
    ...g,
    projects: g.projects.map((p) => {
      const w: Workspace = byRoot.get(p.root) ?? { root: p.root, name: p.name, project: null };
      const o: FolderOverview | undefined = input.overviews.byRoot.get(p.root);
      const part = partitionWorktrees(worktreeRows(w, o, input), {
        now: input.now,
        expanded: input.expanded.has(p.root),
        dismissal: input.dismissed[p.root],
        hits: input.hits?.get(p.root),
      });
      return {
        ...p,
        avatar: avatar(p.name),
        checkout: checkoutRow(w, o, input),
        worktrees: part.visible,
        hidden: part.hidden,
        showHint: part.showHint,
        conversations: conversationIds(p.root, input.conversations),
        prState: o?.prs?.state ?? "pending",
        prDetail: o?.prs?.detail,
      };
    }),
  }));
  return { groups };
}
