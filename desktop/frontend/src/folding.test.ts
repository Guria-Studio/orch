import { describe, expect, it } from "vitest";
import { partitionWorktrees } from "./folding";
import { ACTIVE_WINDOW_MS, type AgentGlyph, type SidebarRow } from "./sidebarModel";

const NOW = Date.parse("2026-12-19T12:00:00Z");
const ago = (ms: number) => new Date(NOW - ms).toISOString();
const agent: AgentGlyph = { key: "a", kind: "task", brand: "claude", label: "claude", working: true, attention: null };

function row(n: number, lastAt: string, agents: AgentGlyph[] = []): SidebarRow {
  return { key: `w${n}`, kind: "worktree", root: `/p/w${n}`, projectRoot: "/p", branch: `b${n}`, repo: true, taskId: `T${n}`, agents, prs: [], lastAt, idle: false };
}

const old = ago(ACTIVE_WINDOW_MS * 5);
const eight = [row(1, ago(1000)), row(2, ago(2000)), ...[3, 4, 5, 6, 7, 8].map((n) => row(n, old))];

describe("partitionWorktrees", () => {
  it("folds the inactive rows and shows the hint", () => {
    const r = partitionWorktrees(eight, { now: NOW, expanded: false });
    expect(r.visible.map((x) => x.taskId)).toEqual(["T1", "T2"]);
    expect(r.hidden).toHaveLength(6);
    expect(r.showHint).toBe(true);
  });

  it("shows everything, with no hint, when expanded", () => {
    const r = partitionWorktrees(eight, { now: NOW, expanded: true });
    expect(r.visible).toHaveLength(8);
    expect(r.hidden).toEqual([]);
    expect(r.showHint).toBe(false);
  });

  it("treats exactly ACTIVE_WINDOW_MS as active and 1 ms older as hidden", () => {
    const r = partitionWorktrees([row(1, ago(ACTIVE_WINDOW_MS)), row(2, ago(ACTIVE_WINDOW_MS + 1))], { now: NOW, expanded: false });
    expect(r.visible.map((x) => x.taskId)).toEqual(["T1"]);
    expect(r.hidden.map((x) => x.taskId)).toEqual(["T2"]);
  });

  it("keeps a row with an agent visible whatever its age", () => {
    const r = partitionWorktrees([row(1, old, [agent]), row(2, old)], { now: NOW, expanded: false });
    expect(r.visible.map((x) => x.taskId)).toEqual(["T1"]);
  });

  it("shows a hidden row whose root is a search hit, in original order", () => {
    const hits = { self: false, conversations: new Set<string>(), worktrees: new Set(["/p/w4"]) };
    const r = partitionWorktrees(eight, { now: NOW, expanded: false, hits });
    expect(r.visible.map((x) => x.taskId)).toEqual(["T1", "T2", "T4"]);
    expect(r.hidden.map((x) => x.taskId)).toEqual(["T3", "T5", "T6", "T7", "T8"]);
  });

  it("never folds a row whose lastAt cannot be parsed", () => {
    const r = partitionWorktrees([row(1, "")], { now: NOW, expanded: false });
    expect(r.visible).toHaveLength(1);
    expect(r.showHint).toBe(false);
  });

  it("drops the hint, not the folding, when a dismissal covers the current ids", () => {
    const ids = eight.map((x) => x.taskId!);
    const dismissal = { seen: ids, hidden: ids.slice(2) };
    const r = partitionWorktrees(eight, { now: NOW, expanded: false, dismissal });
    expect(r.hidden).toHaveLength(6);
    expect(r.showHint).toBe(false);
  });
});
