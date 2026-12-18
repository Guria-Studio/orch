import { describe, expect, it, vi } from "vitest";
import type { Workspace } from "./api";
import { isGone, isTaskWorktreeRoot, onGone, openedWith, reportGone, taskIdOfWorktree, taskWorktree, worktreeHostLabel, worktreeLabel, worktreeOpenRoot, type Opened } from "./worktrees";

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

const coded = (code: string) => Object.assign(new Error("english"), { cause: { code, params: { root: "/a/p.worktrees/T1" } } });

describe("isGone", () => {
  it("is true for a worktree_gone cause", () => {
    expect(isGone(coded("files.worktree_gone"))).toBe(true);
  });
  it("is false for not_added and for a plain Error", () => {
    expect(isGone(coded("files.not_added"))).toBe(false);
    expect(isGone(new Error("files.worktree_gone"))).toBe(false);
  });
});

describe("reportGone / onGone", () => {
  it("calls each subscriber once per report, with the root", () => {
    const fn = vi.fn();
    const off = onGone(fn);
    reportGone("/a/p.worktrees/T1");
    expect(fn).toHaveBeenCalledTimes(1);
    expect(fn).toHaveBeenCalledWith("/a/p.worktrees/T1");
    off();
  });
  it("stops calling a subscriber that unsubscribed", () => {
    const fn = vi.fn();
    onGone(fn)();
    reportGone("/x");
    expect(fn).not.toHaveBeenCalled();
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

describe("remote worktrees (qualified roots)", () => {
  const P = "remote://ab12cd34/srv/app";
  it("recognises <P>.worktrees/T1 as task T1 of P", () => {
    expect(taskIdOfWorktree("remote://ab12cd34/srv/app.worktrees/T1", P)).toBe("T1");
    expect(taskIdOfWorktree("remote://ab12cd34/srv/app/.worktrees/T1", P)).toBe("T1");
    expect(isTaskWorktreeRoot("remote://ab12cd34/srv/app.worktrees/T1")).toBe(true);
  });
  it("refuses the same path on another server", () => {
    expect(taskIdOfWorktree("remote://ffff0000/srv/app.worktrees/T1", P)).toBeUndefined();
    expect(taskIdOfWorktree("/srv/app.worktrees/T1", P)).toBeUndefined();
    expect(taskIdOfWorktree("remote://ab12cd34/srv/app.worktrees/T1", "/srv/app")).toBeUndefined();
  });
  it("keeps the local cases", () => {
    expect(taskIdOfWorktree("/a/p.worktrees/T1", "/a/p")).toBe("T1");
    expect(taskIdOfWorktree("/a/p/.worktrees/T1", "/a/p")).toBe("T1");
    expect(taskIdOfWorktree("/a/p.worktrees", "/a/p")).toBeUndefined();
    expect(taskIdOfWorktree("/a/q.worktrees/T1", "/a/p")).toBeUndefined();
  });
  it("does not take a host name for the .worktrees folder", () => {
    expect(isTaskWorktreeRoot("remote://x.worktrees/T1")).toBe(false);
  });
  it("opens with the qualified root and labels the host", () => {
    expect(worktreeOpenRoot(P, { root: "remote://ab12cd34/srv/app.worktrees/T1" })).toBe("remote://ab12cd34/srv/app.worktrees/T1");
    expect(worktreeOpenRoot(P, { root: "/srv/app.worktrees/T1" })).toBe("remote://ab12cd34/srv/app.worktrees/T1");
    expect(worktreeOpenRoot("/a/p", { root: "/a/p.worktrees/T1" })).toBe("/a/p.worktrees/T1");
    const servers = [{ id: "ab12cd34", name: "devbox" }] as never;
    expect(worktreeHostLabel("remote://ab12cd34/srv/app.worktrees/T1", servers)).toBe("devbox");
    expect(worktreeHostLabel("/a/p.worktrees/T1", servers)).toBe("");
  });
});
