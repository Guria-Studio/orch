import { useState, type RefObject } from "react";
import { Bot, ChevronDown, ChevronRight, Folder, ListTodo, MessageSquare, MessageSquarePlus, Network, PanelLeft, Puzzle, Search, Settings, Sparkles } from "lucide-react";
import { canInitOrch, type Workspace } from "../api";
import type { Conversation } from "../chat";
import { OPEN_VAULT_SETTINGS_EVENT } from "../vault";
import { vaultDot, type VaultDotState } from "../vaultDot";
import { useVaultStatus } from "../vaultStatus";
import { IconButton, ResizeHandle } from "./bits";
import { ShareBadge } from "./Shares";
import { Usage } from "./Usage";
import { t as tr, useT } from "../i18n";
import { Worktrees } from "./Worktrees";
import { AddProjectMenu } from "./AddProject";
import { hostTone, type HostTone, type ServerInfo } from "../servers";
import { groupByHost, parseRoot, remoteRoots, type RemoteFolder } from "../hosts";
import type { TaskWorktree } from "../models";

export type View = "home" | "tasks" | "agents" | "skills" | "vault" | "task" | "chat" | "new" | "file" | "init";

const VAULT_DOT: Record<VaultDotState, string> = { ok: "bg-emerald-500", failing: "bg-amber-500", off: "bg-neutral-500/50" };
export type Selection = { project: string; task: string } | null;

type Props = {
  width: number;
  onResize: (e: React.PointerEvent<HTMLElement>) => void;
  workspaces: Workspace[];
  activeRoot: string;
  // The server folders this Mac added, and the servers they live on (for the
  // host labels). A server's folders stay listed while it is offline.
  remoteFolders?: readonly RemoteFolder[];
  servers?: ServerInfo[];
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
  onOpenWorktree: (projectRoot: string, wt: TaskWorktree) => void;
  onOpenTerminal: (root: string) => void;
  // Connects an offline server, from its status dot over its folders. The
  // servers themselves are managed in Settings > Servers.
  onConnectServer?: (id: string) => void;
  onNewConversation: (projectId: string) => void;
  onToggle: () => void;
  onSetup: () => void;
};

// The conversations a folder lists: what matches the search (by title).
export function folderChats(conversations: Conversation[], root: string, query: string): Conversation[] {
  const q = query.trim().toLowerCase();
  return conversations.filter((c) => c.projectId === root && (!q || (c.title || tr("shell.tab.new_conversation")).toLowerCase().includes(q)));
}

