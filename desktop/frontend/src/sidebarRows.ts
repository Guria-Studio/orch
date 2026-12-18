import type { Workspace } from "./api";
import type { FolderOverview } from "./models";
import type { SidebarInput, SidebarRow } from "./sidebarModel";

// Skeleton of the checkout row: its branch from the overview, nothing else yet
// (F13.3 fills the agents, the PRs and the last activity).
export function checkoutRow(w: Workspace, o: FolderOverview | undefined, _input: SidebarInput): SidebarRow {
  return {
    key: `checkout:${w.root}`,
    kind: "checkout",
    root: w.root,
    projectRoot: w.root,
    branch: o?.checkout?.branch ?? "",
    repo: o?.checkout?.repo ?? false,
    agents: [],
    prs: [],
    lastAt: "",
    idle: false,
  };
}
