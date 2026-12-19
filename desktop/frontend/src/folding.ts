import { hintDismissed } from "./hidingHint";
import { ACTIVE_WINDOW_MS, type Dismissal, type SidebarRow } from "./sidebarModel";
import type { ProjectHits } from "./sidebarSearch";

// Which worktree rows a project shows and which fold under "Hiding N worktrees"
// (docs/arch/005-orca-style-sidebar.md C10, D6). A row is active when an agent
// works on it or it moved within ACTIVE_WINDOW_MS; active rows and search hits
// stay visible, in their original order.
export function partitionWorktrees(
  rows: SidebarRow[],
  o: { now: number; expanded: boolean; dismissal?: Dismissal; hits?: ProjectHits },
): { visible: SidebarRow[]; hidden: SidebarRow[]; showHint: boolean } {
  if (o.expanded) return { visible: rows, hidden: [], showHint: false };
  const visible: SidebarRow[] = [];
  const hidden: SidebarRow[] = [];
  for (const row of rows) {
    const last = Date.parse(row.lastAt);
    // A row with no usable timestamp is never folded: hiding what we cannot date is worse than showing it.
    const active = row.agents.length > 0 || !Number.isFinite(last) || o.now - last <= ACTIVE_WINDOW_MS;
    (active || o.hits?.worktrees.has(row.root) ? visible : hidden).push(row);
  }
  const ids = (rs: SidebarRow[]) => rs.map((r) => r.taskId ?? r.root);
  const showHint = hidden.length > 0 && !hintDismissed(o.dismissal, ids(rows), ids(hidden));
  return { visible, hidden, showHint };
}
