import { describe, expect, it } from "vitest";
import { historyOf, navigate, type BrowserHistory } from "./browserHistory";
import { closeTab, followFolder, navTab, openTab, replaceTab, retargetTab, tabKey, type Tab, type Tabs } from "./tabs";

const empty: Tabs = { tabs: [], active: "" };
const keys = (s: Tabs) => s.tabs.map(tabKey);

describe("taskdiff tabs", () => {
  it("keys a task's diff by project and task", () => {
    expect(tabKey({ kind: "taskdiff", project: "p", task: "F1.T1" })).toBe("taskdiff:p:F1.T1");
  });

  it("opening the same task's diff twice keeps one tab, two tasks give two", () => {
    let s = openTab(empty, { kind: "taskdiff", project: "p", task: "A" });
    s = openTab(s, { kind: "taskdiff", project: "p", task: "A" });
    expect(keys(s)).toEqual(["taskdiff:p:A"]);
    s = openTab(s, { kind: "taskdiff", project: "p", task: "B" });
    expect(keys(s)).toEqual(["taskdiff:p:A", "taskdiff:p:B"]);
    expect(s.active).toBe("taskdiff:p:B");
  });
});

describe("tasks tabs", () => {
  it("a tasks tab asked to confirm a run is the same tab as without (one per root)", () => {
    expect(tabKey({ kind: "tasks", root: "/r", confirmRun: true })).toBe(tabKey({ kind: "tasks", root: "/r" }));
    let s = openTab(empty, { kind: "tasks", root: "/r" });
    s = openTab(s, { kind: "tasks", root: "/r", confirmRun: true });
    expect(keys(s)).toEqual(["tasks:/r"]);
    expect(s.tabs[0]).toEqual({ kind: "tasks", root: "/r", confirmRun: true });
  });
});

describe("quality tabs", () => {
  it("keys a folder's Quality page by its root, apart from its Tasks", () => {
    expect(tabKey({ kind: "quality", root: "/r" })).toBe("quality:/r");
    let s = openTab(empty, { kind: "tasks", root: "/r" });
    s = openTab(s, { kind: "quality", root: "/r" });
    s = openTab(s, { kind: "quality", root: "/r" });
    expect(keys(s)).toEqual(["tasks:/r", "quality:/r"]);
  });

  it("the sidebar's Tasks and Quality open their page on the folder in use", () => {
    expect(navTab("tasks", "/r")).toEqual({ kind: "tasks", root: "/r" });
    expect(navTab("quality", "/r")).toEqual({ kind: "quality", root: "/r" });
    expect(navTab("agents", "/r")).toEqual({ kind: "agents" });
    expect(navTab("skills", "/r")).toEqual({ kind: "skills" });
  });

  it("picking a folder while on Tasks or Quality shows that page of the new folder", () => {
    expect(followFolder({ kind: "tasks", root: "/a" }, "/b")).toEqual({ kind: "tasks", root: "/b" });
    expect(followFolder({ kind: "quality", root: "/a" }, "/b")).toEqual({ kind: "quality", root: "/b" });
    expect(followFolder({ kind: "chat", id: "1" }, "/b")).toBeNull();
    expect(followFolder(null, "/b")).toBeNull();
  });
});

