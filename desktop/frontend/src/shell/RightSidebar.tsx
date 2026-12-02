import { useEffect, useState } from "react";
import { Activity, FileText, FolderTree, GitCompare, PanelRight } from "lucide-react";
import type { ProjectTasks, Task } from "../api";
import { IconButton, ResizeHandle } from "./bits";
import { FileTree } from "./Files";
import { TaskProperties } from "./TaskPage";

type Tab = "files" | "details" | "changes" | "activity";

const tabs: { id: Tab; label: string; icon: typeof FileText }[] = [
  { id: "files", label: "Files", icon: FolderTree },
  { id: "details", label: "Properties", icon: FileText },
  { id: "changes", label: "Changes", icon: GitCompare },
  { id: "activity", label: "Activity", icon: Activity },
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
  onToggle: () => void;
}) {
  const [tab, setTab] = useState<Tab>("files");
  // Opening a task shows its details; leaving it goes back to the files.
  const taskId = task?.id ?? "";
  useEffect(() => setTab(taskId ? "details" : "files"), [taskId]);
  return (
    <aside className="relative flex shrink-0 flex-col border-l border-line bg-card" style={{ width }}>
      <div className="drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-1 border-b border-line px-2">
        {tabs.map(({ id, label, icon: Icon }) => (
          <IconButton key={id} label={label} active={tab === id} onClick={() => setTab(id)}>
            <Icon className="size-4" strokeWidth={1.75} />
          </IconButton>
        ))}
        <span className="ml-auto" />
        <IconButton label="Hide panel (⌥⌘B)" onClick={onToggle}>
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
              <FileTree root={root} selected={openFile} onOpen={onOpenFile} />
            </>
          ) : (
            <Empty>Select a folder in the sidebar to browse its files</Empty>
          )
        ) : !task ? (
          <Empty>Select a task to see its details</Empty>
        ) : tab === "details" ? (
          project ? <TaskProperties project={project} task={task} onOpenTask={onOpenTask} onChanged={onChanged} /> : null
        ) : (
          <Empty>{tab === "changes" ? "The task's diff" : "The task's activity"} lands in a later phase</Empty>
        )}
      </div>
      <ResizeHandle side="right" onPointerDown={onResize} />
    </aside>
  );
}

function Empty({ children }: { children: React.ReactNode }) {
  return <div className="flex h-full items-center justify-center px-4 text-center text-xs text-muted-fg">{children}</div>;
}
