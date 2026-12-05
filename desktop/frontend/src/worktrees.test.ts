import { describe, expect, it } from "vitest";
import type { Workspace } from "./api";
import { isTaskWorktreeRoot, openedWith, taskWorktree, worktreeLabel, type Opened } from "./worktrees";

const wt = (taskId: string, root: string, legacy = false) => ({ taskId, root, branch: "", legacy });
const ws = (root: string, name: string): Workspace => ({ root, name, project: null });

describe("isTaskWorktreeRoot", () => {
  it("is true for a folder inside <P>.worktrees and inside <P>/.worktrees", () => {
    expect(isTaskWorktreeRoot("/a/p.worktrees/T1")).toBe(true);
    expect(isTaskWorktreeRoot("/a/p/.worktrees/T1")).toBe(true);
  });
  it("is false for the .worktrees folder itself, a project and a look-alike", () => {
    expect(isTaskWorktreeRoot("/a/p.worktrees")).toBe(false);
    expect(isTaskWorktreeRoot("/a/p")).toBe(false);
    expect(isTaskWorktreeRoot("/a/p.worktreesX/T1")).toBe(false);
  });
});

describe("openedWith", () => {
  it("adds the worktree without mutating its input", () => {
    const before: Opened = new Map();
    const after = openedWith(before, "/a/p", wt("T1", "/a/p.worktrees/T1"));
    expect(before.size).toBe(0);
    expect(after).not.toBe(before);
    expect(after.get("/a/p.worktrees/T1")).toEqual({ projectRoot: "/a/p", taskId: "T1" });
  });
});

describe("worktreeLabel", () => {
  const workspaces = [ws("/a/p", "Proj"), ws("/a/docs", "docs")];
  const opened = openedWith(new Map(), "/a/p", wt("T1", "/a/p.worktrees/T1"));
  it("names the project and the task for an opened worktree", () => {
    expect(worktreeLabel("/a/p.worktrees/T1", opened, workspaces)).toBe("Proj · T1");
  });
  it("names an added folder by its name", () => {
    expect(worktreeLabel("/a/docs", opened, workspaces)).toBe("docs");
  });
  it("falls back to the folder's name when the root is unknown", () => {
    expect(worktreeLabel("/x/y/z", opened, workspaces)).toBe("z");
  });
});

describe("taskWorktree", () => {
  const list = [wt("T1", "/a/p.worktrees/T1"), wt("T2", "/a/p.worktrees/T2")];
  it("finds the task's worktree", () => {
    expect(taskWorktree("T1", list)?.root).toBe("/a/p.worktrees/T1");
  });
  it("returns undefined for a task with none, or no list", () => {
    expect(taskWorktree("T9", list)).toBeUndefined();
    expect(taskWorktree("T1", null)).toBeUndefined();
  });
});
