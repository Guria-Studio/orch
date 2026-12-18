import { ChevronDown, ChevronRight, GitBranch, Home } from "lucide-react";
import { useT } from "../i18n";
import type { PRSummary } from "../models";
import type { SidebarRow as Row } from "../sidebarModel";
import { AgentGlyphs } from "./AgentGlyphs";
import { PRBadge } from "./PRBadge";

type Props = {
  row: Row;
  active: boolean;
  expanded?: boolean;
  onToggle?: () => void;
  onOpen: () => void;
  onOpenTerminal: () => void;
  // The checkout row's PR note: the forge's state and its detail.
  prState?: PRSummary["state"];
  prDetail?: string;
};

// One row of the project tree: a project's checkout (a worktree row comes with
// F14). Click opens its folder as the active root; the chevron, when the row
// folds, lists its conversations. Skeleton: F13.3 fills the relative time, the
// idle look and the context menu (Open, Open terminal, Open pull request).
export function SidebarRow({ row, active, expanded, onToggle, onOpen, prState, prDetail }: Props) {
  const t = useT();
  const Icon = row.kind === "checkout" ? Home : GitBranch;
  return (
    <div
      data-row={row.key}
      tabIndex={-1}
      aria-expanded={onToggle ? expanded === true : undefined}
      aria-current={active ? "true" : undefined}
      className={`group flex h-7 items-center rounded-md pr-1 ${active ? "bg-sidebar-accent text-fg" : "text-fg/80 hover:bg-white/5"}`}
    >
      {onToggle ? (
        <button
          type="button"
          data-row-toggle
          tabIndex={-1}
          aria-label={t(expanded ? "shell.sidebar.fold" : "shell.sidebar.unfold", { name: row.branch || row.root })}
          onClick={onToggle}
          className="flex h-full items-center pl-6 text-muted-fg hover:text-fg"
        >
          {expanded ? <ChevronDown className="size-3 shrink-0" /> : <ChevronRight className="size-3 shrink-0" />}
        </button>
      ) : (
        <span className="pl-6" />
      )}
      <button type="button" onClick={onOpen} className="flex h-full min-w-0 flex-1 items-center gap-2 pr-1 pl-1.5 text-left text-[13px]">
        <Icon className="size-3.5 shrink-0 text-muted-fg" strokeWidth={1.75} />
        <span className="truncate">{row.branch || "—"}</span>
      </button>
      <AgentGlyphs agents={row.agents} />
      <PRBadge prs={row.prs} state={prState} detail={prDetail} />
    </div>
  );
}
