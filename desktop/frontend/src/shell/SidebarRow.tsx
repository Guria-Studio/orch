import { ChevronDown, ChevronRight, Moon } from "lucide-react";
import { ago } from "../api";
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
  // The clock the relative time reads; the window's, so rows agree.
  now?: number;
};

// The row's leading icon (lucide's Home and GitBranch paths) drawn as a bare
// svg: a tree can hold hundreds of rows and lucide's wrapper roughly doubles
// the cost of each one (the sidebarScale guard, NFR-2).
function RowIcon({ checkout }: { checkout: boolean }) {
  return (
    <svg data-row-icon className="size-3.5 shrink-0 text-muted-fg" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.75} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {checkout ? (
        <>
          <path d="M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8" />
          <path d="M3 10a2 2 0 0 1 .709-1.528l7-5.999a2 2 0 0 1 2.582 0l7 5.999A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
        </>
      ) : (
        <>
          <line x1="6" x2="6" y1="3" y2="15" />
          <circle cx="18" cy="6" r="3" />
          <circle cx="6" cy="18" r="3" />
          <path d="M18 9a9 9 0 0 1-9 9" />
        </>
      )}
    </svg>
  );
}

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
      {onToggle ? (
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
      ) : (
        <span className="pl-6" />
      )}
      <button type="button" title={row.kind === "worktree" ? row.taskId : undefined} onClick={onOpen} className="flex h-full min-w-0 flex-1 items-center gap-2 pr-1 pl-1.5 text-left text-[13px]">
        <RowIcon checkout={row.kind === "checkout"} />
        {hasBranch ? <span className="truncate">{row.branch}</span> : <span className="truncate text-muted-fg italic">{t("rows.no_branch")}</span>}
      </button>
      {row.idle && (
        <span role="img" aria-label={t("rows.idle")} title={t("rows.idle")} className="flex shrink-0 items-center px-0.5 text-muted-fg">
          <Moon className="size-3" strokeWidth={1.75} aria-hidden />
        </span>
      )}
      <AgentGlyphs agents={row.agents} />
      <PRBadge prs={row.prs} state={prState} detail={prDetail} />
      {time !== "" && <span className="shrink-0 pl-1 text-[10px] tabular-nums text-muted-fg">{time}</span>}
    </div>
  );
}