export function Sidebar(props: Props) {
  const t = useT();
  const { query } = props;
  const q = query.trim().toLowerCase();
  const [projectsOpen, setProjectsOpen] = useState(true);
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const vault = vaultDot(useVaultStatus());
  const toggleIn = (set: Set<string>, id: string) => {
    const next = new Set(set);
    if (!next.delete(id)) next.add(id);
    return next;
  };

  return (
    <aside className="relative flex shrink-0 flex-col bg-sidebar" style={{ width: props.width }}>
      {/* title strip: on macOS the traffic lights sit in its first
          --traffic-lights-w (index.css), centred on its height */}
      <div className="drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-2 pr-2 pl-[max(var(--traffic-lights-w),0.75rem)]">
        <span className="text-[13px] font-semibold tracking-tight">orch</span>
        <IconButton label={t("shell.hide_sidebar")} onClick={props.onToggle}>
          <PanelLeft className="size-4" strokeWidth={1.75} />
        </IconButton>
        {/* the window's own actions sit up here, as VS Code's view title bar does */}
        <span className="ml-auto" />
        <IconButton label={t("shell.sidebar.new_conversation")} onClick={() => props.onNewConversation("")}>
          <MessageSquarePlus className="size-4" strokeWidth={1.75} />
        </IconButton>
      </div>

      <nav className="flex flex-col gap-0.5 px-2 pt-1 pb-1">
        <label className="flex items-center gap-2 rounded-md bg-white/5 px-2 py-1.5 text-fg/60 focus-within:bg-white/8">
          <Search className="size-4 shrink-0" strokeWidth={1.75} />
          <input
            ref={props.searchRef}
            value={query}
            onChange={(e) => props.onQuery(e.target.value)}
            placeholder={t("shell.sidebar.search")}
            aria-label={t("shell.sidebar.search")}
            className="min-w-0 flex-1 bg-transparent text-[13px] font-medium tracking-tight text-fg outline-none placeholder:text-fg/50"
          />
          <span className="text-3xs text-fg/40">⌘K</span>
        </label>
        <NavItem icon={<ListTodo className="size-4" strokeWidth={1.75} />} label={t("shell.sidebar.tasks")} active={props.view === "tasks"} onClick={() => props.onView("tasks")} />
        <NavItem
          icon={<Bot className="size-4" strokeWidth={1.75} />}
          label={t("shell.sidebar.agents")}
          active={props.view === "agents"}
          onClick={() => props.onView("agents")}
          badge={props.running}
        />
        <NavItem icon={<Puzzle className="size-4" strokeWidth={1.75} />} label={t("shell.sidebar.skills")} active={props.view === "skills"} onClick={() => props.onView("skills")} />
        <NavItem
          icon={<Network className="size-4" strokeWidth={1.75} />}
          label={t("shell.sidebar.vault")}
          active={props.view === "vault"}
          // Not set up: Settings > NSD vault, not an empty graph tab.
          onClick={() => (vault.opensSettings ? window.dispatchEvent(new Event(OPEN_VAULT_SETTINGS_EVENT)) : props.onView("vault"))}
          title={vault.title}
          dot={VAULT_DOT[vault.state]}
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
          {t("shell.sidebar.projects")}
        </button>
        {/* the "Add project" menu: a folder, a git URL or a new one, here or on a server; ⌘O opens it */}
        <AddProjectMenu listen />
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
                    aria-label={t(open ? "shell.sidebar.fold" : "shell.sidebar.unfold", { name: w.name })}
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
                      <span className="ml-auto flex shrink-0 items-center gap-1 text-[10px] font-normal tabular-nums text-muted-fg" title={t("shell.sidebar.open_conversations", { count: allChats.length })}>
                        {allChats.some((c) => c.busy) && <span className="size-1.5 animate-pulse rounded-full bg-yellow-500" />}
                        <MessageSquare className="size-3" strokeWidth={1.75} />
                        {allChats.length}
                      </span>
                    )}
                  </button>
                  <span className="opacity-0 group-hover:opacity-100 focus-within:opacity-100">
                    <IconButton label={t("shell.sidebar.new_here")} onClick={() => props.onNewConversation(w.root)}>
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
                        <span className="truncate text-[13px]">{c.title || t("shell.tab.new_conversation")}</span>
                        {c.busy && <span className="ml-auto size-1.5 shrink-0 animate-pulse rounded-full bg-yellow-500" />}
                      </button>
                    ))}
                {open && p && <Worktrees root={w.root} onOpenWorktree={props.onOpenWorktree} onOpenTerminal={props.onOpenTerminal} />}
                {open && canInitOrch(w) && (
                  <button
                    type="button"
                    onClick={() => props.onInitOrch(w.root)}
                    className="flex h-6 w-full items-center gap-1.5 rounded-sm pl-7 text-2xs text-accent-soft/80 hover:text-accent-soft"
                  >
                    <Sparkles className="size-3" /> {t("tasks.set_up_here")}
                  </button>
                )}
                {open && allChats.length === 0 && !q && (
                  <button
                    type="button"
                    onClick={() => props.onNewConversation(w.root)}
                    className="flex h-6 w-full items-center gap-1.5 rounded-sm pl-7 text-2xs text-muted-fg/70 hover:text-fg"
                  >
                    <MessageSquarePlus className="size-3" /> {t("shell.sidebar.start_conversation")}
                  </button>
                )}
              </div>
            );
          })}
        {projectsOpen &&
          groupByHost(remoteRoots(props.remoteFolders ?? []), props.servers ?? [], t("remote.host.local")).map((g) => (
            <div key={g.host} className="mb-1" role="group" aria-label={g.label}>
              <div className="flex h-6 items-center gap-1.5 px-2 text-2xs font-semibold uppercase tracking-wide text-muted-fg/70">
                <span className="truncate">{g.label}</span>
                {g.host !== "local" && (
                  <HostStatus label={g.label} state={props.servers?.find((s) => s.id === g.host)?.state} onConnect={props.onConnectServer && (() => props.onConnectServer?.(g.host))} />
                )}
              </div>
              {g.roots.map((root) => {
                const { path } = parseRoot(root);
                const name = path.split("/").filter(Boolean).pop() ?? path;
                if (q && !name.toLowerCase().includes(q)) return null;
                return (
                  <button
                    key={root}
                    type="button"
                    title={path}
                    onClick={() => props.onWorkspace(root)}
                    className={`flex h-7 w-full items-center gap-2 rounded-md pr-2 pl-3 text-left text-[13px] font-semibold ${props.activeRoot === root ? "bg-white/5" : "hover:bg-white/5"}`}
                  >
                    <Folder className="size-4 shrink-0 text-muted-fg" strokeWidth={1.75} />
                    <span className="truncate">{name}</span>
                  </button>
                );
              })}
            </div>
          ))}
      </div>

      <Usage projectIds={props.workspaces.flatMap((w) => (w.project ? [w.project.project_id] : []))} />

      <div className="flex h-9 shrink-0 items-center border-t border-line px-2">
        <IconButton label={t("shell.sidebar.settings")} onClick={props.onSetup}>
          <Settings className="size-4" strokeWidth={1.75} />
        </IconButton>
        <ShareBadge />
      </div>

      <ResizeHandle side="left" onPointerDown={props.onResize} />
    </aside>
  );
}

