// The names App uses for the pane tree (panes.ts re-exports paneTree.ts). The
// tree itself is tested in paneTree.test.ts; these are the cases App leans on
// with more than one pane: where a tab opens, closes and is replaced.
import { describe, expect, it } from "vitest";
import { activate, allTabs, close, EMPTY, focusPane, focusedPane, leaves, open, paneLabel, paneOf, replace, split, splitAt, type Layout } from "./panes";
import { routeToTerminal } from "./codeToTerminal";
import { initialServers } from "./servers";
import { tabKey, type Tab } from "./tabs";

const file = (path: string): Tab => ({ kind: "file", root: "/p", path });
const term = (id: string): Tab => ({ kind: "terminal", id, root: "/p" });
const blank: Tab = { kind: "browser", id: "blank", url: "" };
const keys = (l: Layout) => leaves(l).map((p) => p.tabs.map(tabKey));
const ids = (l: Layout) => leaves(l).map((p) => p.id);

// One pane with a, b, c open and b active.
const three = (): Layout => {
  let l = EMPTY;
  for (const p of ["a", "b", "c"]) l = open(l, file(p));
  return activate(l, "p0", "file:/p:b");
};

describe("open", () => {
  it("opens a new tab in the focused pane", () => {
    let l = split(three(), blank); // focus right
    const [left, right] = ids(l);
    l = open(l, file("d"));
    expect(keys(l)[1]).toEqual(["file:/p:b", "file:/p:d"]);
    l = open(focusPane(l, left), file("e"));
    expect(keys(l)[0]).toContain("file:/p:e");
    expect(focusedPane(l).active).toBe("file:/p:e");
    expect(right).not.toBe(left);
  });
  it("focuses an open tab in its own pane instead of adding a second one", () => {
    const s = split(three(), blank);
    const [left, right] = ids(s);
    const l = open(focusPane(s, left), file("b")); // b lives on the right
    expect(keys(l)).toEqual([["file:/p:a", "file:/p:c"], ["file:/p:b"]]);
    expect(l.focus).toBe(right);
  });
  it("keeps every key in one pane only", () => {
    let l = split(three(), blank);
    const [left, right] = ids(l);
    for (const p of ["a", "b", "c", "a", "d"]) l = open(focusPane(l, p === "d" ? left : right), file(p));
    const all = allTabs(l).map(tabKey);
    expect(new Set(all).size).toBe(all.length);
  });
});

describe("close and replace", () => {
  it("closes a tab in any pane, not only the focused one", () => {
    let l = split(three(), blank);
    const right = l.focus;
    l = close(l, "file:/p:a");
    expect(keys(l)).toEqual([["file:/p:c"], ["file:/p:b"]]);
    expect(l.focus).toBe(right);
  });
  it("paneOf finds the pane holding a key", () => {
    const l = split(three(), blank);
    const [left, right] = ids(l);
    expect(paneOf(l, "file:/p:b")).toBe(right);
    expect(paneOf(l, "file:/p:a")).toBe(left);
    expect(paneOf(l, "nope")).toBeNull();
  });
  it("replace puts a tab where another was, in that pane (a draft becomes its chat)", () => {
    let l = split(three(), blank);
    const [left, right] = ids(l);
    l = open(l, { kind: "new", root: "/p" });
    l = replace(focusPane(l, left), "new", { kind: "chat", id: "c1" });
    expect(keys(l)[1]).toEqual(["file:/p:b", "chat:c1"]);
    expect(l.focus).toBe(right);
  });
});

describe("paneLabel (D20)", () => {
  const names = (l: Layout) => leaves(l).map((p) => paneLabel(l, p.id));
  it("one pane is Tabs", () => {
    expect(names(three())).toEqual([{ key: "shell.split.tabs" }]);
  });
  it("two side by side are Left and Right; two stacked are Top and Bottom", () => {
    expect(names(split(three(), blank))).toEqual([{ key: "shell.split.left" }, { key: "shell.split.right" }]);
    expect(names(splitAt(three(), "p0", "bottom", "file:/p:b", blank))).toEqual([{ key: "shell.split.top" }, { key: "shell.split.bottom" }]);
  });
  it("three or more are Pane n of N in reading order", () => {
    const l = split(split(three(), blank), blank);
    expect(names(l)).toEqual([1, 2, 3].map((n) => ({ key: "shell.split.nth", vars: { n, count: 3 } })));
  });
});

describe("a chat's code to a terminal in another pane", () => {
  it("finds the project's terminal on the right and focuses it there", () => {
    let l = open(open(EMPTY, file("a")), term("t1"));
    l = split(l, blank); // t1 moves right
    const [left, right] = ids(l);
    l = activate(open(focusPane(l, left), { kind: "chat", id: "c1" }), left, "chat:c1");
    const r = routeToTerminal(allTabs(l), "/p", initialServers, { newId: () => "new" });
    expect(r).toMatchObject({ ok: true, tabId: "t1" });
    if (!r.ok) return;
    l = open(l, r.tab);
    expect(keys(l)[1]).toEqual(["terminal:t1"]);
    expect(l.focus).toBe(right);
  });
});
