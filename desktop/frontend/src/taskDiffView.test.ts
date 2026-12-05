import { describe, expect, it } from "vitest";
import { fileLabel, fileNotice, sourceState, statusLabelKey, statusLetter } from "./taskDiffView";

describe("task diff view", () => {
  it("maps the four statuses to their letters and labels", () => {
    expect(["A", "M", "D", "R"].map(statusLetter)).toEqual(["A", "M", "D", "R"]);
    expect(statusLabelKey("A")).toBe("taskdiff.status.A");
    expect(statusLabelKey("R")).toBe("taskdiff.status.R");
    expect(statusLetter("?")).toBe("M");
  });

  it("reads a rename as old → new, and anything else as its path", () => {
    expect(fileLabel({ status: "R", path: "e.txt", oldPath: "d.txt" })).toBe("d.txt → e.txt");
    expect(fileLabel({ status: "M", path: "a.txt" })).toBe("a.txt");
  });

  it("picks the notice a file gets", () => {
    const ok = { text: "x", missing: false, binary: false, tooLarge: false };
    expect(fileNotice({ Base: ok, Head: ok })).toBeNull();
    expect(fileNotice({ Base: ok, Head: { ...ok, binary: true } })).toBe("binary");
    expect(fileNotice({ Base: { ...ok, tooLarge: true }, Head: ok })).toBe("too_large");
  });

  it("tells a task with something to compare from one with nothing yet and from a failed lookup", () => {
    expect(sourceState({ kind: "worktree" })).toBe("some");
    expect(sourceState({ kind: "branch" })).toBe("some");
    // Go's answer for a task with neither a worktree nor a branch (noSource in desktop/taskdiff.go).
    expect(sourceState({ kind: "none", errorCode: "git.task_no_source", error: "task T1 has no worktree or branch to compare" })).toBe("none");
    expect(sourceState({ kind: "none" })).toBe("none");
    expect(sourceState({ kind: "none", errorCode: "git.bad_ref", error: "a..b is not a valid branch name or commit" })).toBe("error");
    expect(sourceState({ kind: "none", error: "permission denied" })).toBe("error");
    expect(sourceState({ kind: "worktree", errorCode: "git.config_invalid", error: "the project's config is not valid" })).toBe("error");
  });
});