const HOST_DOT: Record<HostTone, string> = { online: "bg-emerald-500", connecting: "animate-pulse bg-amber-500", offline: "bg-neutral-500/60" };

// A server's status dot beside its name over its folders. An offline one's
// dot is a button that offers Connect; the other states only say themselves.
function HostStatus({ label, state, onConnect }: { label: string; state: string | undefined; onConnect?: () => void }) {
  const t = useT();
  const [asking, setAsking] = useState(false);
  const tone = hostTone(state);
  const status = t("remote.host.status", { server: label, state: t(`remote.servers.state.${state ?? "offline"}` as never) });
  const dot = <span className={`size-1.5 shrink-0 rounded-full ${HOST_DOT[tone]}`} aria-hidden />;
  if (tone !== "offline" || !onConnect) {
    return (
      <span role="img" aria-label={status} title={status} className="flex items-center">
        {dot}
      </span>
    );
  }
  return (
    <>
      <button type="button" aria-label={status} title={status} aria-expanded={asking} onClick={() => setAsking((v) => !v)} className="flex size-4 items-center justify-center rounded hover:bg-white/8">
        {dot}
      </button>
      {asking && (
        <button
          type="button"
          onClick={() => {
            setAsking(false);
            onConnect();
          }}
          className="ml-auto rounded px-1 text-2xs font-medium normal-case tracking-normal text-accent-soft hover:bg-white/8"
        >
          {t("remote.host.connect", { server: label })}
        </button>
      )}
    </>
  );
}

function NavItem({
  icon,
  label,
  active,
  onClick,
  badge,
  title,
  dot,
}: {
  icon: React.ReactNode;
  label: string;
  active: boolean;
  onClick: () => void;
  badge?: number;
  title?: string;
  dot?: string; // a status dot's colour class, at the row's end
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      title={title}
      aria-current={active ? "page" : undefined}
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
      {dot ? <span className={`ml-auto size-1.5 shrink-0 rounded-full ${dot}`} aria-hidden /> : null}
    </button>
  );
}
