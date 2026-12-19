import { ChevronDown, ChevronRight, Moon } from "lucide-react";
import { ago } from "../api";
import { useT } from "../i18n";
import type { PRSummary } from "../models";
import type { SidebarRow as Row } from "../sidebarModel";
import { AgentGlyphs } from "./AgentGlyphs";
import { hasPRBadge, PRBadge } from "./PRBadge";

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
  // The clock the relative time reads; the window's, so rows agree.
  now?: number;
};

// One row of the project tree: a project's checkout (a worktree row comes with
// F14). Click opens its folder as the active root; the chevron, when the row
// folds, lists its conversations. An idle row is dimmed and carries the idle
// icon, so the state is a shape and a name, not opacity alone.
export function SidebarRow({ row, active, expanded, onToggle, onOpen, prState, prDetail, now }: Props) {
  const t = useT();
  const hasBranch = row.repo && row.branch !== "";
  const time = row.lastAt === "" ? "" : ago(row.lastAt, now ?? Date.now());
  return (
    <div
      data-row={row.key}
      tabIndex={-1}
      aria-current={active ? "true" : undefined}
      className={`group flex h-7 items-center rounded-md pr-1 ${active ? "bg-sidebar-accent text-fg" : "text-fg/80 hover:bg-white/5"} ${row.idle ? "opacity-60" : ""}`}
    >
      {onToggle && (
        <button
          type="button"
          data-row-toggle
          tabIndex={-1}
          aria-expanded={expanded === true}
          aria-label={t(expanded ? "shell.sidebar.fold" : "shell.sidebar.unfold", { name: row.branch || row.root })}
          onClick={onToggle}
          className="flex h-full items-center pl-6 text-muted-fg hover:text-fg"
        >
          {expanded ? <ChevronDown className="size-3 shrink-0" /> : <ChevronRight className="size-3 shrink-0" />}
        </button>
      )}
      {/* A tree holds hundreds of these rows (NFR-2), so the open button keeps
          them lean: it carries the indent when there is no chevron, and draws
          the home / branch icon itself as a CSS ::before (data-row-icon,
          index.css) instead of an <svg> per row. */}
      <button
        type="button"
        data-row-icon={row.kind}
        title={row.kind === "worktree" ? row.taskId : undefined}
        onClick={onOpen}
        className={`flex h-full min-w-0 flex-1 items-center gap-2 pr-1 text-left text-[13px] ${onToggle ? "pl-1.5" : "pl-7.5"}`}
      >
        {hasBranch ? <span className="truncate">{row.branch}</span> : <span className="truncate text-muted-fg italic">{t("rows.no_branch")}</span>}
      </button>
      {row.idle && (
        <span role="img" aria-label={t("rows.idle")} title={t("rows.idle")} className="flex shrink-0 items-center px-0.5 text-muted-fg">
          <Moon className="size-3" strokeWidth={1.75} aria-hidden />
        </span>
      )}
      {/* Mounted only when they draw something: most of 300 rows have neither (NFR-2). */}
      {row.agents.length > 0 && <AgentGlyphs agents={row.agents} />}
      {hasPRBadge(row.prs, prState) && <PRBadge prs={row.prs} state={prState} detail={prDetail} />}
      {time !== "" && <span className="shrink-0 pl-1 text-[10px] tabular-nums text-muted-fg">{time}</span>}
    </div>
  );
}
