import { groupByHost, hostOf } from "./hosts";
import type { ConnState } from "./servers";
import type { HostGroupModel, ProjectEntry, SidebarInput } from "./sidebarModel";

// Skeleton of the host grouping: "This Mac" first, then each server in the
// order its first folder appears; with a search, only the projects it hit.
// buildSidebar fills each project's avatar, checkout row and conversations;
// F13.2 fills the warnings and the stale state.
export function groupProjects(input: SidebarInput): HostGroupModel[] {
  const byRoot = new Map(input.workspaces.map((w) => [w.root, w]));
  const groups = groupByHost(
    input.workspaces.map((w) => w.root),
    input.servers.servers,
    input.localLabel,
  );
  return groups.flatMap((g) => {
    const projects: ProjectEntry[] = g.roots.flatMap((root) => {
      const w = byRoot.get(root);
      if (!w || (input.hits && !input.hits.has(root))) return [];
      return [
        {
          root,
          name: w.name,
          host: hostOf(root),
          orch: w.project !== null,
          warning: null,
          avatar: { initials: "", hue: 0 },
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
    const state = g.host === "local" ? undefined : (input.servers.servers.find((s) => s.id === g.host)?.state as ConnState | undefined);
    return [{ host: g.host, label: g.label, state, projects, stale: false }];
  });
}
