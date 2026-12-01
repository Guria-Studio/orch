import { useEffect, useMemo, useRef, useState } from "react";
import { PanelLeft, PanelRight, X } from "lucide-react";
import { ChatService } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { toWorkspaces, useProjects } from "./api";
import { useConversations } from "./chat";
import { useResize } from "./useResize";
import { IconButton } from "./shell/bits";
import { addFolder, Landing, TaskList, TaskView } from "./shell/Main";
import { RightSidebar } from "./shell/RightSidebar";
import { Sidebar, visibleTasks, type Selection, type View } from "./shell/Sidebar";
import { StatusBar } from "./shell/StatusBar";
import { NewThread, Thread } from "./shell/Thread";
import { FileView } from "./shell/Files";
import { InitOrch } from "./shell/InitOrch";
import { Tasks } from "./shell/Tasks";

// The window, after Orca's layout: sidebar (projects → conversations and
// tasks), the work in the middle (a conversation, after T3 Code, or a task),
// the selected task's panel on the right, a status bar below.
export default function App() {
  const { projects, unavailable, refresh } = useProjects();
  const { conversations, dispatch } = useConversations();
  const [chatId, setChatId] = useState("");
  const [draftProject, setDraftProject] = useState(""); // a workspace root
  const [pickedRoot, setPickedRoot] = useState("");
  const [openFile, setOpenFile] = useState<{ root: string; path: string } | null>(null);
  const left = useResize("orch.sidebar", "left");
  const right = useResize("orch.panel", "right");
  const [leftOpen, setLeftOpen] = useState(true);
  const [rightOpen, setRightOpen] = useState(true);
  const [view, setView] = useState<View>("home");
  const [selected, setSelected] = useState<Selection>(null);
  const [query, setQuery] = useState("");
  const [setup, setSetup] = useState(false);
  const [notice, setNotice] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);

  const list = projects ?? [];
  const workspaces = useMemo(() => toWorkspaces(list, unavailable), [list, unavailable]);
  const running = list.reduce((n, p) => n + (p.in_progress || 0), 0);
  const project = list.find((p) => p.project_id === selected?.project) ?? null;
  const task = project?.tasks.find((t) => t.id === selected?.task) ?? null;
  // The sidebar's order, for ⌘⇧↑/↓.
  const order = useMemo(
    () => list.flatMap((p) => visibleTasks(p, query, false).map((t) => ({ project: p.project_id, task: t.id }))),
    [list, query],
  );

  // The system's folder picker; a folder that is refused opens the setup
  // with the reason.
  const add = async () => {
    try {
      if (await addFolder()) await refresh();
    } catch (err) {
      setNotice(String((err as Error)?.message ?? err));
      setSetup(true);
    }
  };

  const select = (s: Selection) => {
    setSelected(s);
    setView(s ? "task" : "home");
    setSetup(false);
  };

  // Conversations, keyed by workspace root. A new one starts in the given
  // folder, else the active one, else the first.
  const conversation = conversations[chatId] ?? null;
  // The folder the Files tab shows: the one in use, else the one clicked.
  const activeRoot =
    (view === "chat" && conversation?.projectId) ||
    (view === "task" && project?.root) ||
    (view === "new" && draftProject) ||
    (view === "file" && openFile?.root) ||
    (view === "init" && pickedRoot) ||
    pickedRoot ||
    workspaces[0]?.root ||
    "";
  const newConversation = (root?: string) => {
    setDraftProject(root || activeRoot || workspaces[0]?.root || "");
    setView("new");
    setSetup(false);
  };
  const openConversation = (id: string) => {
    setChatId(id);
    setView("chat");
    setSetup(false);
  };
  const send = async (id: string, text: string) => {
    dispatch({ type: "say", id, text });
    try {
      await ChatService.Send(id, text);
    } catch (err) {
      dispatch({ type: "set", id, patch: { busy: false } });
      throw err;
    }
  };
  const start = async (agent: string, text: string) => {
    const w = workspaces.find((x) => x.root === draftProject);
    if (!w) throw new Error("choose a folder");
    const opened = await ChatService.Open(w.root, agent);
    dispatch({
      type: "add",
      conversation: {
        id: opened.id,
        projectId: w.root,
        root: w.root,
        agent: opened.agent ? `${opened.agent} ${opened.version}`.trim() : agent,
        version: opened.version,
        options: opened.options ?? [],
        title: "",
        items: [],
        busy: false,
      },
    });
    openConversation(opened.id);
    await send(opened.id, text);
  };
  const endConversation = async (id: string) => {
    dispatch({ type: "remove", id });
    setView("home");
    await ChatService.Close(id).catch(() => {});
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.metaKey) return;
      const k = e.key.toLowerCase();
      if (k === "o") void add();
      else if (k === "n") newConversation();
      else if (k === "b" && e.altKey) setRightOpen((o) => !o);
      else if (k === "b") setLeftOpen((o) => !o);
      else if (k === "k") {
        setLeftOpen(true);
        setTimeout(() => searchRef.current?.focus());
      } else if (e.shiftKey && (e.key === "ArrowUp" || e.key === "ArrowDown") && order.length) {
        const i = order.findIndex((o) => o.project === selected?.project && o.task === selected?.task);
        const next = e.key === "ArrowDown" ? (i + 1) % order.length : (i <= 0 ? order.length : i) - 1;
        select(order[next]);
      } else return;
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const noProjects = projects !== null && workspaces.length === 0;
  let main;
  if (setup || noProjects || view === "home" || (view === "task" && !task)) {
    main = (
      <Landing
        setup={setup || noProjects}
        notice={notice}
        onSetup={() => {
          setNotice("");
          setSetup(true);
        }}
        onAdd={() => void add()}
        onNew={() => newConversation()}
        onChanged={() => void refresh()}
      />
    );
  } else if (view === "new") {
    main = <NewThread workspaces={workspaces} root={draftProject} onRoot={setDraftProject} onStart={start} />;
  } else if (view === "init" && workspaces.some((w) => w.root === pickedRoot)) {
    main = (
      <InitOrch
        workspace={workspaces.find((w) => w.root === pickedRoot)!}
        onDone={() => void refresh()}
        onCancel={() => setView("home")}
      />
    );
  } else if (view === "tasks") {
    const w = workspaces.find((x) => x.root === activeRoot) ?? null;
    main = (
      <Tasks
        workspace={w}
        selected={w?.project && selected?.project === w.project.project_id ? selected.task : ""}
        onSelect={(task) => w?.project && select({ project: w.project.project_id, task })}
        onInit={(root) => {
          setPickedRoot(root);
          setView("init");
        }}
      />
    );
  } else if (view === "file" && openFile) {
    main = <FileView root={openFile.root} path={openFile.path} onOpenFile={(path) => setOpenFile({ root: openFile.root, path })} />;
  } else if (view === "chat" && conversation) {
    main = (
      <Thread
        conversation={conversation}
        onSend={(text) => send(conversation.id, text)}
        onCancel={() => void ChatService.Cancel(conversation.id)}
        onOpenFile={(path) => {
          setOpenFile({ root: conversation.root, path });
          setView("file");
        }}
      />
    );
  } else if (view === "task" && project && task) {
    main = <TaskView project={project} task={task} />;
  } else {
    main = <TaskList projects={list} running onSelect={select} />;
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
            chatId={chatId}
            view={view}
            selected={selected}
            query={query}
            searchRef={searchRef}
            onQuery={setQuery}
            onView={(v) => {
              setView(v);
              setSetup(false);
            }}
            onSelect={select}
            onConversation={openConversation}
            onWorkspace={setPickedRoot}
            onInitOrch={(root) => {
              setPickedRoot(root);
              setView("init");
              setSetup(false);
            }}
            onNewConversation={newConversation}
            onToggle={() => setLeftOpen(false)}
            onAdd={() => void add()}
            onSetup={() => {
              setNotice("");
              setSetup(true);
            }}
          />
        )}
        <main className="flex min-w-0 flex-1 flex-col border-l border-line bg-bg">
          <div className={`drag flex h-[var(--titlebar-h)] shrink-0 items-center gap-1 border-b border-line px-2 ${leftOpen ? "" : "pl-[80px]"}`}>
            {!leftOpen && (
              <IconButton label="Show sidebar (⌘B)" onClick={() => setLeftOpen(true)}>
                <PanelLeft className="size-4" strokeWidth={1.75} />
              </IconButton>
            )}
            <span className="truncate px-1 text-xs text-muted-fg">
              {view === "task" && task
                ? `${project?.project_name || project?.project_id} › ${task.id}`
                : view === "chat" && conversation
                  ? `${workspaces.find((w) => w.root === conversation.projectId)?.name || conversation.projectId} › ${conversation.title || "New conversation"}`
                  : view === "file" && openFile
                    ? `${workspaces.find((w) => w.root === openFile.root)?.name ?? ""} › ${openFile.path}`
                    : view === "new"
                    ? "New conversation"
                    : ""}
            </span>
            <span className="ml-auto" />
            {view === "chat" && conversation && (
              <IconButton label="End conversation (stops the agent)" onClick={() => void endConversation(conversation.id)}>
                <X className="size-4" strokeWidth={1.75} />
              </IconButton>
            )}
            {!rightOpen && (
              <span>
                <IconButton label="Show panel (⌥⌘B)" onClick={() => setRightOpen(true)}>
                  <PanelRight className="size-4" strokeWidth={1.75} />
                </IconButton>
              </span>
            )}
          </div>
          <div className="min-h-0 flex-1">{main}</div>
        </main>
        {rightOpen && (
          <RightSidebar
            width={right.width}
            onResize={right.onPointerDown}
            task={task}
            root={activeRoot}
            rootName={workspaces.find((w) => w.root === activeRoot)?.name ?? ""}
            openFile={view === "file" && openFile?.root === activeRoot ? openFile.path : ""}
            onOpenFile={(path) => {
              setOpenFile({ root: activeRoot, path });
              setView("file");
              setSetup(false);
            }}
            onToggle={() => setRightOpen(false)}
          />
        )}
      </div>
      <StatusBar projects={list} />
    </div>
  );
}
