import { describe, expect, it } from "vitest";
import { closeTab, openTab, replaceTab, tabKey, type Tabs } from "./tabs";

const empty: Tabs = { tabs: [], active: "" };
const keys = (s: Tabs) => s.tabs.map(tabKey);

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

  it("turns the draft into its conversation in place", () => {
    const s = replaceTab({ tabs: [{ kind: "agents" }, { kind: "new", root: "/r" }], active: "new" }, "new", { kind: "chat", id: "7" });
    expect(keys(s)).toEqual(["agents", "chat:7"]);
    expect(s.active).toBe("chat:7");
  });
});
