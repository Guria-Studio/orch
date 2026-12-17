import { describe, expect, it } from "vitest";
import { activate, allTabs, clampRatio, close, cycle, EMPTY, focusPane, focusedPane, isSplit, mapTabs, moveTab, open, paneOf, replace, split, unsplit, type Layout } from "./panes";
import { routeToTerminal } from "./codeToTerminal";
import { initialServers } from "./servers";
import { tabKey, type Tab } from "./tabs";

const file = (path: string): Tab => ({ kind: "file", root: "/p", path });
const term = (id: string): Tab => ({ kind: "terminal", id, root: "/p" });
const blank: Tab = { kind: "browser", id: "blank", url: "" };
const keys = (l: Layout) => l.panes.map((p) => p.tabs.map(tabKey));

// One pane with a, b, c open and b active.
const three = (): Layout => {
  let l = EMPTY;
  for (const p of ["a", "b", "c"]) l = open(l, file(p));
  return activate(l, 0, "file:/p:b");
};

describe("split", () => {
  it("moves the active tab to a new right pane, focused; the left activates its neighbour", () => {
    const l = split(three(), blank);
    expect(isSplit(l)).toBe(true);
    expect(keys(l)).toEqual([["file:/p:a", "file:/p:c"], ["file:/p:b"]]);
    expect(l.panes[0].active).toBe("file:/p:c");
    expect(l.panes[1].active).toBe("file:/p:b");
    expect(l.focus).toBe(1);
  });
  it("with one tab, keeps it on the left and opens the blank tab on the right", () => {
    const l = split(open(EMPTY, file("a")), blank);
    expect(keys(l)).toEqual([["file:/p:a"], ["browser:blank"]]);
    expect(l.panes[1].active).toBe("browser:blank");
    expect(l.focus).toBe(1);
  });
  it("does nothing with no tab, or when already split", () => {
    expect(split(EMPTY, blank)).toBe(EMPTY);
    const l = split(three(), blank);
    expect(split(l, blank)).toBe(l);
  });
});

describe("open", () => {
  it("opens a new tab in the focused pane", () => {
    let l = split(three(), blank); // focus right
    l = open(l, file("d"));
    expect(keys(l)[1]).toEqual(["file:/p:b", "file:/p:d"]);
    l = open(focusPane(l, 0), file("e"));
    expect(keys(l)[0]).toContain("file:/p:e");
    expect(focusedPane(l).active).toBe("file:/p:e");
  });
  it("focuses an open tab in its own pane instead of adding a second one", () => {
    let l = focusPane(split(three(), blank), 0);
    l = open(l, file("b")); // b lives on the right
    expect(keys(l)).toEqual([["file:/p:a", "file:/p:c"], ["file:/p:b"]]);
    expect(l.focus).toBe(1);
    expect(l.panes[1].active).toBe("file:/p:b");
  });
  it("keeps every key in one pane only", () => {
    let l = split(three(), blank);
    for (const p of ["a", "b", "c", "a", "d"]) l = open(focusPane(l, p === "d" ? 0 : 1), file(p));
    const all = allTabs(l).map(tabKey);
    expect(new Set(all).size).toBe(all.length);
  });
});

describe("close", () => {
  it("closing the last tab of a pane collapses back to one pane", () => {
    let l = split(three(), blank);
    l = close(l, "file:/p:b");
    expect(isSplit(l)).toBe(false);
    expect(keys(l)).toEqual([["file:/p:a", "file:/p:c"]]);
    expect(l.focus).toBe(0);
  });
  it("closing the left pane's last tab keeps the right one's tabs", () => {
    let l = split(open(EMPTY, file("a")), blank);
    l = close(l, "file:/p:a");
    expect(keys(l)).toEqual([["browser:blank"]]);
    expect(l.panes[0].active).toBe("browser:blank");
  });
  it("closes a tab in either pane, not only the focused one", () => {
    let l = split(three(), blank);
    l = close(l, "file:/p:a");
    expect(keys(l)).toEqual([["file:/p:c"], ["file:/p:b"]]);
    expect(l.focus).toBe(1);
  });
  it("closing the only tab of a single pane leaves it empty", () => {
    expect(keys(close(open(EMPTY, file("a")), "file:/p:a"))).toEqual([[]]);
  });
});

