import { useState, type RefObject } from "react";
import { Bot, ChevronDown, ChevronRight, Folder, ListTodo, MessageSquare, MessageSquarePlus, PanelLeft, Plus, Search, Settings, Sparkles } from "lucide-react";
import { ago, canInitOrch, type ProjectTasks, type Task, type Workspace } from "../api";
import type { Conversation } from "../chat";
import { IconButton, ResizeHandle, StatusDot } from "./bits";

export type View = "home" | "tasks" | "agents" | "task" | "chat" | "new" | "file" | "init";
export type Selection = { project: string; task: string } | null;

type Props = {
  width: number;
  onResize: (e: React.PointerEvent<HTMLElement>) => void;
  workspaces: Workspace[];
  activeRoot: string;
  running: number;
  conversations: Conversation[];
  chatId: string;
  view: View;
  selected: Selection;
  query: string;
  searchRef: RefObject<HTMLInputElement>;
  onQuery: (q: string) => void;
  onView: (v: View) => void;
  onSelect: (s: Selection) => void;
  onConversation: (id: string) => void;
  onWorkspace: (root: string) => void;
  onInitOrch: (root: string) => void;
  onNewConversation: (projectId: string) => void;
  onToggle: () => void;
  onAdd: () => void;
  onSetup: () => void;
};

// The tasks a project shows: what matches the search, done ones folded
// away unless asked for (as Orca folds old worktrees).
export function visibleTasks(p: ProjectTasks, query: string, showDone: boolean): Task[] {
  const q = query.trim().toLowerCase();
  return p.tasks.filter(
    (t) =>
      (showDone || t.status !== "done") &&
      (!q || t.id.toLowerCase().includes(q) || t.title.toLowerCase().includes(q)),
  );
}

