import { useEffect, useMemo, useRef, useState } from "react";
import { Bot, FileImage, FileText, FolderCog, ListTodo, MessageSquare, MessageSquarePlus, PanelLeft, PanelRight, Sparkles, X } from "lucide-react";
import { ChatService } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { toWorkspaces, useProjects } from "./api";
import { useConversations } from "./chat";
import { isImage } from "./highlight";
import { closeTab, openTab, replaceTab, tabKey, type Tab, type Tabs } from "./tabs";
import { useResize } from "./useResize";
import { IconButton, StatusDot } from "./shell/bits";
import { FileView } from "./shell/Files";
import { InitOrch } from "./shell/InitOrch";
import { addFolder, Landing, TaskList, TaskView } from "./shell/Main";
import { RightSidebar } from "./shell/RightSidebar";
import { folderChats, Sidebar } from "./shell/Sidebar";
import { StatusBar } from "./shell/StatusBar";
import { TabBar, type TabItem } from "./shell/TabBar";
import { Tasks } from "./shell/Tasks";
import { NewThread, Thread } from "./shell/Thread";

const icon = "size-3.5";

// The window, after Orca's layout: the sidebar (folders → conversations),
// the middle as tabs (files, conversations after T3 Code, tasks), the right
// panel (the folder's files, a task's agent side), a status bar below.
export default function App() {
  const { projects, unavailable, refresh } = useProjects();
  const { conversations, dispatch } = useConversations();
  const [state, setState] = useState<Tabs>({ tabs: [], active: "" });
  const [pickedRoot, setPickedRoot] = useState("");
  const [notice, setNotice] = useState("");
  const left = useResize("orch.sidebar", "left");
  const right = useResize("orch.panel", "right");
  const [leftOpen, setLeftOpen] = useState(true);
  const [rightOpen, setRightOpen] = useState(true);
  const [query, setQuery] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);

  const list = projects ?? [];
  const workspaces = useMemo(() => toWorkspaces(list, unavailable), [list, unavailable]);
  const running = list.reduce((n, p) => n + (p.in_progress || 0), 0);
  const current = state.tabs.find((t) => tabKey(t) === state.active) ?? null;
  const open = (t: Tab) => setState((s) => openTab(s, t));
  const close = (key: string) => setState((s) => closeTab(s, key));

  const projectOf = (id: string) => list.find((p) => p.project_id === id) ?? null;
  const taskTab = current?.kind === "task" ? current : null;
  const taskProject = taskTab ? projectOf(taskTab.project) : null;
  const task = taskProject?.tasks.find((t) => t.id === taskTab!.task) ?? null;
  const conversation = current?.kind === "chat" ? (conversations[current.id] ?? null) : null;

  // The folder in use: the current tab's, else the one picked, else the first.
  const activeRoot =
    (current?.kind === "file" && current.root) ||
    (conversation && conversation.root) ||
    (taskProject && taskProject.root) ||
    ((current?.kind === "tasks" || current?.kind === "new" || current?.kind === "init") && current.root) ||
    pickedRoot ||
    workspaces[0]?.root ||
    "";
  const nameOf = (root: string) => workspaces.find((w) => w.root === root)?.name ?? root.split("/").pop() ?? root;

  // The system's folder picker; a folder that is refused opens the setup
  // with the reason.
  const add = async () => {
    try {
      if (await addFolder()) await refresh();
    } catch (err) {
      setNotice(String((err as Error)?.message ?? err));
      open({ kind: "setup" });
    }
  };
  const setup = () => {
    setNotice("");
    open({ kind: "setup" });
  };
  const newConversation = (root?: string) => open({ kind: "new", root: root || activeRoot || workspaces[0]?.root || "" });

  const send = async (id: string, text: string) => {
    dispatch({ type: "say", id, text });
    try {
      await ChatService.Send(id, text);
    } catch (err) {
      dispatch({ type: "set", id, patch: { busy: false } });
      throw err;
    }
  };
  const start = async (root: string, agent: string, text: string) => {
    const opened = await ChatService.Open(root, agent);
    dispatch({
      type: "add",
      conversation: {
        id: opened.id,
        projectId: root,
        root,
        agent: opened.agent ? `${opened.agent} ${opened.version}`.trim() : agent,
        version: opened.version,
        options: opened.options ?? [],
        title: "",
        items: [],
        busy: false,
      },
    });
    setState((s) => replaceTab(s, "new", { kind: "chat", id: opened.id }));
    await send(opened.id, text);
  };
  // Ends a conversation: stops its agent and closes its tab. Closing the tab
  // alone keeps it in the sidebar.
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

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.metaKey) return;
      const k = e.key.toLowerCase();
      if (k === "o") void add();
      else if (k === "n") newConversation();
      else if (k === "w" && state.active) close(state.active);
      else if (k === "b" && e.altKey) setRightOpen((o) => !o);
      else if (k === "b") setLeftOpen((o) => !o);
      else if (k === "k") {
        setLeftOpen(true);
        setTimeout(() => searchRef.current?.focus());
      } else if (e.shiftKey && (e.key === "[" || e.key === "]" || e.key === "{" || e.key === "}") && state.tabs.length) {
        const i = state.tabs.findIndex((t) => tabKey(t) === state.active);
        const n = state.tabs.length;
        const next = e.key === "]" || e.key === "}" ? (i + 1) % n : (i - 1 + n) % n;
        setState((s) => ({ ...s, active: tabKey(s.tabs[next]) }));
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

  // Each tab's title and icon.
  const item = (t: Tab): TabItem => {
    const key = tabKey(t);
    switch (t.kind) {
      case "file": {
        const name = t.path.split("/").pop() ?? t.path;
        return { key, title: name, icon: isImage(t.path) ? <FileImage className={icon} /> : <FileText className={icon} /> };
      }
      case "chat": {
        const c = conversations[t.id];
        return { key, title: c?.title || "New conversation", icon: <MessageSquare className={`${icon} text-accent-soft`} />, busy: c?.busy };
      }
      case "task": {
        const tk = projectOf(t.project)?.tasks.find((x) => x.id === t.task);
        return { key, title: tk ? `${tk.id} ${tk.title}` : t.task, icon: tk ? <StatusDot status={tk.status} /> : <ListTodo className={icon} /> };
      }
      case "tasks":
        return { key, title: `Tasks · ${nameOf(t.root)}`, icon: <ListTodo className={icon} /> };
      case "agents":
        return { key, title: "Agents", icon: <Bot className={icon} /> };
      case "new":
        return { key, title: "New conversation", icon: <MessageSquarePlus className={icon} /> };
      case "init":
        return { key, title: `Set up orch · ${nameOf(t.root)}`, icon: <Sparkles className={icon} /> };
      case "setup":
        return { key, title: "Folders", icon: <FolderCog className={icon} /> };
    }
  };

  const noProjects = projects !== null && workspaces.length === 0;
  let main;
  if (noProjects || !current || current.kind === "setup") {
    main = (
      <Landing
        setup={noProjects || current?.kind === "setup"}
        notice={notice}
        onSetup={setup}
        onAdd={() => void add()}
        onNew={() => newConversation()}
        onChanged={() => void refresh()}
      />
    );
  } else if (current.kind === "new") {
    main = (
      <NewThread
        workspaces={workspaces}
        root={current.root}
        onRoot={(root) => open({ kind: "new", root })}
        onStart={(agent, text) => start(current.root, agent, text)}
      />
    );
  } else if (current.kind === "chat") {
    main = conversation ? (
      <Thread
        conversation={conversation}
        onSend={(text) => send(conversation.id, text)}
        onCancel={() => void ChatService.Cancel(conversation.id)}
        onOpenFile={(path) => open({ kind: "file", root: conversation.root, path })}
      />
    ) : (
      <div className="p-6 text-sm text-muted-fg">This conversation has ended.</div>
    );
  } else if (current.kind === "file") {
    const root = current.root;
    main = <FileView root={root} path={current.path} onOpenFile={(path) => open({ kind: "file", root, path })} />;
  } else if (current.kind === "task") {
    main = taskProject && task ? <TaskView project={taskProject} task={task} /> : <div className="p-6 text-sm text-muted-fg">This task is gone.</div>;
  } else if (current.kind === "tasks") {
    const w = workspaces.find((x) => x.root === current.root) ?? null;
    main = (
      <Tasks
        workspace={w}
        selected=""
        onSelect={(id) => w?.project && open({ kind: "task", project: w.project.project_id, task: id })}
        onInit={(root) => open({ kind: "init", root })}
      />
    );
  } else if (current.kind === "init") {
    const w = workspaces.find((x) => x.root === current.root);
    main = w ? <InitOrch workspace={w} onDone={() => void refresh()} onCancel={() => close(state.active)} /> : null;
  } else {
    main = <TaskList projects={list} running onSelect={(s) => s && open({ kind: "task", project: s.project, task: s.task })} />;
  }

  return (
    <div className="flex h-full flex-col">
      <div className="flex min-h-0 flex-1">
        {leftOpen && (
          <Sidebar
            width={left.width}
            onResize={left.onPointerDown}
            workspaces={workspaces}
            activeRoot={activeRoot}
            running={running}
            conversations={Object.values(conversations)}
            chatId={conversation?.id ?? ""}
            view={current?.kind === "tasks" ? "tasks" : current?.kind === "agents" ? "agents" : current?.kind === "chat" ? "chat" : "home"}
            query={query}
            searchRef={searchRef}
            onQuery={setQuery}
            onView={(v) => (v === "agents" ? open({ kind: "agents" }) : open({ kind: "tasks", root: activeRoot }))}
            onConversation={(id) => open({ kind: "chat", id })}
            onWorkspace={(root) => {
              setPickedRoot(root);
              // On a folder's tasks, picking another folder shows its tasks.
              if (current?.kind === "tasks") open({ kind: "tasks", root });
            }}
            onInitOrch={(root) => open({ kind: "init", root })}
            onNewConversation={newConversation}
            onToggle={() => setLeftOpen(false)}
            onAdd={() => void add()}
            onSetup={setup}
          />
        )}
        <main className="flex min-w-0 flex-1 flex-col border-l border-line bg-bg">
          <div className={`drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-1 border-b border-line bg-sidebar pr-2 ${leftOpen ? "pl-1" : "pl-[80px]"}`}>
            {!leftOpen && (
              <IconButton label="Show sidebar (⌘B)" onClick={() => setLeftOpen(true)}>
                <PanelLeft className="size-4" strokeWidth={1.75} />
              </IconButton>
            )}
            <TabBar items={state.tabs.map(item)} active={state.active} onActivate={(key) => setState((s) => ({ ...s, active: key }))} onClose={close} />
            {conversation && (
              <IconButton label="End conversation (stops the agent)" onClick={() => void endConversation(conversation.id)}>
                <X className="size-4" strokeWidth={1.75} />
              </IconButton>
            )}
            {!rightOpen && (
              <IconButton label="Show panel (⌥⌘B)" onClick={() => setRightOpen(true)}>
                <PanelRight className="size-4" strokeWidth={1.75} />
              </IconButton>
            )}
          </div>
          <div className="min-h-0 flex-1">{main}</div>
        </main>
        {rightOpen && (
          <RightSidebar
            width={right.width}
            onResize={right.onPointerDown}
            task={task}
            projectId={taskProject?.project_id ?? ""}
            onChanged={() => void refresh()}
            root={activeRoot}
            rootName={nameOf(activeRoot)}
            openFile={current?.kind === "file" && current.root === activeRoot ? current.path : ""}
            onOpenFile={(path) => open({ kind: "file", root: activeRoot, path })}
            onToggle={() => setRightOpen(false)}
          />
        )}
      </div>
      <StatusBar projects={list} />
    </div>
  );
}
