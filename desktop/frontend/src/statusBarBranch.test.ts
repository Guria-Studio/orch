import { describe, expect, it } from "vitest";
import { BRANCH_MAX, branchItem, branchLabel, shortBranch } from "./statusBarBranch";

describe("branchItem", () => {
  it("gives null for no answer", () => {
    expect(branchItem(null)).toBeNull();
  });

  it("gives null for a folder that is not a repository", () => {
    expect(branchItem({ Branch: "", Repo: false, Worktree: false })).toBeNull();
  });

  it("labels a linked worktree", () => {
    const item = branchItem({ Branch: "feat/x", Repo: true, Worktree: true });
    expect(item).toEqual({ branch: "feat/x", worktree: true });
    expect(branchLabel(item!)).toBe("feat/x · worktree");
  });

  it("labels the main checkout", () => {
    const item = branchItem({ Branch: "main", Repo: true, Worktree: false });
    expect(branchLabel(item!)).toBe("main · checkout");
  });

  it("keeps a detached HEAD's short hash as the branch", () => {
    const item = branchItem({ Branch: "a1b2c3d", Repo: true, Worktree: false });
    expect(item?.branch).toBe("a1b2c3d");
    expect(branchLabel(item!)).toBe("a1b2c3d · checkout");
  });
});

describe("shortBranch", () => {
  it("cuts a long name with an ellipsis and leaves a short one", () => {
    const long = "feature/" + "x".repeat(52);
    const cut = shortBranch(long);
    expect(Array.from(cut)).toHaveLength(BRANCH_MAX);
    expect(cut.endsWith("…")).toBe(true);
    expect(shortBranch("main")).toBe("main");
  });
});