export function Sidebar(props: Props) {
  const { query, selected } = props;
  const [projectsOpen, setProjectsOpen] = useState(true);
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const [showDone, setShowDone] = useState<Set<string>>(new Set());
  const toggleIn = (set: Set<string>, id: string) => {
    const next = new Set(set);
    if (!next.delete(id)) next.add(id);
    return next;
  };

  return (
    <aside className="relative flex shrink-0 flex-col bg-sidebar" style={{ width: props.width }}>
      {/* title strip: the traffic lights sit in its first 80 px */}
      <div className="drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-2 pl-[80px] pr-2">
        <span className="text-[13px] font-semibold tracking-tight">orch</span>
        <IconButton label="Hide sidebar (⌘B)" onClick={props.onToggle}>
          <PanelLeft className="size-4" strokeWidth={1.75} />
        </IconButton>
      </div>

      <nav className="flex flex-col gap-0.5 px-2 pt-1 pb-1">
        <label className="flex items-center gap-2 rounded-md bg-white/5 px-2 py-1.5 text-fg/60 focus-within:bg-white/8">
          <Search className="size-4 shrink-0" strokeWidth={1.75} />
          <input
            ref={props.searchRef}
            value={query}
            onChange={(e) => props.onQuery(e.target.value)}
            placeholder="Search tasks"
            className="min-w-0 flex-1 bg-transparent text-[13px] font-medium tracking-tight text-fg outline-none placeholder:text-fg/50"
          />
          <span className="text-3xs text-fg/40">⌘K</span>
        </label>
        <NavItem icon={<ListTodo className="size-4" strokeWidth={1.75} />} label="Tasks" active={props.view === "tasks"} onClick={() => props.onView("tasks")} />
        <NavItem
          icon={<Bot className="size-4" strokeWidth={1.75} />}
          label="Agents"
          active={props.view === "agents"}
          onClick={() => props.onView("agents")}
          badge={props.running}
        />
      </nav>

      <div className="mx-2 mt-1 border-t border-line" />

      <div className="mt-1 flex h-8 items-center px-2">
        <button
          type="button"
          onClick={() => setProjectsOpen(!projectsOpen)}
          className="flex flex-1 items-center gap-1 text-xs font-semibold text-muted-fg/80 hover:text-fg"
        >
          {projectsOpen ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
          Projects
        </button>
        <IconButton label="Add folder (⌘O)" onClick={props.onAdd}>
          <Plus className="size-4" strokeWidth={1.75} />
        </IconButton>
      </div>

      <div className="flex-1 overflow-y-auto px-2 pb-2">
        {projectsOpen &&
          props.workspaces.map((w) => {
            const p = w.project;
            const open = !closed.has(w.root);
            const tasks = p ? visibleTasks(p, query, showDone.has(w.root)) : [];
            const doneHidden = !p || showDone.has(w.root) ? 0 : p.tasks.filter((t) => t.status === "done").length;
            const active = props.activeRoot === w.root;
            return (
              <div key={w.root} className="mb-1">
                <div className={`group flex h-7 items-center rounded-md pr-0.5 ${active ? "bg-white/5" : "hover:bg-white/5"}`}>
                  <button
                    type="button"
                    aria-label={open ? `Fold ${w.name}` : `Unfold ${w.name}`}
                    onClick={() => setClosed(toggleIn(closed, w.root))}
                    className="flex h-full items-center pl-2 text-muted-fg hover:text-fg"
                  >
                    {open ? <ChevronDown className="size-3 shrink-0" /> : <ChevronRight className="size-3 shrink-0" />}
                  </button>
                  <button
                    type="button"
                    title={w.reason && !w.reason.startsWith("no tasks.json") ? `${w.root}\n${w.reason}` : w.root}
                    onClick={() => {
                      // Picks the folder (its files show on the right) and
                      // unfolds it; only the chevron folds.
                      props.onWorkspace(w.root);
                      if (!open) setClosed(toggleIn(closed, w.root));
                    }}
                    className="flex h-full min-w-0 flex-1 items-center gap-2 pr-2 pl-1.5 text-left text-[13px] font-semibold"
                  >
                    <Folder className={`size-4 shrink-0 ${p ? "text-accent-soft" : "text-muted-fg"}`} strokeWidth={1.75} />
                    <span className="truncate">{w.name}</span>
                    {p && p.blocked > 0 && <span className="ml-auto text-3xs tabular-nums text-red-400">{p.blocked} blocked</span>}
                  </button>
                  <span className="opacity-0 group-hover:opacity-100 focus-within:opacity-100">
                    <IconButton label="New conversation here" onClick={() => props.onNewConversation(w.root)}>
                      <MessageSquarePlus className="size-3.5" strokeWidth={1.75} />
                    </IconButton>
                  </span>
                </div>
                {open &&
                  props.conversations
                    .filter((c) => c.projectId === w.root)
                    .map((c) => (
                      <button
                        key={c.id}
                        type="button"
                        onClick={() => props.onConversation(c.id)}
                        className={`flex h-7 w-full items-center gap-2 rounded-md pr-2 pl-7 text-left ${
                          props.view === "chat" && props.chatId === c.id ? "bg-sidebar-accent text-fg" : "text-fg/80 hover:bg-white/5"
                        }`}
                      >
                        <MessageSquare className="size-3.5 shrink-0 text-accent-soft" strokeWidth={1.75} />
                        <span className="truncate text-[13px]">{c.title || "New conversation"}</span>
                        {c.busy && <span className="ml-auto size-1.5 shrink-0 animate-pulse rounded-full bg-yellow-500" />}
                      </button>
                    ))}
                {open && p &&
                  tasks.map((t) => (
                    <TaskRow
                      key={t.id}
                      task={t}
                      active={selected?.project === p.project_id && selected.task === t.id}
                      onClick={() => props.onSelect({ project: p.project_id, task: t.id })}
                    />
                  ))}
                {open && doneHidden > 0 && (
                  <button
                    type="button"
                    onClick={() => setShowDone(toggleIn(showDone, w.root))}
                    className="flex h-6 w-full items-center gap-1 rounded-sm pl-7 text-2xs text-muted-fg/70 hover:text-fg"
                  >
                    <ChevronRight className="size-3" /> {doneHidden} done hidden
                  </button>
                )}
                {open && canInitOrch(w) && (
                  <button
                    type="button"
                    onClick={() => props.onInitOrch(w.root)}
                    className="flex h-6 w-full items-center gap-1.5 rounded-sm pl-7 text-2xs text-accent-soft/80 hover:text-accent-soft"
                  >
                    <Sparkles className="size-3" /> Set up orch here
                  </button>
                )}
                {open && !p && props.conversations.every((c) => c.projectId !== w.root) && (
                  <button
                    type="button"
                    onClick={() => props.onNewConversation(w.root)}
                    className="flex h-6 w-full items-center gap-1.5 rounded-sm pl-7 text-2xs text-muted-fg/70 hover:text-fg"
                  >
                    <MessageSquarePlus className="size-3" /> Start a conversation
                  </button>
                )}
              </div>
            );
          })}
      </div>

      <div className="flex h-9 shrink-0 items-center border-t border-line px-2">
        <IconButton label="Manage folders" onClick={props.onSetup}>
          <Settings className="size-4" strokeWidth={1.75} />
        </IconButton>
      </div>

      <ResizeHandle side="left" onPointerDown={props.onResize} />
    </aside>
  );
}

function NavItem({ icon, label, active, onClick, badge }: { icon: React.ReactNode; label: string; active: boolean; onClick: () => void; badge?: number }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`flex items-center gap-2 rounded-md px-2 py-1.5 text-[13px] font-medium tracking-tight ${
        active ? "bg-sidebar-accent text-fg" : "text-fg/60 hover:bg-white/8 hover:text-fg"
      }`}
    >
      <span className={active ? "" : "opacity-70"}>{icon}</span>
      {label}
      {badge ? (
        <span className="ml-auto flex items-center gap-1 text-[10px] tabular-nums text-fg/55">
          <span className="size-1.5 rounded-full bg-yellow-500" />
          {badge}
        </span>
      ) : null}
    </button>
  );
}

function TaskRow({ task, active, onClick }: { task: Task; active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={`group flex w-full flex-col rounded-md py-1 pr-2 pl-3 text-left ${active ? "bg-sidebar-accent" : "hover:bg-white/5"}`}
    >
      <span className="flex h-5 w-full items-center gap-2">
        <StatusDot status={task.status} />
        <span className={`truncate text-[13px] ${active ? "text-fg" : "text-fg/80"}`}>{task.title || task.id}</span>
        <span className="ml-auto shrink-0 text-[10px] tabular-nums text-muted-fg/70">{ago(task.last_updated)}</span>
      </span>
      {task.status === "in-progress" && (
        <span className="flex h-5 items-center gap-1.5 pl-5 text-[11px] text-muted-fg">
          <Bot className="size-3 text-accent-soft" />
          <span className="font-medium text-fg/70">{task.id}</span>
          {task.model && <span className="max-w-24 truncate font-mono text-3xs">{task.model}</span>}
        </span>
      )}
    </button>
  );
}
