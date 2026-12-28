import { lazy, Suspense, useEffect, useMemo, useReducer, useRef, useState, useSyncExternalStore, type ComponentType, type LazyExoticComponent, type ReactNode } from "react";
import { BadgeCheck, Bot, Columns2, PanelRightClose, FileImage, Globe, Puzzle, Settings as SettingsIcon, SquareTerminal, FileText, ListTodo, MessageSquare, MessageSquarePlus, PanelRight, Sparkles, X, GitCompare } from "lucide-react";
import { ChatService, Servers as ServersApi } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { NOT_READ, remoteFolders as remoteFoldersStore, useRemoteFolders } from "./remoteFolders";
import { isMissing } from "./knownRoots";
import { canAct, initialServers, serversAction, type ServerInfo } from "./servers";
import { restoreTabs } from "./remoteTabs";
import { remoteLabel } from "./terminalView";
import { routeToTerminal } from "./codeToTerminal";
import { terminalTarget } from "./footerActions";
import { post as postToTerminal } from "./terminalInbox";
import { folderServers, forFolders, projectBase, toWorkspaces, useProjects } from "./api";
import { hostOf, remoteRoots, nameServers } from "./hosts";
import { heard, useConversations, useQueueRunner } from "./chat";
import { fromSaved, livePatch, remoteIdentity, resumePlan, savedItems, saveMark } from "./chatStore";
import type { SendExtra } from "./composer";
import { isImage, prefetchShiki } from "./highlight";
import { followFolder, navTab, retargetTab, tabKey, type Tab } from "./tabs";
import type { Move } from "./fileTransfer";
import * as panes from "./panes";
import { rects, type Rect, type Zone } from "./paneGeometry";
import { initialLayout, useLayoutMemory } from "./paneLayoutStore";
import { PaneDividers } from "./shell/panes/PaneDividers";
import { PaneDropLayer } from "./shell/panes/PaneDropLayer";
import { useResize } from "./useResize";
import { useT } from "./i18n";
import { IconButton, StatusDot } from "./shell/bits";
import { ConfirmDiscard, FileView, prefetchEditor } from "./shell/Files";
import { whenIdle } from "./chunkLoad";
import { dirtyKeys, draftOf, dropDraft, moveDraft, moveViewState, subscribeDrafts } from "./editor";
import { draftStore } from "./draftStore";
import { InitOrchDialog } from "./shell/InitOrch";
import { ErrorBoundary } from "./shell/ErrorBoundary";
import { PaneCrash } from "./shell/Crash";
import { TelemetryCard } from "./shell/TelemetryCard";
import { Toaster } from "./shell/Toaster";
import { causeOf } from "./coded";
import { refuseOffline, toast, toastError } from "./toasts";
import { addFolder, Landing, TaskList } from "./shell/Main";
import { AddProjectContext, AddProjectFlow, type AddProjectCtx, type RepoDone } from "./shell/AddProject";
import type { AddChoice } from "./addProject";
import { parseRoot } from "./hosts";
import { Home } from "./shell/Home";
import { middleView } from "./home";
import { TaskPage } from "./shell/TaskPage";
import { TaskDiffTab } from "./shell/TaskDiffTab";
import { prefetchTerminal, TerminalView } from "./shell/Terminal";
import { usePrefs, type Section } from "./shell/prefs";
import { OPEN_USAGE_SETTINGS_EVENT } from "./shell/Usage";
import { usageStore } from "./usageStore";
import { BrowserView, NewTabMenu, type NewTabChoice } from "./shell/NewTab";
import { Browser as BrowserService } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { appOrigin, fileRouteURL } from "./browserUrl";
import { start as startHistory } from "./browserHistory";
import { RightSidebar } from "./shell/RightSidebar";
import { folderChats, Sidebar } from "./shell/Sidebar";
import { Rail } from "./shell/Rail";
import { railAttention } from "./attention";
import { useAbsence } from "./absence";
import { useSidebarSnapshot } from "./sidebarSnapshot";
import { homeTitle, useServers, type SessionsRequest } from "./shell/Servers";
import { StatusBar } from "./shell/StatusBar";
import { TabBar, type TabItem } from "./shell/TabBar";
import { Tasks } from "./shell/Tasks";
import { useNotices } from "./shell/useNotices";
import { NewThread, Thread } from "./shell/Thread";
import { AgentLogo } from "./shell/AgentPicker";
import { brandFor } from "./agentBrand";
import { OPEN_AGENT_SETTINGS_EVENT, rememberOptions, splitSpec } from "./agentPicker";
import { normalizeState } from "./sessionOptions";
import { openedWith, worktreeLabel, type Opened } from "./worktrees";
import { globalShortcut, isFocusShortcut, isOpenShortcut, modalOpen, shortcutTab, type OpenShortcut } from "./shortcuts";
import { markAllStale } from "./quickOpen";
import { QuickOpen } from "./shell/QuickOpen";
import { withAgentTrust } from "./agentTrust";
import type { RemoteTab, TaskWorktree } from "./models";

// A rejected lazy() stays rejected, so a failed one swaps itself for a new one
// (as Tasks.tsx does): Reload this pane then loads the view again.
function retryingLazy<P extends object>(load: () => Promise<ComponentType<P>>, swap: (next: LazyExoticComponent<ComponentType<P>>) => void) {
  const make = (): LazyExoticComponent<ComponentType<P>> =>
    lazy(() =>
      load().then(
        (view) => ({ default: view }),
        (err: unknown) => {
          swap(make());
          throw err;
        },
      ),
    );
  return make();
}

// Settings loads when first opened, out of the main bundle
// (scripts/chunk-budget.mjs; bundle.test.ts keeps it out).
let SettingsPage = retryingLazy(() => import("./shell/Settings").then((m) => m.SettingsPage), (next) => { SettingsPage = next; });
// The Quality page (CI, Review, Tests) too: a folder's verification views,
// opened from the sidebar, kept out of the main bundle.
let Quality = retryingLazy(() => import("./shell/Quality").then((m) => m.Quality), (next) => { Quality = next; });
// Skills and a file's git diff are tabs, never on screen at first paint: lazy
// too, to keep the main entry within its budget once the pane tree is in it
// (F20.1.T2, specs/f20-split-panes.md D21).
let SkillsView = retryingLazy(() => import("./shell/Skills").then((m) => m.SkillsView), (next) => { SkillsView = next; });
let GitDiffView = retryingLazy(() => import("./shell/GitDiff").then((m) => m.GitDiffView), (next) => { GitDiffView = next; });
// What a tab shows once its folder is not served (#980): rare, so lazy.
const MissingFolder = lazy(() => import("./shell/MissingFolder").then((m) => ({ default: m.MissingFolder })));

const icon = "size-3.5";

// A pane's rect (fractions of the middle) as absolute-position percentages.
const pct = (f: number) => `${+(f * 100).toFixed(4)}%`;
const at = (r: Rect) => ({ left: pct(r.x), top: pct(r.y), width: pct(r.w), height: pct(r.h) });

// Calls render while it is itself rendered, so that what render throws reaches
// the boundary around it, which a call in App's own render would go past.
function PaneBody({ render }: { render: () => ReactNode }) {
  return render();
}

const paneCrash = (error: unknown, reset: () => void) => <PaneCrash error={error} onReload={reset} />;

