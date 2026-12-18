import { beforeEach, describe, expect, it } from "vitest";
import { applyConfirmPrefs } from "./confirmPrefs";
import { branchFor, confirm, forgetConfirmed, needsConfirm } from "./scmGuard";

describe("scmGuard", () => {
  beforeEach(() => (forgetConfirmed(), applyConfirmPrefs({})));

  it("asks once for a task worktree, then not again", () => {
    expect(needsConfirm("/a/p.worktrees/T1")).toBe(true);
    confirm("/a/p.worktrees/T1");
    expect(needsConfirm("/a/p.worktrees/T1")).toBe(false);
  });

  it("never asks for a folder that is not a task worktree", () => {
    expect(needsConfirm("/a/p")).toBe(false);
    expect(needsConfirm("/a/p.worktrees")).toBe(false);
  });

  it("confirming one worktree does not confirm another", () => {
    confirm("/a/p.worktrees/T1");
    expect(needsConfirm("/a/p.worktrees/T2")).toBe(true);
  });

  it("never asks when the person turned the confirmation off", () => {
    applyConfirmPrefs({ confirmWorktreeWriteOff: true });
    expect(needsConfirm("/a/p.worktrees/T1")).toBe(false);
  });

  it("names the branch after the folder", () => {
    expect(branchFor("/a/p.worktrees/T1")).toBe("orch/T1");
  });
});
