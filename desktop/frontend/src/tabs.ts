// The middle of the window holds tabs, as in Orca: each thing opened (a
// file, a conversation, a task, a folder's tasks) is one, closable.
import type { BrowserHistory } from "./browserHistory";

export type Tab =
  | { kind: "file"; root: string; path: string }
  | { kind: "diff"; root: string; path: string; staged: boolean } // a changed file's diff (Source Control); staged: the index against HEAD, else the working tree against the index
  | { kind: "chat"; id: string }
  | { kind: "task"; project: string; task: string } // project: projectBase of it ("/p/<id>" or "/r/<server>/p/<id>"), so a local and a server's project with one id stay apart
  | { kind: "tasks"; root: string }
  | { kind: "taskdiff"; project: string; task: string } // project as in "task"; a task's changes against its base, side by side
  | { kind: "agents" }
  | { kind: "skills" }
  | { kind: "vault"; focus?: string[]; note?: string; query?: string } // the NSD vault's document graph (not the task graph); one per window, re-opening it updates these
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
