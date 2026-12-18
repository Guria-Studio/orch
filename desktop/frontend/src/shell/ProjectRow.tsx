import { ChevronDown, ChevronRight, Folder, MessageSquarePlus, Sparkles } from "lucide-react";
import { parseRoot } from "../hosts";
import { useT } from "../i18n";
import { warningText, type ProjectEntry } from "../sidebarModel";
import { IconButton } from "./bits";

// A project's header row in the tree: fold chevron, name, and the hover
// actions "New conversation here" and, for a plain folder, "Set up orch here".
// Skeleton: F13.2 fills the avatar, the orch marker and the warning badge.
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
  return (
    <div data-row={`project:${project.root}`} tabIndex={-1} aria-expanded={!folded} className="group flex h-7 items-center rounded-md pr-0.5 hover:bg-white/5">
      <button
        type="button"
        data-row-toggle
        tabIndex={-1}
        aria-label={t(folded ? "shell.sidebar.unfold" : "shell.sidebar.fold", { name: project.name })}
        onClick={onToggle}
        className="flex h-full items-center pl-2 text-muted-fg hover:text-fg"
      >
        {folded ? <ChevronRight className="size-3 shrink-0" /> : <ChevronDown className="size-3 shrink-0" />}
      </button>
      <button type="button" title={warning ? `${where}\n${warning}` : where} onClick={onToggle} className="flex h-full min-w-0 flex-1 items-center gap-2 pr-2 pl-1.5 text-left text-[13px] font-semibold">
        <Folder className={`size-4 shrink-0 ${project.orch ? "text-accent-soft" : "text-muted-fg"}`} strokeWidth={1.75} aria-hidden />
        <span className="truncate">{project.name}</span>
      </button>
      <span className="flex opacity-0 group-hover:opacity-100 focus-within:opacity-100">
        {!project.orch && project.warning === null && (
          <IconButton label={t("tasks.set_up_here")} onClick={onInitOrch}>
            <Sparkles className="size-3.5" strokeWidth={1.75} />
          </IconButton>
        )}
        <IconButton label={t("shell.sidebar.new_here")} onClick={onNewConversation}>
          <MessageSquarePlus className="size-3.5" strokeWidth={1.75} />
        </IconButton>
      </span>
    </div>
  );
}
