import type { Dismissal, SidebarRow } from "./sidebarModel";
import type { ProjectHits } from "./sidebarSearch";

// Which worktree rows a project shows and which fold under "Hiding N worktrees"
// (docs/arch/005-orca-style-sidebar.md C10). Stub (F14.1): every row visible;
// F14.3 fills the folding.
export function partitionWorktrees(
  rows: SidebarRow[],
  _o: { now: number; expanded: boolean; dismissal?: Dismissal; hits?: ProjectHits },
): { visible: SidebarRow[]; hidden: SidebarRow[]; showHint: boolean } {
  return { visible: rows, hidden: [], showHint: false };
}
