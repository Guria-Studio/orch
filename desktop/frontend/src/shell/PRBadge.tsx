import { GitPullRequest } from "lucide-react";
import type { RowPR } from "../sidebarModel";

// A row's open pull requests: an icon and the count (docs/arch/005 C12).
// Skeleton: F13.3 adds the click (one PR opens, several open a menu) and the
// note a row shows when the forge cannot be read (`state`, `detail`).
export function PRBadge({ prs }: { prs: RowPR[]; state?: string; detail?: string }) {
  if (prs.length === 0) return null;
  return (
    <span className="flex shrink-0 items-center gap-0.5 text-[10px] tabular-nums text-muted-fg">
      <GitPullRequest className="size-3" strokeWidth={1.75} aria-hidden />
      {prs.length}
    </span>
  );
}
