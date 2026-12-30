import { useEffect, useState } from "react";
import { Activity, FileText, FolderTree, GitBranch, GitCompare, PanelRight, Search, SlidersHorizontal } from "lucide-react";
import type { ProjectTasks, Task } from "../api";
import { IconButton, ResizeHandle } from "./bits";
import { useGitStatus } from "../gitStatus";
import { totalChanges } from "../scm";
import { FileTree } from "./Files";
import type { Move } from "../fileTransfer";
import { SearchPanel } from "./SearchPanel";
import { ProjectSettings } from "./ProjectPanels";
import { SourceControl } from "./SourceControl";
import { TaskProperties } from "./TaskPage";
import { ProjectActivity, TaskActivity } from "./TaskActivity";
import { TaskChanges } from "./TaskChanges";
import { TaskOverview } from "./TaskOverview";
import { useT, type MessageKey } from "../i18n";
import { hostLabel, hostOf, placeText } from "../hosts";
import type { ServersState } from "../servers";
import { HostBadge } from "./HostBadge";

type Tab = "files" | "search" | "scm" | "details" | "changes" | "activity" | "config";

const tabs: { id: Tab; label: MessageKey; icon: typeof FileText }[] = [
  { id: "files", label: "shell.panel.files", icon: FolderTree },
  { id: "search", label: "nav.search.tab", icon: Search },
  { id: "scm", label: "shell.panel.scm", icon: GitBranch },
  { id: "details", label: "shell.panel.details", icon: FileText },
  { id: "changes", label: "shell.panel.changes", icon: GitCompare },
  { id: "activity", label: "shell.panel.activity", icon: Activity },
  { id: "config", label: "shell.panel.config", icon: SlidersHorizontal },
];

// The panel beside the work, after Orca's: icon tabs on top; the active
// folder's files, its git status and its orch configuration, and the selected task's properties, changes
// (its branch's diff, with Accept / Send back / Block) and activity. With no
// task selected, Properties is the project's task overview and Activity its
// latest events; `project` is then the active folder's project.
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
  onMoved,
  onOpenDiff,
  onToggle,
  focusSearch = 0,
  showScm = 0,
  showConfig,
  onConfigShown,
  servers,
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
  /** Items moved in the tree, so open tabs can follow them (F19.5). */
  onMoved?: (root: string, moves: Move[]) => void;
  onOpenDiff?: (path: string, staged: boolean) => void;
  onToggle: () => void;
  /** A counter: each bump (⇧⌘F) switches to the Search tab and focuses its query box. */
  focusSearch?: number;
  /** A counter: each bump (the footer's branch) switches to the Source Control tab. */
  showScm?: number;
  /** Opens Project settings at key; onConfigShown says the request is taken. */
  showConfig?: { key: string };
  onConfigShown?: () => void;
  /** What the "server" events say; names the folder's host in the Files header. */
  servers?: ServersState;
}) {
  const t = useT();
  const [tab, setTab] = useState<Tab>("files");
  // Opening a task shows its details; leaving it goes back to the files. It
  // runs first: a panel mounted by a bump (the footer opens it and asks for
  // Source Control in one go) must end on the tab it was asked for.
  const taskId = task?.id ?? "";
  useEffect(() => setTab(taskId ? "details" : "files"), [taskId]);
  useEffect(() => {
    if (focusSearch > 0) setTab("search");
  }, [focusSearch]);
  useEffect(() => {
    if (showScm > 0) setTab("scm");
  }, [showScm]);
  // The key still to be focused: the panel holds it until the values are there.
  const [focus, setFocus] = useState<{ key: string }>();
  useEffect(() => {
    if (!showConfig) return;
    setTab("config");
    setFocus(showConfig);
    onConfigShown?.();
    // onConfigShown is a new function on each render; the request says when.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [showConfig]);
  // Settings is orch's config.yaml: a folder orch was never set up in has none,
  // so the tab is not there, and leaving an orch folder leaves the tab too.
  const isOrch = project !== null;
  useEffect(() => {
    if (!isOrch) setTab((x) => (x === "config" ? "files" : x));
  }, [isOrch]);
  const git = useGitStatus(root, tab === "scm", servers);
  const changed = git.status?.isRepo ? totalChanges(git.status) : 0;
  return (
    <aside className="relative flex shrink-0 flex-col border-l border-line bg-card" style={{ width }}>
      {/* the tabs keep the left sidebar's 8 px rhythm, 12 px off the frame */}
      <div className="drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-1.5 border-b border-line pr-3 pl-2.5">
        {tabs.filter(({ id }) => id !== "config" || isOrch).map(({ id, label, icon: Icon }) => (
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
              <div className="truncate px-3 pt-2 text-xs font-semibold text-muted-fg/80" title={placeText(root)}>
                {rootName}
              </div>
              {servers && hostOf(root) !== "local" && (
                <div className="px-3 pt-1">
                  <HostBadge root={root} servers={servers} />
                </div>
              )}
              <FileTree root={root} selected={openFile} onOpen={onOpenFile} onOpenBrowser={onOpenBrowser} onMoved={onMoved} servers={servers} />
            </>
          ) : (
            <Empty>{t("shell.panel.no_folder")}</Empty>
          )
        ) : tab === "search" ? (
          <SearchPanel root={root} servers={servers?.servers}scopeLabel={rootName} focusSignal={focusSearch} onOpenFile={onOpenFile} />
        ) : tab === "scm" ? (
          <SourceControl root={root} server={hostOf(root) === "local" ? "" : hostLabel(hostOf(root), servers?.servers ?? [])} status={git.status} error={git.error} offline={git.offline}refresh={git.refresh} onOpenDiff={(p, staged) => onOpenDiff?.(p, staged)} onOpenFile={onOpenFile} />
        ) : tab === "config" ? (
          project && <ProjectSettings key={project.root} project={project} onOpenFile={onOpenFile} focus={focus} onFocused={() => setFocus(undefined)} />
        ) : !task || !project ? (
          tab === "details" ? (
            <TaskOverview project={project} onOpenTask={onOpenTask} />
          ) : tab === "activity" && project ? (
            <ProjectActivity project={project} onOpenTask={onOpenTask} />
          ) : (
            <Empty>{t(tab === "changes" ? "shell.changes.no_task" : "shell.panel.no_task")}</Empty>
          )
        ) : tab === "details" ? (
          <TaskProperties project={project} task={task} onOpenTask={onOpenTask} onChanged={onChanged} />
        ) : tab === "changes" ? (
          <TaskChanges key={task.id} project={project} task={task} onChanged={onChanged} />
        ) : (
          <div className="px-3 py-3">
            <TaskActivity key={task.id} project={project} task={task} compact />
          </div>
        )}
      </div>
      <ResizeHandle side="right" onPointerDown={onResize} />
    </aside>
  );
}

function Empty({ children }: { children: React.ReactNode }) {
  return <div className="flex h-full items-center justify-center px-4 text-center text-xs text-muted-fg">{children}</div>;
}
