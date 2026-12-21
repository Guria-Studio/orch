// The middle of the window holds tabs, as in Orca: each thing opened (a
// file, a conversation, a task, a folder's tasks) is one, closable.
import type { BrowserHistory } from "./browserHistory";
import type { Move } from "./fileTransfer";

export type Tab =
  | { kind: "file"; root: string; path: string }
  | { kind: "diff"; root: string; path: string; staged: boolean } // a changed file's diff (Source Control); staged: the index against HEAD, else the working tree against the index
  | { kind: "chat"; id: string }
  | { kind: "task"; project: string; task: string } // project: projectBase of it ("/p/<id>" or "/r/<server>/p/<id>"), so a local and a server's project with one id stay apart
  | { kind: "tasks"; root: string; confirmRun?: boolean } // confirmRun: the run panel asks to start a run (an Estimate's Run in the chat, arch 004 D9); the key ignores it
  | { kind: "quality"; root: string } // a folder's CI, Review and Tests (once tabs of its Tasks)
  | { kind: "taskdiff"; project: string; task: string } // project as in "task"; a task's changes against its base, side by side
  | { kind: "agents" }
  | { kind: "skills" }
  | { kind: "new"; root: string; agent?: string; effort?: string; prompt?: string } // agent: "<id>[/<model>]"; prompt: a first message to send as the draft opens (the agent picker's)
  | { kind: "browser"; id: string; url: string; history?: BrowserHistory; root?: string } // history: missing means derive it from url; root: the folder whose servers its start page lists
  | { kind: "terminal"; id: string; root: string; agent?: string; remote?: string; title?: string } // agent: run that agent's CLI instead of a shell; remote: a terminal on a server ("<server>:<id>", already opened), title its tab's name
  | { kind: "init"; root: string }
  | { kind: "setup" };

export function tabKey(t: Tab): string {
  switch (t.kind) {
    case "file":
      return `file:${t.root}:${t.path}`;
    case "diff":
      return `diff:${t.staged ? "staged" : "work"}:${t.root}:${t.path}`;
    case "chat":
      return `chat:${t.id}`;
    case "browser":
      return `browser:${t.id}`;
    case "terminal":
      return `terminal:${t.id}`;
    case "task":
    case "taskdiff":
      return `${t.kind}:${t.project}:${t.task}`;
    case "tasks":
    case "quality":
    case "init":
      return `${t.kind}:${t.root}`;
    case "new":
      return "new"; // one draft at a time
    default:
      return t.kind;
  }
}

export type Tabs = { tabs: Tab[]; active: string };

// Opens t: an open tab with the same key is brought forward, else t is added
// after the active one.
export function openTab(s: Tabs, t: Tab): Tabs {
  const key = tabKey(t);
  const i = s.tabs.findIndex((x) => tabKey(x) === key);
  if (i >= 0) {
    const tabs = [...s.tabs];
    tabs[i] = t; // the new one may carry fresher fields (a draft's folder)
    return { tabs, active: key };
  }
  const at = s.tabs.findIndex((x) => tabKey(x) === s.active);
  const tabs = [...s.tabs];
  tabs.splice(at < 0 ? tabs.length : at + 1, 0, t);
  return { tabs, active: key };
}

// Closes the tab with key; closing the active one activates its right
// neighbour, else its left one, else nothing.
export function closeTab(s: Tabs, key: string): Tabs {
  const i = s.tabs.findIndex((x) => tabKey(x) === key);
  if (i < 0) return s;
  const tabs = s.tabs.filter((_, j) => j !== i);
  if (s.active !== key) return { tabs, active: s.active };
  const next = tabs[i] ?? tabs[i - 1];
  return { tabs, active: next ? tabKey(next) : "" };
}

// Puts t where the tab with key was (a draft becomes its conversation).
export function replaceTab(s: Tabs, key: string, t: Tab): Tabs {
  const i = s.tabs.findIndex((x) => tabKey(x) === key);
  if (i < 0) return openTab(s, t);
  const tabs = [...s.tabs];
  tabs[i] = t;
  return { tabs, active: tabKey(t) };
}

// The pages of the sidebar's navigation (Sidebar's onView): Tasks and Quality
// are the folder in use's, Agents and Skills the window's.
export type NavPage = "tasks" | "quality" | "agents" | "skills";
export function navTab(v: NavPage, root: string): Tab {
  if (v === "agents" || v === "skills") return { kind: v };
  return { kind: v, root };
}

// Picking a folder in the sidebar while a folder's Tasks or Quality is in
// front shows that page of the folder picked; on any other tab, null.
export function followFolder(current: Tab | null, root: string): Tab | null {
  if (current?.kind === "tasks" || current?.kind === "quality") return { kind: current.kind, root };
  return null;
}

// The path a move gives p: the new one when p is a moved item or under a moved
// folder (moves are disjoint, the first that fits counts), else p itself.
function movedPath(p: string, moves: Move[]): string {
  for (const m of moves) {
    if (p === m.from) return m.to;
    if (p.startsWith(m.from + "/")) return m.to + p.slice(m.from.length);
  }
  return p;
}

/** The tab after moves in root: a file or diff tab there follows its file; any other tab (or one elsewhere) is returned as the same object. */
export function retargetTab(t: Tab, root: string, moves: Move[]): Tab {
  if ((t.kind !== "file" && t.kind !== "diff") || t.root !== root) return t;
  const path = movedPath(t.path, moves);
  return path === t.path ? t : { ...t, path };
}
