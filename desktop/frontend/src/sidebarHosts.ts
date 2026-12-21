import { avatar } from "./avatar";
import { groupByHost, hostOf } from "./hosts";
import type { ConnState } from "./servers";
import type { HostGroupModel, ProjectEntry, SidebarInput } from "./sidebarModel";

// The host grouping: "This Mac" first, then each server in the order its
// first folder appears; with a search, only the projects it hit, and a group
// left with none is dropped. buildSidebar fills the checkout row, worktrees and
// conversations; the avatar, the warning and the connection state are here.
export function groupProjects(input: SidebarInput): HostGroupModel[] {
  const byRoot = new Map(input.workspaces.map((w) => [w.root, w]));
  const groups = groupByHost(
    input.workspaces.map((w) => w.root),
    input.servers.servers,
    input.localLabel,
  );
  return groups.flatMap((g) => {
    const state = g.host === "local" ? undefined : (input.servers.servers.find((s) => s.id === g.host)?.state as ConnState | undefined);
    const projects: ProjectEntry[] = g.roots.flatMap((root) => {
      const w = byRoot.get(root);
      if (!w || (input.hits && !input.hits.has(root))) return [];
      const errorCode = input.overviews.byRoot.get(root)?.errorCode;
      const reason = w.reason && !w.reason.startsWith("no tasks.json") ? w.reason : null;
      const warning = state === "offline" ? "remote.offline" : errorCode ? errorCode : reason;
      return [
        {
          root,
          name: w.name,
          host: hostOf(root),
          orch: w.project !== null,
          warning,
          avatar: avatar(w.name),
          checkout: { key: `checkout:${root}`, kind: "checkout", root, projectRoot: root, branch: "", repo: false, agents: [], prs: [], lastAt: "", idle: false },
          worktrees: [],
          hidden: [],
          showHint: false,
          conversations: [],
          prState: "pending",
        },
      ];
    });
    if (projects.length === 0) return [];
    return [{ host: g.host, label: g.label, state, projects, stale: false }];
  });
}
