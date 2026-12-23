import { useMemo, useState, type RefObject } from "react";
import { ChevronDown, ChevronRight, MessageSquarePlus, PanelLeft, Search } from "lucide-react";
import type { ProjectTasks, Workspace } from "../api";
import { agentCounters } from "../agentsPanel";
import type { Overviews } from "../sidebarSnapshot";
import { AgentsPanel } from "./AgentsPanel";
import type { Conversation } from "../chat";
import { IconButton, ResizeHandle } from "./bits";
import { ShareBadge } from "./Shares";
import { Usage } from "./Usage";
import { t as tr, useT } from "../i18n";
import { sidebarMatches } from "../sidebarSearch";
import { AddProjectMenu } from "./AddProject";
import type { ServerInfo } from "../servers";
import { hostOf, parseRoot, remoteRoots, type RemoteFolder } from "../hosts";
import type { TaskWorktree } from "../models";
import { readFoldedHosts, writeFoldedHosts } from "../hostFold";
import { useSidebar } from "../useSidebar";
import { dismiss, readDismissals } from "../hidingHint";
import type { Dismissals } from "../sidebarModel";
import { ProjectTree } from "./ProjectTree";

export type View = "home" | "tasks" | "quality" | "agents" | "skills" | "task" | "chat" | "new" | "file" | "init";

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
  overviews: Overviews;
  projects: ProjectTasks[];
  conversations: Conversation[];
  chatId: string;
  view: View;
  query: string;
  searchRef: RefObject<HTMLInputElement | null>;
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
};

// The conversations a folder lists: what matches the search (by title).
export function folderChats(conversations: Conversation[], root: string, query: string): Conversation[] {
  const q = query.trim().toLowerCase();
  return conversations.filter((c) => c.projectId === root && (!q || (c.title || tr("shell.tab.new_conversation")).toLowerCase().includes(q)));
}

const NONE: ReadonlySet<string> = new Set();

const toggleIn = (set: ReadonlySet<string>, id: string) => {
  const next = new Set(set);
  if (!next.delete(id)) next.add(id);
  return next;
};

export function Sidebar(props: Props) {
  const t = useT();
  const { query } = props;
  const localLabel = t("remote.host.local");

  // Every folder the list can show, local or on a server. A server folder the
  // window has no workspace for is a plain folder named by its last segment.
  const { workspaces, remoteFolders, conversations, overviews } = props;
  const all = useMemo(() => {
    const local = workspaces.filter((w) => hostOf(w.root) === "local");
    const remote = remoteRoots(remoteFolders ?? []).map(
      (root) => workspaces.find((w) => w.root === root) ?? { root, name: parseRoot(root).path.split("/").filter(Boolean).pop() ?? root, project: null },
    );
    return [...local, ...remote];
  }, [workspaces, remoteFolders]);
  const hits = useMemo(() => sidebarMatches(query, all, conversations, overviews), [query, all, conversations, overviews]);

  const [projectsOpen, setProjectsOpen] = useState(true);
  // The tree's view state: the folded hosts survive restarts, the rest is the session's.
  const [foldedHosts, setFoldedHosts] = useState<ReadonlySet<string>>(() => readFoldedHosts(typeof localStorage === "undefined" ? null : localStorage));
  const [foldedProjects, setFoldedProjects] = useState<ReadonlySet<string>>(NONE);
  const [openCheckouts, setOpenCheckouts] = useState<ReadonlySet<string>>(NONE);
  const toggleHost = (host: string) => {
    const next = toggleIn(foldedHosts, host);
    setFoldedHosts(next);
    writeFoldedHosts(typeof localStorage === "undefined" ? null : localStorage, next);
  };

  // "Hiding N" opened (session only) and the hint's dismissals (kept): inputs of buildSidebar.
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(NONE);
  const [dismissed, setDismissed] = useState<Dismissals>(() => readDismissals(typeof localStorage === "undefined" ? null : localStorage));

  const servers = useMemo(() => ({ servers: props.servers ?? [] }), [props.servers]);
  const { model } = useSidebar({ workspaces: all, overviews, conversations, servers, hits, expanded, dismissed, localLabel });
  const dismissHint = (root: string) => {
    const project = model.groups.flatMap((g) => g.projects).find((p) => p.root === root);
    if (!project) return;
    const allIds = [...project.worktrees, ...project.hidden].flatMap((r) => (r.taskId ? [r.taskId] : []));
    const hiddenIds = project.hidden.flatMap((r) => (r.taskId ? [r.taskId] : []));
    setDismissed(dismiss(typeof localStorage === "undefined" ? null : localStorage, root, allIds, hiddenIds));
  };

  // A search unfolds what it found: every host and project it hit, and the
  // conversations it matched (only those) under their checkout.
  const shown = useMemo(() => {
    if (!hits) return model;
    return {
      groups: model.groups.map((g) => ({
        ...g,
        projects: g.projects.map((p) => {
          const matched = hits.get(p.root)?.conversations;
          return matched && matched.size > 0 ? { ...p, conversations: p.conversations.filter((id) => matched.has(id)) } : p;
        }),
      })),
    };
  }, [model, hits]);
  const openByHits = useMemo(() => new Set([...(hits ?? [])].filter(([, h]) => h.conversations.size > 0).map(([root]) => root)), [hits]);

  return (
    <aside className="relative flex shrink-0 flex-col bg-sidebar" style={{ width: props.width }}>
      {/* title strip: on macOS the traffic lights sit in its first
          --traffic-lights-w (index.css), centred on its height */}
      <div className="drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-2 pr-2 pl-[max(calc(var(--traffic-lights-w)-var(--rail-w)),0.75rem)]">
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
        <AgentsPanel counters={agentCounters(props.projects)} onOpen={() => props.onView("agents")} />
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
        {projectsOpen && (
          <ProjectTree
            model={shown}
            activeRoot={props.activeRoot}
            chatId={props.chatId}
            view={props.view}
            conversations={conversations}
            servers={props.servers ?? []}
            onWorkspace={props.onWorkspace}
            onOpenWorktree={props.onOpenWorktree}
            onOpenTerminal={props.onOpenTerminal}
            onConversation={props.onConversation}
            onNewConversation={props.onNewConversation}
            onInitOrch={props.onInitOrch}
            onConnectServer={props.onConnectServer}
            onToggleHost={toggleHost}
            onToggleProject={(root) => setFoldedProjects((s) => toggleIn(s, root))}
            foldedHosts={hits ? NONE : foldedHosts}
            foldedProjects={hits ? NONE : foldedProjects}
            openCheckouts={hits ? openByHits : openCheckouts}
            onToggleCheckout={(root) => setOpenCheckouts((s) => toggleIn(s, root))}
            onExpandHidden={(root) => setExpanded((s) => new Set(s).add(root))}
            onDismissHint={dismissHint}
          />
        )}
      </div>

      {/* The quota is this Mac's CLIs': App tells the usage store which local projects to ask. */}
      <Usage />

      <div className="flex h-9 shrink-0 items-center border-t border-line px-2">
        <ShareBadge />
      </div>

      <ResizeHandle side="left" onPointerDown={props.onResize} />
    </aside>
  );
}
