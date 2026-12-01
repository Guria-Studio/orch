import { useState } from "react";
import { Activity, FileText, FolderTree, GitCompare, PanelRight } from "lucide-react";
import type { Task } from "../api";
import { IconButton, ResizeHandle } from "./bits";
import { FileTree } from "./Files";

type Tab = "files" | "details" | "changes" | "activity";

const tabs: { id: Tab; label: string; icon: typeof FileText }[] = [
  { id: "files", label: "Files", icon: FolderTree },
  { id: "details", label: "Details", icon: FileText },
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
  root,
  rootName,
  openFile,
  onOpenFile,
  onToggle,
}: {
  width: number;
  onResize: (e: React.PointerEvent<HTMLElement>) => void;
  task: Task | null;
  root: string;
  rootName: string;
  openFile: string;
  onOpenFile: (path: string) => void;
  onToggle: () => void;
}) {
  const [tab, setTab] = useState<Tab>("files");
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
          <Details task={task} />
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

function Details({ task }: { task: Task }) {
  return (
    <div className="space-y-5 p-4 text-[13px] select-text">
      <Section title="Files">
        {task.files.length ? (
          task.files.map((f) => (
            <div key={f} className="truncate font-mono text-2xs text-fg/80" title={f}>
              {f}
            </div>
          ))
        ) : (
          <None />
        )}
      </Section>
      <Section title="Depends on">
        {task.dependencies.length ? <div className="font-mono text-2xs text-fg/80">{task.dependencies.join(", ")}</div> : <None />}
      </Section>
      {task.pr_url && (
        <Section title="Pull request">
          <a href={task.pr_url} target="_blank" rel="noreferrer" className="break-all text-2xs text-accent-soft hover:underline">
            {task.pr_url}
          </a>
        </Section>
      )}
    </div>
  );
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section>
      <h3 className="mb-1.5 text-xs font-semibold text-muted-fg/80">{title}</h3>
      <div className="space-y-1">{children}</div>
    </section>
  );
}

function None() {
  return <div className="text-2xs text-muted-fg/60">none</div>;
}