// The window, after Orca's layout: the sidebar (folders → conversations),
// the middle as tabs (files, conversations after T3 Code, tasks), the right
// panel (the folder's files, a task's agent side), a status bar below.
export default function App() {
  const t = useT();
  const remoteFolders = useRemoteFolders(); // the server folders this Mac added (Servers.Folders)
  // The portfolio is this Mac's merged with that of each server holding one
  // of those folders (through the bridge, /r/<sid>/api/portfolio).
  const folderServerIds = useMemo(() => folderServers(remoteFolders), [remoteFolders]);
  const { projects, unavailable, read, refresh } = useProjects(folderServerIds, remoteRoots(remoteFolders));
  const { conversations, dispatch } = useConversations();
  // The middle: a tree of panes in rows and columns (panes.ts), each placed
  // from its rect (paneGeometry.ts, D16). state is the focused pane's, where
  // new tabs open and the folder in use comes from.
  const [layout, setLayout] = useState<panes.Layout>(() => initialLayout());
  const state = panes.focusedPane(layout);
  const everyTab = panes.allTabs(layout);
  const paneRects = rects(layout.root);
  const paneCount = Object.keys(paneRects).length;
  const focusPane = (leaf: string) => setLayout((l) => panes.focusPane(l, leaf));
  const middleBox = useRef<HTMLDivElement>(null);
  const [draggingTab, setDraggingTab] = useState<string | null>(null); // the tab being dragged, for the drop layer (D17)
  // The terminals in the order first opened, whichever pane holds them: their
  // boxes keep their place among siblings when one moves between panes.
  const terminalOrder = useRef<string[]>([]);
  const openTerminals = everyTab.filter((x) => x.kind === "terminal").map(tabKey);
  terminalOrder.current = [...terminalOrder.current.filter((k) => openTerminals.includes(k)), ...openTerminals.filter((k) => !terminalOrder.current.includes(k))];
  const terminalKeys = terminalOrder.current;
  const [servers, dispatchServers] = useReducer(serversAction, initialServers); // what the "server" events say; tabs, the sidebar, Home and Settings read it
  useServers(dispatchServers);
  nameServers(servers.servers); // for placeText, wherever only a qualified root is at hand
  const [savedRemote, setSavedRemote] = useState<RemoteTab[]>([]); // the remote tabs to reopen (Servers.Tabs)
  // The panes' shape across launches (C19): the panes waiting for their server
  // terminals, and where a restored one goes.
  const layoutMemory = useLayoutMemory(layout, setLayout, { savedRemote, servers });
  const [serverAdd, setServerAdd] = useState(0); // > 0: Settings > Servers opens its add dialog
  const restored = useRef(new Set<string>()); // ids of those already reopened
  const [pickedRoot, setPickedRoot] = useState("");
  const [opened, setOpened] = useState<Opened>(new Map()); // task worktrees opened this session; never saved (FR-5)
  const [initRoot, setInitRoot] = useState(""); // the folder the setup dialog is for
  const [addChoice, setAddChoice] = useState<AddChoice | null>(null); // what the "Add project" menu opened
  const [addRequest, setAddRequest] = useState(0); // > 0: ⌘O asked the sidebar's menu to open
  const [addedCount, setAddedCount] = useState(0); // bumped per project added, for Settings > Folders
  const [treeVersion, setTreeVersion] = useState(0); // bumped to re-read the file tree
  const [section, setSection] = useState<Section>("general");
  const { prefs, reload: reloadPrefs } = usePrefs();
  const left = useResize("orch.sidebar", "left");
  const right = useResize("orch.panel", "right");
  const [leftOpen, setLeftOpen] = useState(true);
  const [rightOpen, setRightOpen] = useState(true);
  const [query, setQuery] = useState("");
  const [quickOpen, setQuickOpen] = useState(false);
  const [focusSearch, setFocusSearch] = useState(0);
  const [showConfig, setShowConfig] = useState<{ key: string }>(); // Settings > Judge: the panel shows a project's settings at a key, until it takes the request
  const [showScm, setShowScm] = useState(0); // the footer's branch: the right panel shows Source Control
  const [sessionsRequest, setSessionsRequest] = useState<SessionsRequest | undefined>(); // the footer's server item: Settings > Servers shows that server's sessions
  const searchRef = useRef<HTMLInputElement>(null);

  // A server's rows only for this Mac's folders on it; every such folder is a
  // workspace, as a local one is (its project once its server answered).
  const shown = useMemo(() => forFolders({ projects: projects ?? [], unavailable }, remoteFolders), [projects, unavailable, remoteFolders]);
  const list = shown.projects;
  const workspaces = useMemo(() => toWorkspaces(shown.projects, shown.unavailable, remoteFolders), [shown, remoteFolders]);
  const localWorkspaces = useMemo(() => workspaces.filter((w) => hostOf(w.root) === "local"), [workspaces]);
  const { absence, dismiss: dismissAway } = useAbsence(workspaces.flatMap((w) => (w.project ? [projectBase(w.project)] : [])));
  // The quota is this Mac's CLIs': the usage store asks only the local projects.
  const usageProjectIds = useMemo(() => workspaces.flatMap((w) => (w.project && !w.project.server ? [w.project.project_id] : [])).join("\n"), [workspaces]);
  useEffect(() => usageStore.setProjects(usageProjectIds ? usageProjectIds.split("\n") : []), [usageProjectIds]);
  // A server that connects (or comes back) is read at once, not at the next poll.
  const connectedKey = servers.servers.filter((s) => s.state === "connected").map((s) => s.id).join(",");
  useEffect(() => {
    if (connectedKey) void refresh();
  }, [connectedKey]);
  const current = state.tabs.find((t) => tabKey(t) === state.active) ?? null;
  const open = (t: Tab) => setLayout((l) => panes.open(l, t));
  // Open tabs follow what the tree moved (not copied): a file or diff tab of the
  // folder gets the new path, with its unsaved draft and its view state. A tab
  // whose new key is another open tab's stays as it is (a Replace: that file is
  // gone, and the tab says so).
  const followMoves = (root: string, moves: Move[]) => {
    if (!moves.length) return;
    const all = panes.allTabs(layout);
    const taken = new Set(all.map(tabKey));
    const retarget = (t: Tab) => {
      const n = retargetTab(t, root, moves);
      return n !== t && taken.has(tabKey(n)) ? t : n;
    };
    for (const t of all) {
      const n = retarget(t);
      if (n === t) continue;
      if (n.kind === "file") moveDraft(tabKey(t), tabKey(n), n);
      moveViewState(tabKey(t), tabKey(n));
    }
    setLayout((l) => panes.rekey(l, retarget));
  };
  // A file tab with unsaved changes asks first (the tab's ×, middle-click, ⌘W).
  const dirty = useSyncExternalStore(subscribeDrafts, dirtyKeys);
  const [closing, setClosing] = useState("");
  const close = (key: string) => (dirty.has(key) ? setClosing(key) : setLayout((l) => panes.close(l, key)));
  const discard = (key: string) => {
    dropDraft(key); // before the editor unmounts, so nothing keeps the text
    setClosing("");
    setLayout((l) => panes.close(l, key));
  };

  const projectOf = (base: string) => list.find((p) => projectBase(p) === base) ?? null; // a task tab names its project by projectBase
  const openTask = (project: string, id: string) => open({ kind: "task", project, task: id });
  const openTasks = (root: string) => {
    setPickedRoot(root);
    open({ kind: "tasks", root });
  };
  const openProject = (base: string) => {
    const p = projectOf(base);
    if (p) openTasks(p.root);
  };
  useNotices(list, openTask, openProject);
  const taskTab = current?.kind === "task" ? current : null;
  const taskProject = taskTab ? projectOf(taskTab.project) : null;
  const task = taskProject?.tasks.find((t) => t.id === taskTab!.task) ?? null;
  const conversation = current?.kind === "chat" ? (conversations[current.id] ?? null) : null;
  const chatProject = conversation ? (list.find((p) => p.root === conversation.root) ?? null) : null; // what an orch_show task row opens

  // The folder in use: the current tab's, else the one picked, else the first.
  // A tab whose folder is no longer served has none: nothing around it (the
  // right panel, the status bar, ⌘P) asks about a folder the Go side refuses.
  const missing = (root: string) => isMissing(root, { workspaces, opened, localRead: read, remoteRead: remoteFolders !== NOT_READ });
  const live = (root: string) => (missing(root) ? "" : root);
  const homeRoot = live(pickedRoot) || workspaces[0]?.root || "";
  const activeRoot = live(
    ((current?.kind === "file" || current?.kind === "diff") && current.root) ||
    (conversation && conversation.root) ||
    (taskProject && taskProject.root) ||
    ((current?.kind === "tasks" || current?.kind === "quality" || current?.kind === "new" || current?.kind === "init") && current.root) ||
      homeRoot,
  );
  // The folder a tab works in; "" for one that needs none (a terminal goes by
  // its session). A task tab names its project, so the root of one that is no
  // longer listed is the last it was seen at.
  const seenRoots = useRef<Record<string, string>>({});
  for (const p of list) seenRoots.current[projectBase(p)] = p.root;
  const rootOfTab = (tab: Tab | null): string => {
    switch (tab?.kind) {
      case "chat":
        return conversations[tab.id]?.root ?? "";
      case "task":
      case "taskdiff":
        return seenRoots.current[tab.project] ?? "";
      case "file":
      case "diff":
      case "tasks":
      case "quality":
      case "new":
        return tab.root;
    }
    return "";
  };
  const nameOf = (root: string) => worktreeLabel(root, opened, workspaces);
  // The browser tab's start page lists this Mac's listening servers: a folder
  // on a server has none of its own there (the status bar says so).
  const localRoot = hostOf(activeRoot) === "local" ? activeRoot : "";
  // A task's worktree becomes the folder in use: the right panel's Files and
  // Source Control follow it.
  const onOpenWorktree = (projectRoot: string, wt: TaskWorktree) => {
    setOpened((o) => openedWith(o, projectRoot, wt));
    setPickedRoot(wt.root);
  };
  const onOpenTerminal = (root: string) => open({ kind: "terminal", id: crypto.randomUUID(), root });
  // A chat code block's Send to terminal / Run (codeToTerminal.ts): to the
  // project's terminal used last, else a new one in its folder, shown; a
  // project on a server that is not connected is refused before anything opens.
  const lastTerminal = useRef<Record<string, string>>({}); // root -> key of its terminal tab last active
  useEffect(() => {
    if (current?.kind === "terminal" && !current.agent) lastTerminal.current[current.root] = tabKey(current);
  }, [current]);
  const codeToTerminal = (root: string, text: string, run: boolean) => {
    const r = routeToTerminal(everyTab, root, servers, { newId: () => crypto.randomUUID(), recent: lastTerminal.current[root] });
    if (!r.ok) return void refuseOffline(r);
    postToTerminal(r.tabId, { text, run });
    open(r.tab); // in whichever pane holds it
  };
  // A command of Settings: always a tab of its own, never typed into whatever
  // another terminal is running.
  const runInNewTerminal = (root: string, text: string) => {
    const id = crypto.randomUUID();
    postToTerminal(id, { text, run: true });
    open({ kind: "terminal", id, root });
  };
  // Split (⌘\, a strip's button): the focused pane's active tab moves to a new
  // pane on its right; a lone tab stays and the new pane opens a New Tab page
  // (an empty browser). Close split belongs to each pane (D19).
  const blankTab = (): Tab => ({ kind: "browser", id: crypto.randomUUID(), url: "", ...(localRoot ? { root: localRoot } : {}) });
  const splitMiddle = () => setLayout((l) => panes.split(l, blankTab()));
  const moveTab = (key: string) => setLayout((l) => panes.moveToNext(l, key, blankTab()));
  // A tab dropped on a pane (the drop layer, F20.2): its centre moves it in, an edge splits.
  const dropTab = (leaf: string, zone: Zone) => {
    const key = draggingTab;
    setDraggingTab(null);
    if (!key) return;
    setLayout((l) => (zone === "center" ? panes.moveInto(l, leaf, key) : panes.splitAt(l, leaf, zone, key, blankTab())));
  };
  // The right panel's project: the open task's, else the active folder's (its
  // task overview and latest events).
  const panelProject = taskProject ?? workspaces.find((w) => w.root === activeRoot)?.project ?? null;

  // A project the "Add project" menu added (shell/AddProject.tsx): the lists
  // read again, the new folder picked in the sidebar, and for a new one the
  // orch setup offered when asked.
  const projectAdded = async (root: string, r?: RepoDone & { action: "clone" | "create" }) => {
    setAddChoice(null);
    // A server folder: the saved list, then the portfolio that describes it.
    if (parseRoot(root).host === "local") await refresh();
    else await remoteFoldersStore.reload().then(() => refresh(), toastError);
    setAddedCount((n) => n + 1);
    setPickedRoot(root);
    if (r) toast("success", t(r.action === "clone" ? "addproject.clone.done" : "addproject.create.done", { name: r.name }));
    if (r?.init) setInitRoot(root);
  };
  // Browse on this Mac is the system's folder picker; a folder that is
  // refused says why in a toast and opens the setup. The rest opens a dialog.
  const add = async () => {
    try {
      const path = await addFolder();
      if (path) await projectAdded(path);
    } catch (err) {
      toastError(err);
      setSection("folders");
      open({ kind: "setup" });
    }
  };
  const pickAdd = (c: AddChoice) => (c.action === "browse" && !c.target ? void add() : setAddChoice(c));
  const addProject: AddProjectCtx = {
    servers: servers.servers,
    onPick: pickAdd,
    request: addRequest,
    onOpened: () => setAddRequest(0),
    added: addedCount,
  };
  const setup = () => open({ kind: "setup" });
  // What the rail's view buttons (and the panel's agents row) open.
  const openView = (v: string) => {
    if (v === "skills") newTab({ kind: v });
    else open(navTab(v === "quality" || v === "agents" ? v : "tasks", activeRoot || homeRoot));
  };
  const railView = current?.kind === "tasks" || current?.kind === "quality" || current?.kind === "agents" || current?.kind === "skills" ? current.kind : current?.kind === "setup" ? "settings" : null;
  // Every folder the window shows, local or on a server, for the panel's snapshot.
  const snapshotRoots = useMemo(() => workspaces.map((w) => w.root), [workspaces]);
  const overviews = useSidebarSnapshot(snapshotRoots, { enabled: leftOpen, connectedKey });
  // Settings > Servers, with its add dialog open when asked (Home, Landing).
  const manageServers = (add = false) => {
    setSessionsRequest(undefined);
    setSection("servers");
    if (add) setServerAdd((n) => n + 1);
    setup();
  };
  const connectServer = (id: string) => void ServersApi.Connect(id).catch(toastError);
  // A folder added or removed on a server: the saved list, then the portfolio
  // (a new server's is read once the list names it, through useProjects).
  const reloadRemoteFolders = () => void remoteFoldersStore.reload().then(() => refresh(), toastError);
  // A server's home terminal, or one of its terminal sessions attached, as a tab.
  const openRemoteTerminal = (s: ServerInfo, id: string, title: string) => open({ kind: "terminal", id: crypto.randomUUID(), root: "", remote: id, title: title || homeTitle(s) });
  const hasRemoteTab = (remote: string) => everyTab.some((x) => x.kind === "terminal" && x.remote === remote);
  const serversSection = {
    servers: servers.servers,
    onServer: dispatchServers,
    onTerminal: (s: ServerInfo, id: string) => openRemoteTerminal(s, id, homeTitle(s)),
    onFoldersChanged: reloadRemoteFolders,
    folders: remoteFolders,
    openCounts: (s: ServerInfo) => ({
      terminals: everyTab.filter((x) => x.kind === "terminal" && !!x.remote?.startsWith(`${s.id}:`)).length,
      folders: remoteFolders.filter((f) => f.server === s.id).length,
    }),
    // Only a terminal session attaches as a tab; a chat keeps its own place.
    onAttach: (s: ServerInfo, session: { ID: string; Kind: string; Title: string }) =>
      session.Kind === "terminal" && !hasRemoteTab(`${s.id}:${session.ID}`) && openRemoteTerminal(s, `${s.id}:${session.ID}`, session.Title),
    hasTab: (s: ServerInfo, session: { ID: string }) => hasRemoteTab(`${s.id}:${session.ID}`),
    addRequest: serverAdd,
    onAddOpened: () => setServerAdd(0),
    sessionsRequest,
  };
  const newConversation = (root?: string, agent?: string, effort?: string, prompt?: string) =>
    open({ kind: "new", root: root || activeRoot || homeRoot, agent, effort, prompt });
  const newTab = (c: NewTabChoice) =>
    c.kind === "skills"
      ? open({ kind: "skills" })
      : c.kind === "browser"
      ? open({ kind: "browser", id: crypto.randomUUID(), url: c.url ?? "", root: localRoot })
      : c.kind === "terminal"
        ? activeRoot && open({ kind: "terminal", id: crypto.randomUUID(), root: activeRoot, agent: c.agent })
        : newConversation(undefined, c.agent, c.effort, c.prompt);

  // A page or image of a project in a browser tab, through the Go file route.
  const openInBrowser = async (root: string, path: string) => {
    try {
      const url = fileRouteURL(appOrigin(), await BrowserService.FileURL(root, path));
      open({ kind: "browser", id: crypto.randomUUID(), url, history: startHistory(url), root });
    } catch (err) {
      toastError(err);
    }
  };

  // xterm.js (the terminal's chunk) loads once startup has settled, so a
  // terminal opened later draws at once.
  useEffect(() => whenIdle(prefetchTerminal), []);
  // Monaco (the file editor's chunk) loads once startup has settled, so the
  // first file opened usually finds it there.
  useEffect(() => whenIdle(prefetchEditor), []);
  // shiki's runtime (markdown, code and diff highlighting) the same way, so
  // the first highlighted view does not wait on it.
  useEffect(() => whenIdle(prefetchShiki), []);

  // The files left unsaved when the app last ended open again with their text
  // (draftStore.ts). A file already open by then starts again, from its draft.
  const [draftsBack, setDraftsBack] = useState(0);
  useEffect(() => {
    void draftStore.restore().then((tabs) => {
      if (!tabs.length) return;
      tabs.forEach(open);
      setDraftsBack((n) => n + 1);
    });
  }, []);

  // The conversations kept from earlier launches show at once, each under its
  // folder, with no agent started: the next message to one wakes it. Those the
  // Go side still runs, or is attached to on a server (the page was loaded
  // again), are then taken back; at a new start no server is asked.
  useEffect(() => {
    void ChatService.Saved()
      .then(async (list) => {
        const saved = new Set((list ?? []).map((sv) => sv.id));
        (list ?? []).forEach((sv) => dispatch({ type: "add", conversation: fromSaved(sv) }));
        for (const l of (await ChatService.Live()) ?? []) {
          const id = l.chat.id;
          dispatch({
            type: "rejoin",
            id,
            patch: livePatch(l),
            note: t("chat.thread.rejoined"), // added only where the turn may be cut
            // One with no message sent yet was never saved.
            added: saved.has(id) ? undefined : { id, projectId: l.folder, root: l.folder, ...remoteIdentity(l.folder, id), agent: l.agentId, agentId: l.agentId, version: "", options: [], title: "", items: [], busy: false },
          });
          // Live's answer has no usage: the context ring needs the state.
          if (hostOf(l.folder) === "local") void ChatService.State(id).then((st) => dispatch({ type: "set", id, patch: normalizeState(st) }), () => {});
          // A server sends it to a new attachment, with the permission request
          // that waits. While its link is down the old attachment holds; with
          // the session gone, the next message wakes it as at a new start.
          else void ChatService.Attach(id, 0).catch((err) => causeOf(err)?.code !== "remote.offline" && dispatch({ type: "set", id, patch: { dormant: true, busy: false } }));
        }
      })
      .catch(() => {});
  }, []);
  // Each conversation is saved when a message is sent and when a turn ends
  // (saveMark), not on every streamed chunk. A save that fails is tried again
  // at the conversation's next change.
  const saved = useRef<Record<string, string>>({});
  useEffect(() => {
    for (const c of Object.values(conversations)) {
      const mark = saveMark(c);
      if (!mark || saved.current[c.id] === mark) continue;
      saved.current[c.id] = mark;
      ChatService.Save(c.id, c.title, savedItems(c.items)).catch((err) => {
        console.warn("orch: saving the conversation failed", err);
        if (saved.current[c.id] === mark) delete saved.current[c.id];
      });
    }
  }, [conversations]);

  // Starts the agent of a conversation kept from an earlier launch, and
  // answers the id to send to. It continues its session when it can (ACP
  // session/load); when it cannot, it starts a new one and the thread says
  // so, the transcript staying above. One on a server whose session still
  // runs there is reattached instead (resumePlan, FR-50); one whose session
  // is gone gets a new session there, under a new id the conversation moves to.
  // Either way a turn whose end was not saved is noted as cut: its answer went
  // to the window that closed.
  const wake = async (id: string): Promise<string> => {
    const c = conversations[id];
    dispatch({ type: "set", id, patch: { busy: true } }); // a second message meanwhile queues
    try {
      const live = c?.server && canAct(c.root, servers).ok ? ((await ServersApi.Sessions(c.server)) ?? []).filter((s) => s.Kind === "chat").map((s) => s.ID) : [];
      const plan = c ? resumePlan(c, servers, live) : { action: "local" as const };
      if (plan.action === "offline") throw Object.assign(new Error(`${plan.params.server} is offline`), { cause: { code: plan.code, params: plan.params } });
      if (plan.action === "attach") {
        dispatch({ type: "cut", id, note: t("chat.thread.rejoined") });
        await ChatService.Attach(plan.id, plan.from);
        const st = normalizeState(await ChatService.State(id).catch(() => ({})));
        dispatch({ type: "set", id, patch: { dormant: false, ...st } });
        return id;
      }
      const opened = await withAgentTrust(() => ChatService.Resume(id)); // a folder's own agent command asks first
      const to = opened.id || id;
      if (to !== id && c) {
        // The server's new session has its own id: the conversation, its
        // transcript and its tab move there, and the old one's saved file and
        // remembered tab go (Close; its session is gone already).
        dispatch({ type: "remove", id });
        dispatch({ type: "add", conversation: { ...c, id: to, seq: undefined, ...remoteIdentity(c.root, to) } }); // its events count from 1 again
        dispatch({ type: "cut", id: to, note: t("chat.thread.rejoined") });
        if (everyTab.some((x) => x.kind === "chat" && x.id === id)) setLayout((l) => panes.replace(l, `chat:${id}`, { kind: "chat", id: to }));
        void ChatService.Close(id).catch(() => {});
      }
      if (c && hostOf(c.root) !== "local") await ChatService.Attach(to, 0); // its answer comes only to a window attached to it
      const st = normalizeState(await ChatService.State(to).catch(() => opened));
      dispatch({
        type: "set",
        id: to,
        patch: {
          dormant: false,
          agent: opened.agent ? `${opened.agent} ${opened.version}`.trim() : c?.agent ?? "",
          version: opened.version,
          ...st,
          capabilities: opened.capabilities,
          // None yet is not "none": a resumed agent sends its list after the
          // answer, and writing [] here would undo the event that brought it.
          ...heard(opened.commands),
        },
      });
      if (!opened.resumed) dispatch({ type: "note", id: to, text: t("chat.thread.fresh_start") });
      return to;
    } catch (err) {
      dispatch({ type: "set", id, patch: { busy: false } });
      throw err;
    }
  };

  // extra: a message with mentions or images (its blocks), else plain text.
  const send = async (to: string, text: string, extra?: SendExtra) => {
    const id = conversations[to]?.dormant ? await wake(to) : to;
    dispatch({ type: "say", id, text, images: extra?.images });
    try {
      if (extra) await ChatService.SendBlocks(id, extra.blocks);
      else await ChatService.Send(id, text);
    } catch (err) {
      // With no answer the turn may run there: its end is still to come.
      const unanswered = ["remote.offline", "remote.timeout"].includes(causeOf(err)?.code ?? "");
      dispatch(unanswered ? { type: "set", id, patch: { busy: false } } : { type: "refused", id });
      throw err;
    }
  };
  useQueueRunner(conversations, dispatch, send);
  // agent is "<id>[/<model>]"; effort, when given, is set once the session is
  // open (ACP offers it only then). A refused effort leaves the agent's own.
  const start = async (root: string, agent: string, text: string, effort?: string, extra?: SendExtra) => {
    const opened = await withAgentTrust(() => ChatService.Open(root, agent)); // a folder's own agent command asks first
    const { id: agentId } = splitSpec(agent);
    if (effort) {
      // A refused effort leaves the agent's own: the composer shows what the
      // agent answered, never what was asked.
      await ChatService.SetOption(opened.id, "thought_level", effort).catch(() => {});
    }
    // Open's options and modes are the agent's answer (the model of the spec
    // already set); State has them after the effort too.
    const initial = normalizeState(await ChatService.State(opened.id).catch(() => opened));
    rememberOptions(agentId, initial.options);
    dispatch({
      type: "add",
      conversation: {
        id: opened.id,
        projectId: root,
        root, // qualified when the folder is on a server
        ...remoteIdentity(root, opened.id),
        agent: opened.agent ? `${opened.agent} ${opened.version}`.trim() : agent,
        agentId,
        version: opened.version,
        ...initial,
        title: "",
        items: [],
        busy: false,
        capabilities: opened.capabilities,
        ...heard(opened.commands),
      },
    });
    // Commands the agent sent before the conversation was added here, and
    // its state (an effort option may arrive just after session/new).
    void ChatService.Commands(opened.id).then((commands) => dispatch({ type: "set", id: opened.id, patch: heard(commands) }), () => {});
    void ChatService.State(opened.id).then((st) => dispatch({ type: "set", id: opened.id, patch: normalizeState(st) }), () => {});
    setLayout((l) => panes.replace(l, "new", { kind: "chat", id: opened.id }));
    // A conversation on a server sends its events (the answer, the turn's
    // end) only to a window attached to it; a local one sends them anyway.
    if (hostOf(root) !== "local") await ChatService.Attach(opened.id, 0);
    await send(opened.id, text, extra);
  };
  // Ends a conversation: stops its agent, closes its tab and deletes its
  // saved transcript. Closing the tab alone keeps it in the sidebar.
  const endConversation = async (id: string) => {
    dispatch({ type: "remove", id });
    close(`chat:${id}`);
    await ChatService.Close(id).catch(() => {});
  };

  // The sidebar's conversations in order, for ⇧⌘↑/↓.
  const chatOrder = useMemo(
    () => workspaces.flatMap((w) => folderChats(Object.values(conversations), w.root, "").map((c) => c.id)),
    [workspaces, conversations],
  );

  // ⌘T / ⌃`, ⇧⌘A, ⇧⌘L, ⇧⌘T: a tab in the folder in use (shortcutTab); the
  // ref keeps the capture listener below on this render's folder.
  const openShortcut = useRef<(s: OpenShortcut) => void>(() => {});
  openShortcut.current = (s) => {
    const tab = shortcutTab(s, activeRoot, crypto.randomUUID());
    if (tab) open(tab);
    else toast("info", t("shell.shortcut_needs_folder"));
  };

  const splitShortcut = useRef<() => void>(() => {});
  splitShortcut.current = splitMiddle;

  // ⌘P and ⇧⌘F in the capture phase (D4): Monaco binds neither, and capture
  // keeps a Monaco chord or a later binding from eating them. ⇧⌘F is
  // bumps focusSearch: the right panel shows the Search tab and focuses it.
  // The tab shortcuts too: capture runs before xterm's and Monaco's own
  // key handlers, which never see the event (no attachCustomKeyEventHandler).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const which = globalShortcut(e, "mac" in document.documentElement.dataset);
      if (!which) return;
      e.preventDefault();
      e.stopPropagation();
      if (modalOpen()) return;
      if (which === "quickOpen") setQuickOpen(true);
      else if (which === "splitEditor") splitShortcut.current();
      else if (isFocusShortcut(which))
        setLayout((l) => {
          const leaf = panes.focusTarget(l, which, rects(l.root)); // ⌘1–⌘9, ⌃⌘ + arrow (D20); null: no such pane
          return leaf ? panes.focusPane(l, leaf) : l;
        });
      else if (isOpenShortcut(which)) openShortcut.current(which);
      else {
        setRightOpen(true);
        setFocusSearch((n) => n + 1);
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);
  // The servers come through useServers (above). Read the saved remote tabs
  // (D21), each reopened once its server is connected (below), and the
  // server folders the sidebar lists.
  useEffect(() => {
    let gone = false;
    ServersApi.Tabs().then(
      (list) => !gone && setSavedRemote(list ?? []),
      () => {},
    );
    remoteFoldersStore.reload().catch(toastError);
    return () => {
      gone = true;
    };
  }, []);
  // A saved remote terminal reopens once its server connects, one time each:
  // a folder's as that folder's (closing it ends the shell), a home one by
  // its server (closing it only detaches).
  useEffect(() => {
    for (const r of restoreTabs(savedRemote, servers)) {
      if (!r.ready || r.kind !== "terminal" || restored.current.has(r.id)) continue;
      restored.current.add(r.id);
      const title = r.root ? t("shell.tab.terminal", { name: nameOf(r.root) }) : remoteLabel(r.server, servers);
      const tab: Tab = { kind: "terminal", id: crypto.randomUUID(), root: r.root, remote: r.id, title };
      setLayout((l) => layoutMemory.place(l, tab)); // into the pane it was saved in
    }
  }, [savedRemote, servers]);
  // A window focus may follow edits made elsewhere: every kept index is stale.
  useEffect(() => {
    window.addEventListener("focus", markAllStale);
    return () => window.removeEventListener("focus", markAllStale);
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.metaKey) return;
      const k = e.key.toLowerCase();
      if (modalOpen()) {
        // Taken all the same: left to the File menu's Close (menu.go), ⌘W hides the window with the question in it.
        if (k === "w") e.preventDefault();
        return;
      }
      if (k === "o") {
        // The "Add project" menu, from the sidebar (shown for it); ↵ then browses.
        setLeftOpen(true);
        setAddRequest((n) => n + 1);
      }
      else if (k === "n") newConversation();
      else if (k === "w" && state.active) close(state.active);
      else if (k === "b" && e.altKey) setRightOpen((o) => !o);
      else if (k === "b") setLeftOpen((o) => !o);
      else if (e.key === ",") setup();
      else if (k === "k") {
        setLeftOpen(true);
        setTimeout(() => searchRef.current?.focus());
      } else if (e.shiftKey && (e.key === "[" || e.key === "]" || e.key === "{" || e.key === "}") && state.tabs.length) {
        setLayout((l) => panes.cycle(l, e.key === "]" || e.key === "}" ? 1 : -1));
      } else if (e.shiftKey && (e.key === "ArrowUp" || e.key === "ArrowDown") && chatOrder.length) {
        const i = conversation ? chatOrder.indexOf(conversation.id) : -1;
        const next = e.key === "ArrowDown" ? (i + 1) % chatOrder.length : (i <= 0 ? chatOrder.length : i) - 1;
        open({ kind: "chat", id: chatOrder[next] });
      } else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  // The usage panel's "Enable live usage" opens Settings on its Usage section.
  useEffect(() => {
    const onOpen = () => {
      setSection("usage");
      setup();
    };
    window.addEventListener(OPEN_USAGE_SETTINGS_EVENT, onOpen);
    return () => window.removeEventListener(OPEN_USAGE_SETTINGS_EVENT, onOpen);
  });

  // The agent picker's "Manage agents" opens Settings on its Agents section.
  useEffect(() => {
    const onOpen = () => {
      setSection("agents");
      setup();
    };
    window.addEventListener(OPEN_AGENT_SETTINGS_EVENT, onOpen);
    return () => window.removeEventListener(OPEN_AGENT_SETTINGS_EVENT, onOpen);
  });

  // Each tab's title and icon.
  const item = (tab: Tab): TabItem => {
    const key = tabKey(tab);
    switch (tab.kind) {
      case "file": {
        const name = tab.path.split("/").pop() ?? tab.path;
        return { key, title: name, icon: isImage(tab.path) ? <FileImage className={icon} /> : <FileText className={icon} />, dirty: dirty.has(key), root: tab.root };
      }
      case "diff": {
        const name = tab.path.split("/").pop() ?? tab.path;
        return { key, title: t(tab.staged ? "shell.tab.staged" : "shell.tab.working_tree", { name }), icon: <GitCompare className={icon} /> };
      }
      case "chat": {
        const c = conversations[tab.id];
        return { key, title: c?.title || t("shell.tab.new_conversation"), icon: <MessageSquare className={`${icon} text-accent-soft`} />, busy: c?.busy, root: c?.root };
      }
      case "task": {
        const tk = projectOf(tab.project)?.tasks.find((x) => x.id === tab.task);
        return { key, title: tk ? `${tk.id} ${tk.title}` : tab.task, icon: tk ? <StatusDot status={tk.status} /> : <ListTodo className={icon} /> };
      }
      case "taskdiff":
        return { key, title: t("taskdiff.tab", { task: tab.task }), icon: <GitCompare className={icon} /> };
      case "tasks":
        return { key, title: t("shell.tab.tasks", { name: nameOf(tab.root) }), icon: <ListTodo className={icon} /> };
      case "quality":
        return { key, title: t("shell.tab.quality", { name: nameOf(tab.root) }), icon: <BadgeCheck className={icon} /> };
      case "agents":
        return { key, title: t("shell.tab.agents"), icon: <Bot className={icon} /> };
      case "skills":
        return { key, title: t("shell.tab.skills"), icon: <Puzzle className={icon} /> };
      case "terminal":
        if (tab.remote) return { key, title: tab.title ?? tab.remote, icon: <SquareTerminal className={icon} /> };
        return tab.agent
          ? { key, title: `${brandFor(tab.agent).name} · ${nameOf(tab.root)}`, icon: <AgentLogo id={tab.agent} className={icon} /> }
          : { key, title: t("shell.tab.terminal", { name: nameOf(tab.root) }), icon: <SquareTerminal className={icon} /> };
      case "browser": {
        let host = "";
        try {
          host = tab.url ? (tab.url.includes("/_file/") ? decodeURIComponent(tab.url.split("/").pop() ?? "") : new URL(tab.url).host) : "";
        } catch {
          host = tab.url;
        }
        return { key, title: host || t("shell.tab.new_tab"), icon: <Globe className={icon} /> };
      }
      case "new":
        return { key, title: t("shell.tab.new_conversation"), icon: <MessageSquarePlus className={icon} /> };
      case "init":
        return { key, title: t("shell.tab.init", { name: nameOf(tab.root) }), icon: <Sparkles className={icon} /> };
      case "setup":
        return { key, title: t("shell.tab.settings"), icon: <SettingsIcon className={icon} /> };
    }
  };

  // What a pane shows for its active tab (current; null: none open). The
  // landing only for the empty middle while the window has no folder, here or
  // on a server; never over Settings or an open tab (home.ts).
  const viewFor = (current: Tab | null) => {
    const root = rootOfTab(current);
    const gone = missing(root);
    // A conversation (or one being written) stays, under a banner; its place
    // in the tree too, so what is typed there survives the banner's coming and going.
    const kept = current?.kind === "chat" || current?.kind === "new";
    const draft = gone && current?.kind === "file" ? draftOf(tabKey(current)) : undefined;
    const state = gone && (
      <ErrorBoundary fallback={() => <div className="p-6 text-sm text-muted-fg">{t("code.files.not_added", { root: parseRoot(root).path })}</div>}>
        <Suspense fallback={null}>
          <MissingFolder key={root} root={root} lists={projects} servers={servers.servers} banner={kept} draft={draft && { name: (current as { path: string }).path.split("/").pop()!, text: draft.text }} onAdded={projectAdded} onServers={() => manageServers(true)} />
        </Suspense>
      </ErrorBoundary>
    );
    if (!kept) return state || tabView(current);
    return (
      <div className="flex h-full flex-col overflow-clip">
        {state}
        <div className="min-h-0 flex-1">{tabView(current)}</div>
      </div>
    );
  };
  const tabView = (current: Tab | null) => {
    const taskTab = current?.kind === "task" ? current : null;
    const taskProject = taskTab ? projectOf(taskTab.project) : null;
    const task = taskProject?.tasks.find((t) => t.id === taskTab!.task) ?? null;
    const conversation = current?.kind === "chat" ? (conversations[current.id] ?? null) : null;
    const middle = middleView({ loaded: projects !== null, folders: workspaces.length + remoteFolders.length, tab: current?.kind ?? null });
    let main;
    if (current?.kind === "skills") {
      main = (
        <Suspense fallback={<div className="h-full" />}>
          <SkillsView />
        </Suspense>
      ); // needs no folder
    } else if (middle === "settings") {
      main = (
        <Suspense fallback={<div className="h-full" />}>
          <SettingsPage
            section={section}
            onSection={setSection}
            prefs={prefs}
            onSaved={() => void reloadPrefs()}
            onChanged={() => void refresh()}
            workspaces={localWorkspaces} // the default agent is one of this Mac's
            folders={workspaces.filter((w) => w.project || hostOf(w.root) !== "local")}
            root={activeRoot}
            onTerminal={runInNewTerminal}
            servers={serversSection}
            onOpenProjectConfig={(root, key) => {
              setPickedRoot(root);
              setRightOpen(true);
              setShowConfig({ key });
            }}
          />
        </Suspense>
      );
    } else if (middle === "landing") {
      main = <Landing onChanged={() => void refresh()} onServers={() => manageServers(servers.servers.length === 0)} />;
    } else if (!current) {
      main = (
        <Home
          workspaces={workspaces}
          conversations={Object.values(conversations)}
          chatOrder={chatOrder}
          onInit={setInitRoot}
          onOpenFolder={openTasks}
          onOpenTask={(project, task) => open({ kind: "task", project, task })}
          onOpenChat={(id) => open({ kind: "chat", id })}
          absence={absence}
          onDismissAway={dismissAway}
          servers={servers.servers}
          onConnectServer={connectServer}
          onManageServers={() => manageServers()}
          onAddServer={() => manageServers(true)}
        />
      );
    } else if (current.kind === "new") {
      main = (
        <NewThread
          workspaces={workspaces}
          root={current.root}
          agent={current.agent || prefs.defaultAgent || undefined}
          effort={current.effort}
          prompt={current.prompt}
          defaultAgent={prefs.defaultAgent ?? ""}
          onRoot={(root) => open({ kind: "new", root, agent: current.agent, effort: current.effort })}
          onStart={(agent, text, effort, extra) => start(current.root, agent, text, effort, extra)}
          onPromptTaken={() => setLayout((l) => panes.mapTabs(l, (x) => (x.kind === "new" ? { ...x, prompt: undefined } : x)))}
          onTerminal={(agentId) => open({ kind: "terminal", id: crypto.randomUUID(), root: current.root, agent: agentId })}
          servers={servers.servers}
        />
      );
    } else if (current.kind === "chat") {
      main = conversation ? (
        <Thread
          conversation={conversation}
          onSend={(text, extra) => send(conversation.id, text, extra)}
          onQueue={(action) => dispatch({ type: "queue", id: conversation.id, action })}
          onCancel={() => void ChatService.Cancel(conversation.id)}
          onOpenFile={(path) => open({ kind: "file", root: conversation.root, path })}
          onCode={(text, run) => codeToTerminal(conversation.root, text, run)}
          project={chatProject ? projectBase(chatProject) : ""}
          servers={servers}
          onOpenTask={(project, task) => open({ kind: "task", project, task })}
          onRunRequest={(root) => open({ kind: "tasks", root, confirmRun: true })}
          // Its agent would have to start again in a folder the Go side refuses.
          noSend={conversation.dormant && missing(conversation.root)}
        />
      ) : (
        <div className="p-6 text-sm text-muted-fg">{t("shell.conversation_ended")}</div>
      );
    } else if (current.kind === "terminal") {
      main = null; // drawn below, mounted while its tab is open
    } else if (current.kind === "browser") {
      const tab = current;
      main = <BrowserView tab={tab} root={live(tab.root || localRoot)} onChange={(next) => open(next)} />;
    } else if (current.kind === "diff") {
      const d = current;
      main = (
        <Suspense fallback={<div className="h-full" />}>
          <GitDiffView
            key={tabKey(d)}
            root={d.root}
            path={d.path}
            staged={d.staged}
            servers={servers.servers}
            onOpenFile={(path) => open({ kind: "file", root: d.root, path })}
            onOpenDiff={(path, staged) => open({ kind: "diff", root: d.root, path, staged })}
          />
        </Suspense>
      );
    } else if (current.kind === "file") {
      const root = current.root;
      main = <FileView key={draftsBack} root={root} path={current.path} onOpenFile={(path) => open({ kind: "file", root, path })} servers={servers} />;
    } else if (current.kind === "task") {
      main = taskProject && task ? (
        <TaskPage project={taskProject} task={task} onOpenTask={(id) => open({ kind: "task", project: projectBase(taskProject), task: id })} onChanged={() => void refresh()} onOpenWorktree={onOpenWorktree} onOpenTerminal={onOpenTerminal} onOpenTaskDiff={(project, id) => open({ kind: "taskdiff", project, task: id })} servers={servers} />
      ) : <div className="p-6 text-sm text-muted-fg">{t("shell.task_gone")}</div>;
    } else if (current.kind === "taskdiff") {
      const d = current;
      const p = projectOf(d.project);
      main = p ? <TaskDiffTab key={tabKey(d)} root={p.root} task={d.task} onOpenFile={(worktree, path) => open({ kind: "file", root: worktree, path })} /> : <div className="p-6 text-sm text-muted-fg">{t("shell.task_gone")}</div>;
    } else if (current.kind === "tasks") {
      const w = workspaces.find((x) => x.root === current.root) ?? null;
      main = (
        <Tasks
          workspace={w}
          servers={servers.servers}
          selected=""
          onSelect={(id) => w?.project && open({ kind: "task", project: projectBase(w.project), task: id })}
          onInit={setInitRoot}
          // Plan: a new conversation in the folder whose first message primes
          // the agent for orch's planning pipeline; it starts as any other
          // (start → withAgentTrust: a folder's own agent command asks first).
          onPlan={(root) => newConversation(root, undefined, undefined, t("tasks.plan.prompt"))}
          confirmRun={current.confirmRun}
          onConfirmHandled={() => setLayout((l) => panes.mapTabs(l, (x) => (x.kind === "tasks" && x.root === current.root ? { ...x, confirmRun: undefined } : x)))}
          onChanged={() => void refresh()}
        />
      );
    } else if (current.kind === "quality") {
      const w = workspaces.find((x) => x.root === current.root) ?? null;
      main = (
        <Suspense fallback={<div className="h-full" />}>
          <Quality workspace={w} selected="" onSelect={(id) => w?.project && open({ kind: "task", project: projectBase(w.project), task: id })} />
        </Suspense>
      );
    } else {
      main = <TaskList projects={list} running onSelect={(s) => s && open({ kind: "task", project: s.project, task: s.task })} />;
    }
    return main;
  };

  // The folder the setup dialog is for: one of the window's, or a server
  // folder just created that the saved list does not name yet.
  const initWorkspace =
    workspaces.find((w) => w.root === initRoot) ??
    (initRoot && parseRoot(initRoot).host !== "local" ? { root: initRoot, name: parseRoot(initRoot).path.split("/").filter(Boolean).pop() ?? initRoot, project: null } : null);

  return (
    <AddProjectContext.Provider value={addProject}>
      <div className="flex h-full flex-col overflow-clip">
        <div className="flex min-h-0 flex-1">
          {/* The rail stays when ⌘B hides the panel (FR-2). */}
          <Rail
            view={railView}
            panelShown={leftOpen}
            onTogglePanel={() => setLeftOpen((o) => !o)}
            onView={openView}
            onSettings={setup}
            attention={railAttention(list)}
            onOpenTask={openTask}
            onOpenProject={openProject}
          />
          {leftOpen && (
            <Sidebar
              width={left.width}
              onResize={left.onPointerDown}
              workspaces={workspaces}
              activeRoot={activeRoot}
              remoteFolders={remoteFolders}
              servers={servers.servers}
              overviews={overviews}
              projects={list}
              conversations={Object.values(conversations)}
              chatId={conversation?.id ?? ""}
              view={
                current?.kind === "tasks" || current?.kind === "quality" || current?.kind === "agents" || current?.kind === "skills" || current?.kind === "chat"
                  ? current.kind
                  : "home"
              }
              query={query}
              searchRef={searchRef}
              onQuery={setQuery}
              onView={openView}
              onConversation={(id) => open({ kind: "chat", id })}
              onWorkspace={(root) => {
                setPickedRoot(root);
                // On a folder's Tasks or Quality, picking another folder shows that page of it.
                const next = followFolder(current, root);
                if (next) open(next);
              }}
              onInitOrch={setInitRoot}
              onOpenWorktree={onOpenWorktree}
              onOpenTerminal={onOpenTerminal}
              onConnectServer={connectServer}
              onNewConversation={newConversation}
              onToggle={() => setLeftOpen(false)}
            />
          )}
          <main className="flex min-w-0 flex-1 flex-col border-l border-line bg-bg">
            <div ref={middleBox} className="relative min-h-0 flex-1">
              {panes.leaves(layout).map((pane) => {
                const leaf = pane.id;
                const r = paneRects[leaf];
                const cur = pane.tabs.find((x) => tabKey(x) === pane.active) ?? null;
                const chat = cur?.kind === "chat" ? (conversations[cur.id] ?? null) : null;
                const many = paneCount > 1;
                const focused = many && layout.focus === leaf;
                const label = panes.paneLabel(layout, leaf);
                const name = t(label.key, label.vars);
                const topLeft = r.x === 0 && r.y === 0; // under the traffic lights when the sidebar is hidden
                const topRight = r.y === 0 && Math.abs(r.x + r.w - 1) < 1e-9;
                const waiting = !pane.tabs.length ? layoutMemory.pending[leaf] : undefined;
                return (
                  <section
                    key={leaf}
                    aria-label={name}
                    data-focused={many ? focused : undefined}
                    className={`absolute flex min-w-0 flex-col ${r.x > 0 ? "border-l border-line" : ""} ${r.y > 0 ? "border-t border-line" : ""}`}
                    style={at(r)}
                    onPointerDownCapture={() => focusPane(leaf)}
                    onFocusCapture={() => focusPane(leaf)}
                  >
                    {/* The focused pane's strip carries a thin accent line on top. */}
                    <div className={`drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-1 border-b border-line bg-sidebar pr-2 ${topLeft && !leftOpen ? "pane-strip-pl-rail" : "pl-1"} ${focused ? "shadow-[inset_0_1px_0_var(--color-accent)]" : ""}`}>
                      <TabBar
                        label={name}
                        servers={servers}
                        items={pane.tabs.map(item)}
                        active={pane.active}
                        onActivate={(key) => setLayout((l) => panes.activate(l, leaf, key))}
                        onClose={close}
                        onSplit={(key, edge) => setLayout((l) => panes.splitAt(l, leaf, edge, key, blankTab()))}
                        onMove={moveTab}
                        onDrop={(key) => setLayout((l) => panes.moveInto(l, leaf, key))}
                        onDragStart={setDraggingTab}
                        onDragEnd={() => setDraggingTab(null)}
                        after={<NewTabMenu root={activeRoot} defaultAgent={prefs.defaultAgent ?? ""} onPick={newTab} />}
                      />
                      {chat && (
                        <IconButton label={t("shell.end_conversation")} onClick={() => void endConversation(chat.id)}>
                          <X className="size-4" strokeWidth={1.75} />
                        </IconButton>
                      )}
                      {pane.tabs.length > 0 && (
                        <IconButton label={t("shell.split.split")} onClick={() => setLayout((l) => panes.split(panes.focusPane(l, leaf), blankTab()))}>
                          <Columns2 className="size-4" strokeWidth={1.75} />
                        </IconButton>
                      )}
                      {many && (
                        <IconButton label={t("shell.split.unsplit")} onClick={() => setLayout((l) => panes.closeSplit(l, leaf))}>
                          <PanelRightClose className="size-4" strokeWidth={1.75} />
                        </IconButton>
                      )}
                      {topRight && !rightOpen && (
                        <IconButton label={t("shell.show_panel")} onClick={() => setRightOpen(true)}>
                          <PanelRight className="size-4" strokeWidth={1.75} />
                        </IconButton>
                      )}
                    </div>
                    <div className="relative min-h-0 flex-1">
                      {waiting ? <div className="flex h-full items-center justify-center text-sm text-muted-fg">{t("shell.split.waiting", { server: waiting })}</div> : (
                        // resetKey, not key: a key would remount the conversation view at each tab switch.
                        <ErrorBoundary resetKey={cur ? tabKey(cur) : ""} fallback={paneCrash}>
                          <PaneBody render={() => viewFor(cur)} />
                        </ErrorBoundary>
                      )}
                    </div>
                  </section>
                );
              })}
              <PaneDividers layout={layout} setLayout={setLayout} box={middleBox} />
              {/* Every terminal is drawn here, once, in a stable order, over the
                  pane that holds it, from the same rect: moving it to another
                  pane only moves this box, so its view never unmounts and its
                  shell lives on (FR-27, D16). The box covers the pane; its
                  terminal sits below the pane's strip. */}
              {terminalKeys.map((key) => {
                const tab = everyTab.find((x) => tabKey(x) === key);
                const leaf = panes.paneOf(layout, key);
                if (tab?.kind !== "terminal" || leaf === null) return null;
                const holder = panes.leaves(layout).find((p) => p.id === leaf);
                const shown = holder?.active === key;
                return (
                  <div
                    key={key}
                    data-testid={`terminal-box-${tab.id}`}
                    data-pane={leaf}
                    className={`pointer-events-none absolute ${shown ? "" : "invisible"}`}
                    style={at(paneRects[leaf])}
                  >
                    <div
                      className="pointer-events-auto absolute inset-x-0 bottom-0"
                      style={{ top: "var(--titlebar-h)", ...(paneRects[leaf].x > 0 ? { left: 1 } : {}) }}
                      onPointerDownCapture={() => focusPane(leaf)}
                      onFocusCapture={() => focusPane(leaf)}
                    >
                      <ErrorBoundary fallback={paneCrash}>
                        <TerminalView tabId={tab.id} root={tab.root} agent={tab.agent} remoteId={tab.remote} servers={servers} active={shown && layout.focus === leaf} fontSize={prefs.fontSize || 12} />
                      </ErrorBoundary>
                    </div>
                  </div>
                );
              })}
              {/* Over everything while a tab is dragged (F20.2). */}
              <PaneDropLayer layout={layout} draggingTab={draggingTab} onDropTab={dropTab} />
            </div>
          </main>
          {rightOpen && (
            <RightSidebar
              key={treeVersion}
              width={right.width}
              onResize={right.onPointerDown}
              task={task}
              project={panelProject}
              onOpenTask={(id) => panelProject && open({ kind: "task", project: projectBase(panelProject), task: id })}
              onChanged={() => void refresh()}
              root={activeRoot}
              rootName={nameOf(activeRoot)}
              openFile={current?.kind === "file" && current.root === activeRoot ? current.path : ""}
              onOpenFile={(path) => open({ kind: "file", root: activeRoot, path })}
              onOpenBrowser={(path) => void openInBrowser(activeRoot, path)}
              onMoved={followMoves}
              onOpenDiff={(path, staged) => open({ kind: "diff", root: activeRoot, path, staged })}
              focusSearch={focusSearch}
              showScm={showScm}
              showConfig={showConfig}
              onConfigShown={() => setShowConfig(undefined)}
              servers={servers}
              onToggle={() => setRightOpen(false)}
            />
          )}
        </div>
        <Toaster>
          <TelemetryCard />
        </Toaster>
        <StatusBar
          projects={list}
          root={activeRoot}
          servers={servers.servers}
          localTerminals={everyTab.filter((x) => x.kind === "terminal" && !x.remote).length}
          off={prefs.statusBarOff ?? []}
          actions={{
            revealUsage: (cli) => {
              setLeftOpen(true);
              usageStore.reveal(cli);
            },
            openSettings: (s) => {
              setSessionsRequest(undefined);
              setSection(s);
              setup();
            },
            openServerSessions: (id) => {
              setSessionsRequest((r) => ({ server: id, n: (r?.n ?? 0) + 1 }));
              setSection("servers");
              setup();
            },
            openTerminal: (root) => open(terminalTarget(everyTab, lastTerminal.current, root)),
            showSourceControl: () => {
              setRightOpen(true);
              setShowScm((n) => n + 1);
            },
            onOpenURL: (url) => open({ kind: "browser", id: crypto.randomUUID(), url, history: startHistory(url), root: localRoot }),
          }}
        />
        {closing && (
          <ConfirmDiscard
            name={(() => {
              const tab = everyTab.find((x) => tabKey(x) === closing);
              return tab?.kind === "file" ? (tab.path.split("/").pop() ?? tab.path) : closing;
            })()}
            onConfirm={() => discard(closing)}
            onCancel={() => setClosing("")}
          />
        )}
        {initWorkspace && (
          <InitOrchDialog
            workspace={initWorkspace}
            onClose={() => setInitRoot("")}
            onDone={() => {
              void refresh();
              setPickedRoot(initRoot);
              setTreeVersion((v) => v + 1);
            }}
          />
        )}
        {quickOpen && <QuickOpen root={activeRoot} servers={servers.servers} label={activeRoot ? nameOf(activeRoot) : ""} onOpen={open} onClose={() => setQuickOpen(false)} />}
        {addChoice && <AddProjectFlow choice={addChoice} servers={servers.servers} onClose={() => setAddChoice(null)} onAdded={(root, r) => void projectAdded(root, r)} />}
      </div>
    </AddProjectContext.Provider>
  );
}
