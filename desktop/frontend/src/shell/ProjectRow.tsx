import type { ReactNode } from "react";
import { ChevronDown, ChevronRight, MessageSquarePlus, Sparkles, TriangleAlert, Workflow } from "lucide-react";
import { parseRoot } from "../hosts";
import { useT } from "../i18n";
import { warningText, type ProjectEntry } from "../sidebarModel";

const RING = "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

// A small button with its name as both accessible name and tooltip.
function RowButton({ label, onClick, children, className = "" }: { label: string; onClick: () => void; children: ReactNode; className?: string }) {
  return (
    <button type="button" aria-label={label} title={label} onClick={onClick} className={`flex size-6 items-center justify-center rounded-md text-muted-fg hover:bg-white/8 hover:text-fg ${RING} ${className}`}>
      {children}
    </button>
  );
}

// A project's header row in the tree: avatar, name, the orch marker or the
// warning badge, the fold chevron, and the hover / focus actions "New
// conversation here" and, for a plain folder, "Set up orch here"
// (docs/arch/005 C12, FR-6..FR-8).
export function ProjectRow({
  project,
  folded,
  onToggle,
  onNewConversation,
  onInitOrch,
}: {
  project: ProjectEntry;
  folded: boolean;
  onToggle: () => void;
  onNewConversation: () => void;
  onInitOrch: () => void;
}) {
  const t = useT();
  const warning = project.warning ? warningText(project.warning) : null;
  const where = project.host === "local" ? project.root : parseRoot(project.root).path; // a server folder's tooltip is its path there
  const orchLabel = t("projects.orch");
  return (
    <div data-row={`project:${project.root}`} tabIndex={-1} aria-expanded={!folded} className="group flex h-7 items-center rounded-md pr-0.5 hover:bg-white/5">
      <button
        type="button"
        data-row-toggle
        tabIndex={-1}
        aria-label={t(folded ? "shell.sidebar.unfold" : "shell.sidebar.fold", { name: project.name })}
        title={t(folded ? "shell.sidebar.unfold" : "shell.sidebar.fold", { name: project.name })}
        onClick={onToggle}
        className={`flex h-full items-center rounded pl-2 text-muted-fg hover:text-fg ${RING}`}
      >
        {folded ? <ChevronRight className="size-3 shrink-0" /> : <ChevronDown className="size-3 shrink-0" />}
      </button>
      <button type="button" title={where} onClick={onToggle} className={`flex h-full min-w-0 flex-1 items-center gap-2 rounded pr-2 pl-1.5 text-left text-[13px] font-semibold ${RING}`}>
        <span
          aria-hidden
          className="flex size-5 shrink-0 items-center justify-center rounded text-[10px] font-semibold text-white"
          style={{ backgroundColor: `hsl(${project.avatar.hue} 45% 38%)` }}
        >
          {project.avatar.initials}
        </span>
        <span className="truncate">{project.name}</span>
      </button>
      {project.orch && (
        <span role="img" aria-label={orchLabel} title={orchLabel} className="flex shrink-0 items-center px-1 text-accent-soft">
          <Workflow className="size-3" strokeWidth={1.75} aria-hidden />
        </span>
      )}
      {warning && (
        <button type="button" aria-label={t("projects.warning")} title={warning} onClick={onToggle} className={`flex size-5 shrink-0 items-center justify-center rounded text-amber-500 ${RING}`}>
          <TriangleAlert className="size-3.5" strokeWidth={1.75} aria-hidden />
        </button>
      )}
      <span className="flex opacity-0 group-hover:opacity-100 focus-within:opacity-100">
        {!project.orch && project.warning === null && (
          <RowButton label={t("tasks.set_up_here")} onClick={onInitOrch}>
            <Sparkles className="size-3.5" strokeWidth={1.75} />
          </RowButton>
        )}
        <RowButton label={t("shell.sidebar.new_here")} onClick={onNewConversation}>
          <MessageSquarePlus className="size-3.5" strokeWidth={1.75} />
        </RowButton>
      </span>
    </div>
  );
}
