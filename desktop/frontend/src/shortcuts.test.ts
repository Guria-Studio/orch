import { describe, expect, it } from "vitest";
import { globalShortcut, isOpenShortcut, shortcutTab, type GlobalShortcut } from "./shortcuts";
import { openTab, tabKey, type Tabs } from "./tabs";

type Mods = Partial<{ metaKey: boolean; shiftKey: boolean; altKey: boolean; ctrlKey: boolean; code: string }>;

const key = (k: string, mods: Mods = {}) => ({
  key: k,
  metaKey: false,
  shiftKey: false,
  altKey: false,
  ctrlKey: false,
  ...mods,
});

const cmd = { metaKey: true };
const shiftCmd = { metaKey: true, shiftKey: true };

describe("globalShortcut", () => {
  it("⌘P is quick open, whatever the case of the key", () => {
    expect(globalShortcut(key("p", { metaKey: true }))).toBe("quickOpen");
    expect(globalShortcut(key("P", { metaKey: true }))).toBe("quickOpen");
  });
  it("⇧⌘F is search (the key arrives upper case)", () => {
    expect(globalShortcut(key("F", { metaKey: true, shiftKey: true }))).toBe("search");
    expect(globalShortcut(key("f", { metaKey: true, shiftKey: true }))).toBe("search");
  });
  it("is null for ⌥⌘P, ⌘F, ⌘K, ⇧⌘P, ⌥⇧⌘F and a plain p", () => {
    expect(globalShortcut(key("p", { metaKey: true, altKey: true }))).toBeNull();
    expect(globalShortcut(key("f", { metaKey: true }))).toBeNull();
    expect(globalShortcut(key("k", { metaKey: true }))).toBeNull();
    expect(globalShortcut(key("P", { metaKey: true, shiftKey: true }))).toBeNull();
    expect(globalShortcut(key("F", { metaKey: true, shiftKey: true, altKey: true }))).toBeNull();
    expect(globalShortcut(key("p"))).toBeNull();
  });

  const table: [string, ReturnType<typeof key>, GlobalShortcut][] = [
    ["⌘T", key("t", cmd), "newTerminal"],
    ["⌃`", key("`", { ctrlKey: true, code: "Backquote" }), "newTerminal"],
    ["⌃` on a layout where ` is a dead key", key("Dead", { ctrlKey: true, code: "Backquote" }), "newTerminal"],
    ["⇧⌘A", key("A", shiftCmd), "newAgent"],
    ["⇧⌘L", key("L", shiftCmd), "newBrowser"],
    ["⇧⌘T", key("T", shiftCmd), "tasks"],
    ["⌘4", key("4", cmd), "focusPane4"],
    ["⌘1", key("1", cmd), "focusPane1"],
    ["⌘9", key("9", cmd), "focusPane9"],
    ["⌃⌘←", key("ArrowLeft", { metaKey: true, ctrlKey: true }), "focusLeft"],
    ["⌃⌘→", key("ArrowRight", { metaKey: true, ctrlKey: true }), "focusRight"],
    ["⌃⌘↑", key("ArrowUp", { metaKey: true, ctrlKey: true }), "focusUp"],
    ["⌃⌘↓", key("ArrowDown", { metaKey: true, ctrlKey: true }), "focusDown"],
  ];
  it.each(table)("%s", (_, e, want) => {
    expect(globalShortcut(e)).toBe(want);
    // The key may arrive in either case.
    expect(globalShortcut({ ...e, key: e.key.length === 1 ? e.key.toLowerCase() : e.key })).toBe(want);
  });

  const misses: [string, ReturnType<typeof key>][] = [
    ["⌘A (select all)", key("a", cmd)],
    ["⌘L", key("l", cmd)],
    ["⇧⌘P", key("P", shiftCmd)],
    ["⌥⌘T", key("t", { metaKey: true, altKey: true })],
    ["⌃⌘T", key("t", { metaKey: true, ctrlKey: true })],
    ["⌥⇧⌘A", key("A", { ...shiftCmd, altKey: true })],
    ["⌃⇧⌘L", key("L", { ...shiftCmd, ctrlKey: true })],
    ["a plain t", key("t")],
    ["⇧T", key("T", { shiftKey: true })],
    ["a backtick typed normally", key("`", { code: "Backquote" })],
    ["a dead backtick typed normally", key("Dead", { code: "Backquote" })],
    ["⇧` (a tilde)", key("~", { shiftKey: true, code: "Backquote" })],
    ["⌘`", key("`", { metaKey: true, code: "Backquote" })],
    ["⌃⇧`", key("~", { ctrlKey: true, shiftKey: true, code: "Backquote" })],
    ["⌥⌃`", key("`", { ctrlKey: true, altKey: true, code: "Backquote" })],
    ["⌃T", key("t", { ctrlKey: true, code: "KeyT" })],
    ["⌘⇧4 (the key arrives as $)", key("$", shiftCmd)],
    ["⌘⇧4 (the key as 4)", key("4", shiftCmd)],
    ["⌥⌘4", key("4", { metaKey: true, altKey: true })],
    ["⌘0 (no pane 0)", key("0", cmd)],
    ["⌃⌘⇧←", key("ArrowLeft", { metaKey: true, ctrlKey: true, shiftKey: true })],
    ["⌥⌃⌘←", key("ArrowLeft", { metaKey: true, ctrlKey: true, altKey: true })],
    ["an arrow with ⌘ alone (no ⌃)", key("ArrowLeft", cmd)],
    ["an arrow with ⌃ alone", key("ArrowLeft", { ctrlKey: true })],
  ];
  it.each(misses)("%s is null", (_, e) => {
    expect(globalShortcut(e)).toBeNull();
  });
});