describe("tabs", () => {
  it("opens beside the active tab, and brings an open one forward instead of a twin", () => {
    let s = openTab(empty, { kind: "file", root: "/r", path: "a.go" });
    s = openTab(s, { kind: "file", root: "/r", path: "b.go" });
    s = { ...s, active: "file:/r:a.go" };
    s = openTab(s, { kind: "chat", id: "1" });
    expect(keys(s)).toEqual(["file:/r:a.go", "chat:1", "file:/r:b.go"]);
    s = openTab(s, { kind: "file", root: "/r", path: "b.go" });
    expect(keys(s)).toHaveLength(3);
    expect(s.active).toBe("file:/r:b.go");
  });

  it("closing the active tab moves to its right, then its left, then nothing", () => {
    let s: Tabs = { tabs: [{ kind: "agents" }, { kind: "chat", id: "1" }, { kind: "setup" }], active: "chat:1" };
    s = closeTab(s, "chat:1");
    expect(s.active).toBe("setup");
    s = closeTab(s, "setup");
    expect(s.active).toBe("agents");
    s = closeTab(s, "agents");
    expect(s).toEqual({ tabs: [], active: "" });
  });

  it("closing another tab keeps the active one", () => {
    const s = closeTab({ tabs: [{ kind: "agents" }, { kind: "setup" }], active: "setup" }, "agents");
    expect(s).toEqual({ tabs: [{ kind: "setup" }], active: "setup" });
  });

  it("a browser tab keeps its history when it navigates, and one without history still opens", () => {
    let s = openTab(empty, { kind: "browser", id: "b", url: "http://a/" }); // as before history existed
    expect(historyOf(s.tabs[0] as { url: string })).toEqual({ stack: ["http://a/"], index: 0 });
    const tab = s.tabs[0] as Extract<Tab, { kind: "browser" }>;
    s = openTab(s, { ...tab, url: "http://b/", history: navigate(historyOf(tab), "http://b/") });
    expect(keys(s)).toEqual(["browser:b"]);
    expect(historyOf(s.tabs[0] as { url: string; history?: BrowserHistory }).stack).toEqual(["http://a/", "http://b/"]);
  });

  it("turns the draft into its conversation in place", () => {
    const s = replaceTab({ tabs: [{ kind: "agents" }, { kind: "new", root: "/r" }], active: "new" }, "new", { kind: "chat", id: "7" });
    expect(keys(s)).toEqual(["agents", "chat:7"]);
    expect(s.active).toBe("chat:7");
  });

  it("keeps one skills tab", () => {
    expect(tabKey({ kind: "skills" })).toBe("skills");
    let s = openTab(empty, { kind: "skills" });
    s = openTab(s, { kind: "skills" });
    expect(keys(s)).toEqual(["skills"]);
  });

  it("a diff tab is one per file and side: re-opening focuses it, staged and unstaged are two", () => {
    const work: Tab = { kind: "diff", root: "/r", path: "a.go", staged: false };
    const staged: Tab = { kind: "diff", root: "/r", path: "a.go", staged: true };
    expect(tabKey(work)).not.toBe(tabKey(staged));
    expect(tabKey({ ...work, root: "/other" })).not.toBe(tabKey(work));
    let s = openTab(empty, work);
    s = openTab(s, staged);
    s = openTab(s, { kind: "chat", id: "1" });
    s = openTab(s, work);
    expect(s.tabs).toHaveLength(3);
    expect(s.active).toBe(tabKey(work));
  });
});

describe("retargetTab", () => {
  const moves = [{ from: "src", to: "pkg/src" }];

  it("gives a file tab under a moved folder its new path", () => {
    expect(retargetTab({ kind: "file", root: "/r", path: "src/a.go" }, "/r", moves)).toEqual({ kind: "file", root: "/r", path: "pkg/src/a.go" });
  });

  it("gives a file tab that is a moved item its new path", () => {
    expect(retargetTab({ kind: "file", root: "/r", path: "a.go" }, "/r", [{ from: "a.go", to: "docs/a.go" }])).toEqual({ kind: "file", root: "/r", path: "docs/a.go" });
  });

  it("makes a diff tab under the moved folder follow, keeping its side", () => {
    expect(retargetTab({ kind: "diff", root: "/r", path: "src/a.go", staged: true }, "/r", moves)).toEqual({ kind: "diff", root: "/r", path: "pkg/src/a.go", staged: true });
  });

  it("returns a tab of another root as the same object", () => {
    const t: Tab = { kind: "file", root: "/other", path: "src/a.go" };
    expect(retargetTab(t, "/r", moves)).toBe(t);
  });

  it("returns a tab outside the moved folder as the same object, also one that only shares a name prefix", () => {
    const t: Tab = { kind: "file", root: "/r", path: "lib/a.go" };
    const near: Tab = { kind: "file", root: "/r", path: "src2/a.go" };
    expect(retargetTab(t, "/r", moves)).toBe(t);
    expect(retargetTab(near, "/r", moves)).toBe(near);
  });

  it("returns a tab that is no file as the same object", () => {
    const t: Tab = { kind: "tasks", root: "/r" };
    expect(retargetTab(t, "/r", moves)).toBe(t);
  });
});
