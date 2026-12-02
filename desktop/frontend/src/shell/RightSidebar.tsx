import { useEffect, useState } from "react";
import { Activity, FileText, FolderTree, GitBranch, GitCompare, PanelRight } from "lucide-react";
import type { ProjectTasks, Task } from "../api";
import { IconButton, ResizeHandle } from "./bits";
import { useGitStatus } from "../gitStatus";
import { totalChanges } from "../scm";
import { FileTree } from "./Files";
import { SourceControl } from "./SourceControl";
import { TaskProperties } from "./TaskPage";
import { useT, type MessageKey } from "../i18n";

type Tab = "files" | "scm" | "details" | "changes" | "activity";

const tabs: { id: Tab; label: MessageKey; icon: typeof FileText }[] = [
  { id: "files", label: "shell.panel.files", icon: FolderTree },
  { id: "scm", label: "shell.panel.scm", icon: GitBranch },
  { id: "details", label: "shell.panel.details", icon: FileText },
  { id: "changes", label: "shell.panel.changes", icon: GitCompare },
  { id: "activity", label: "shell.panel.activity", icon: Activity },
];

// The panel beside the work, after Orca's: icon tabs on top; the active
// folder's files, or the selected task's facts. Changes and Activity fill in
// with the task API (F3).
export function RightSidebar({
  width,
  onResize,
  task,
  project,
  onOpenTask,
  onChanged,
  root,
  rootName,
  openFile,
  onOpenFile,
  onOpenBrowser,
  onOpenDiff,
  onToggle,
}: {
  width: number;
  onResize: (e: React.PointerEvent<HTMLElement>) => void;
  task: Task | null;
  project: ProjectTasks | null;
  onOpenTask: (id: string) => void;
  onChanged: () => void;
  root: string;
  rootName: string;
  openFile: string;
  onOpenFile: (path: string) => void;
  onOpenBrowser?: (path: string) => void;
  onOpenDiff?: (path: string, staged: boolean) => void;
  onToggle: () => void;
}) {
  const t = useT();
  const [tab, setTab] = useState<Tab>("files");
  // Opening a task shows its details; leaving it goes back to the files.
  const taskId = task?.id ?? "";
  useEffect(() => setTab(taskId ? "details" : "files"), [taskId]);
  const git = useGitStatus(root, tab === "scm");
  const changed = git.status?.isRepo ? totalChanges(git.status) : 0;
  return (
    <aside className="relative flex shrink-0 flex-col border-l border-line bg-card" style={{ width }}>
      <div className="drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-1 border-b border-line px-2">
        {tabs.map(({ id, label, icon: Icon }) => (
          <span key={id} className="relative">
            <IconButton label={id === "scm" && changed ? t("shell.panel.with_count", { label: t(label), count: changed }) : t(label)} active={tab === id} onClick={() => setTab(id)}>
              <Icon className="size-4" strokeWidth={1.75} />
            </IconButton>
            {id === "scm" && changed > 0 && (
              <span aria-hidden className="pointer-events-none absolute -right-0.5 -top-0.5 min-w-3.5 rounded-full bg-accent px-1 text-center text-[9px] leading-3.5 text-white">
                {changed > 99 ? "99+" : changed}
              </span>
            )}
          </span>
        ))}
        <span className="ml-auto" />
        <IconButton label={t("shell.hide_panel")} onClick={onToggle}>
          <PanelRight className="size-4" strokeWidth={1.75} />
        </IconButton>
      </div>
      <div className="flex-1 overflow-y-auto">
        {tab === "files" ? (
          root ? (
            <>
              <div className="truncate px-3 pt-2 text-xs font-semibold text-muted-fg/80" title={root}>
                {rootName}
              </div>
              <FileTree root={root} selected={openFile} onOpen={onOpenFile} onOpenBrowser={onOpenBrowser} />
            </>
          ) : (
            <Empty>{t("shell.panel.no_folder")}</Empty>
          )
        ) : tab === "scm" ? (
          <SourceControl root={root} status={git.status} error={git.error} refresh={git.refresh} onOpenDiff={(p, staged) => onOpenDiff?.(p, staged)} onOpenFile={onOpenFile} />
        ) : !task ? (
          <Empty>{t("shell.panel.no_task")}</Empty>
        ) : tab === "details" ? (
          project ? <TaskProperties project={project} task={task} onOpenTask={onOpenTask} onChanged={onChanged} /> : null
        ) : (
          <Empty>{t(tab === "changes" ? "shell.panel.later_changes" : "shell.panel.later_activity")}</Empty>
        )}
      </div>
      <ResizeHandle side="right" onPointerDown={onResize} />
    </aside>
  );
}

function Empty({ children }: { children: React.ReactNode }) {
  return <div className="flex h-full items-center justify-center px-4 text-center text-xs text-muted-fg">{children}</div>;
}
