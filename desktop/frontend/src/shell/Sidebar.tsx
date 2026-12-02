import { useState, type RefObject } from "react";
import { Bot, ChevronDown, ChevronRight, Folder, ListTodo, MessageSquare, MessageSquarePlus, PanelLeft, Plus, Search, Settings, Sparkles } from "lucide-react";
import { canInitOrch, type Workspace } from "../api";
import type { Conversation } from "../chat";
import { IconButton, ResizeHandle } from "./bits";
import { Usage } from "./Usage";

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
  query: string;
  searchRef: RefObject<HTMLInputElement>;
  onQuery: (q: string) => void;
  onView: (v: View) => void;
  onConversation: (id: string) => void;
  onWorkspace: (root: string) => void;
  onInitOrch: (root: string) => void;
  onNewConversation: (projectId: string) => void;
  onToggle: () => void;
  onAdd: () => void;
  onSetup: () => void;
};

// The conversations a folder lists: what matches the search (by title).
export function folderChats(conversations: Conversation[], root: string, query: string): Conversation[] {
  const q = query.trim().toLowerCase();
  return conversations.filter((c) => c.projectId === root && (!q || (c.title || "new conversation").toLowerCase().includes(q)));
}

export function Sidebar(props: Props) {
  const { query } = props;
  const q = query.trim().toLowerCase();
  const [projectsOpen, setProjectsOpen] = useState(true);
  const [closed, setClosed] = useState<Set<string>>(new Set());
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
            placeholder="Search folders and chats"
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
            const chats = folderChats(props.conversations, w.root, query);
            const allChats = props.conversations.filter((c) => c.projectId === w.root);
            // A search hides a folder whose name and chats all miss it.
            if (q && !w.name.toLowerCase().includes(q) && chats.length === 0) return null;
            const open = !closed.has(w.root) || (q !== "" && chats.length > 0);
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
                    {allChats.length > 0 && (
                      <span className="ml-auto flex shrink-0 items-center gap-1 text-[10px] font-normal tabular-nums text-muted-fg" title={`${allChats.length} open conversation(s)`}>
                        {allChats.some((c) => c.busy) && <span className="size-1.5 animate-pulse rounded-full bg-yellow-500" />}
                        <MessageSquare className="size-3" strokeWidth={1.75} />
                        {allChats.length}
                      </span>
                    )}
                  </button>
                  <span className="opacity-0 group-hover:opacity-100 focus-within:opacity-100">
                    <IconButton label="New conversation here" onClick={() => props.onNewConversation(w.root)}>
                      <MessageSquarePlus className="size-3.5" strokeWidth={1.75} />
                    </IconButton>
                  </span>
                </div>
                {open &&
                  chats.map((c) => (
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
                {open && canInitOrch(w) && (
                  <button
                    type="button"
                    onClick={() => props.onInitOrch(w.root)}
                    className="flex h-6 w-full items-center gap-1.5 rounded-sm pl-7 text-2xs text-accent-soft/80 hover:text-accent-soft"
                  >
                    <Sparkles className="size-3" /> Set up orch here
                  </button>
                )}
                {open && allChats.length === 0 && !q && (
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
        <IconButton label="Settings (⌘,)" onClick={props.onSetup}>
          <Settings className="size-4" strokeWidth={1.75} />
        </IconButton>
        <span className="ml-auto" />
        <Usage projectIds={props.workspaces.flatMap((w) => (w.project ? [w.project.project_id] : []))} />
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