describe("split editor", () => {
  it("⌘\\ splits on a Mac, ⌃\\ does not (a terminal's SIGQUIT)", () => {
    expect(globalShortcut(key("\\", { metaKey: true, code: "Backslash" }), true)).toBe("splitEditor");
    expect(globalShortcut(key("\\", { ctrlKey: true, code: "Backslash" }), true)).toBeNull();
  });
  it("⌃\\ splits elsewhere, and so does ⌘\\", () => {
    expect(globalShortcut(key("\\", { ctrlKey: true, code: "Backslash" }), false)).toBe("splitEditor");
    expect(globalShortcut(key("\\", { metaKey: true, code: "Backslash" }), false)).toBe("splitEditor");
  });
  it("needs the backslash alone: ⇧, ⌥ or both ⌘ and ⌃ make another chord", () => {
    expect(globalShortcut(key("|", { metaKey: true, shiftKey: true, code: "Backslash" }), true)).toBeNull();
    expect(globalShortcut(key("\\", { metaKey: true, altKey: true, code: "Backslash" }), true)).toBeNull();
    expect(globalShortcut(key("\\", { metaKey: true, ctrlKey: true, code: "Backslash" }), false)).toBeNull();
    expect(globalShortcut(key("\\", { code: "Backslash" }), false)).toBeNull();
  });
  it("is not a shortcut that opens a tab", () => {
    expect(isOpenShortcut("splitEditor")).toBe(false);
  });
});

describe("isOpenShortcut", () => {
  it("is true for the four that open a tab, false for quick open and search", () => {
    expect(["newTerminal", "newAgent", "newBrowser", "tasks"].every((s) => isOpenShortcut(s as GlobalShortcut))).toBe(true);
    expect(isOpenShortcut("quickOpen")).toBe(false);
    expect(isOpenShortcut("search")).toBe(false);
  });
});

describe("shortcutTab", () => {
  it("opens each kind in the folder in use", () => {
    expect(shortcutTab("newTerminal", "/w/a", "id1")).toEqual({ kind: "terminal", id: "id1", root: "/w/a" });
    expect(shortcutTab("newAgent", "/w/a", "id1")).toEqual({ kind: "new", root: "/w/a" });
    expect(shortcutTab("newBrowser", "/w/a", "id1")).toEqual({ kind: "browser", id: "id1", url: "", root: "/w/a" });
    expect(shortcutTab("tasks", "/w/a", "id1")).toEqual({ kind: "tasks", root: "/w/a" });
  });
  it("a browser opens with no folder; the others need one", () => {
    expect(shortcutTab("newBrowser", "", "id1")).toEqual({ kind: "browser", id: "id1", url: "" });
    expect(shortcutTab("newTerminal", "", "id1")).toBeNull();
    expect(shortcutTab("newAgent", "", "id1")).toBeNull();
    expect(shortcutTab("tasks", "", "id1")).toBeNull();
  });
  it("⇧⌘T again brings the open tasks tab forward instead of adding another", () => {
    let s: Tabs = { tabs: [], active: "" };
    s = openTab(s, shortcutTab("tasks", "/w/a", "x")!);
    s = openTab(s, shortcutTab("newTerminal", "/w/a", "t1")!);
    s = openTab(s, shortcutTab("tasks", "/w/a", "y")!);
    expect(s.tabs.filter((t) => t.kind === "tasks")).toHaveLength(1);
    expect(s.active).toBe("tasks:/w/a");
  });
  it("⌘T twice opens two terminals", () => {
    let s: Tabs = { tabs: [], active: "" };
    s = openTab(s, shortcutTab("newTerminal", "/w/a", "t1")!);
    s = openTab(s, shortcutTab("newTerminal", "/w/a", "t2")!);
    expect(s.tabs.map(tabKey)).toEqual(["terminal:t1", "terminal:t2"]);
  });
});