describe("unsplit", () => {
  it("merges the right pane's tabs after the left's, keeping the focused tab active", () => {
    const l = unsplit(split(three(), blank));
    expect(isSplit(l)).toBe(false);
    expect(keys(l)).toEqual([["file:/p:a", "file:/p:c", "file:/p:b"]]);
    expect(l.panes[0].active).toBe("file:/p:b");
  });
  it("does nothing on one pane", () => {
    const l = three();
    expect(unsplit(l)).toBe(l);
  });
});

describe("moveTab", () => {
  it("moves a tab to the other pane, active and focused there", () => {
    let l = split(three(), blank);
    l = moveTab(l, "file:/p:a", blank);
    expect(keys(l)).toEqual([["file:/p:c"], ["file:/p:b", "file:/p:a"]]);
    expect(l.panes[1].active).toBe("file:/p:a");
    expect(l.focus).toBe(1);
  });
  it("moving a pane's last tab away collapses into the other pane", () => {
    let l = split(three(), blank);
    l = moveTab(l, "file:/p:b", blank);
    expect(isSplit(l)).toBe(false);
    expect(keys(l)).toEqual([["file:/p:a", "file:/p:c", "file:/p:b"]]);
    expect(l.panes[0].active).toBe("file:/p:b");
  });
  it("on one pane, splits with that tab on the right", () => {
    const l = moveTab(three(), "file:/p:a", blank);
    expect(keys(l)).toEqual([["file:/p:b", "file:/p:c"], ["file:/p:a"]]);
    expect(l.focus).toBe(1);
  });
  it("does nothing for a key that is not open", () => {
    const l = split(three(), blank);
    expect(moveTab(l, "file:/p:zzz", blank)).toBe(l);
  });
});

describe("the rest", () => {
  it("activate sets a pane's tab and focuses that pane", () => {
    const l = activate(split(three(), blank), 0, "file:/p:a");
    expect(l.focus).toBe(0);
    expect(l.panes[0].active).toBe("file:/p:a");
  });
  it("paneOf finds the pane holding a key", () => {
    const l = split(three(), blank);
    expect(paneOf(l, "file:/p:b")).toBe(1);
    expect(paneOf(l, "file:/p:a")).toBe(0);
    expect(paneOf(l, "nope")).toBe(-1);
  });
  it("replace puts a tab where another was, in that pane (a draft becomes its chat)", () => {
    let l = split(three(), blank);
    l = open(l, { kind: "new", root: "/p" });
    l = focusPane(l, 0);
    l = replace(l, "new", { kind: "chat", id: "c1" });
    expect(keys(l)[1]).toEqual(["file:/p:b", "chat:c1"]);
    expect(l.focus).toBe(1);
  });
  it("cycle moves within the focused pane only", () => {
    let l = open(split(three(), blank), file("d")); // right: b, d (d active)
    l = cycle(l, 1);
    expect(l.panes[1].active).toBe("file:/p:b");
    expect(l.panes[0].active).toBe("file:/p:c");
  });
  it("mapTabs changes tabs in both panes", () => {
    const l = mapTabs(split(three(), blank), (t) => (t.kind === "file" ? { ...t, path: t.path.toUpperCase() } : t));
    expect(keys(l)).toEqual([["file:/p:A", "file:/p:C"], ["file:/p:B"]]);
  });
});

describe("a chat's code to a terminal in either pane", () => {
  it("finds the project's terminal on the right and focuses it there", () => {
    let l = open(open(EMPTY, file("a")), term("t1"));
    l = split(l, blank); // t1 moves right
    l = activate(open(focusPane(l, 0), { kind: "chat", id: "c1" }), 0, "chat:c1");
    const r = routeToTerminal(allTabs(l), "/p", initialServers, { newId: () => "new" });
    expect(r).toMatchObject({ ok: true, tabId: "t1" });
    if (!r.ok) return;
    l = open(l, r.tab);
    expect(keys(l)[1]).toEqual(["terminal:t1"]);
    expect(l.focus).toBe(1);
    expect(l.panes[1].active).toBe("terminal:t1");
  });
});

describe("clampRatio", () => {
  it("keeps each pane at least min wide", () => {
    expect(clampRatio(0.05, 1000, 200)).toBe(0.2);
    expect(clampRatio(0.95, 1000, 200)).toBe(0.8);
    expect(clampRatio(0.6, 1000, 200)).toBe(0.6);
  });
  it("falls back to halves when there is no room or no number", () => {
    expect(clampRatio(0.3, 300, 200)).toBe(0.5);
    expect(clampRatio(Number.NaN, 1000, 200)).toBe(0.5);
    expect(clampRatio(0.3, 0, 200)).toBe(0.5);
  });
});
