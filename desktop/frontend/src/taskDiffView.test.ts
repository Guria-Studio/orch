import { afterEach, describe, expect, it } from "vitest";

afterEach(() => setLanguage("en"));
import { codedText } from "./coded";
import { setLanguage } from "./i18n";
import { canOpenFile, diffNotice, entryNotice, fileLabel, fileNotice, headerOf, listNotice, moveSelection, noticeOf, sourceState, statusLabelKey, statusLetter } from "./taskDiffView";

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

  const src = (o: object) => ({ kind: "worktree", root: "/wt", ref: "orch/T1", worktreeGone: false, ...o });
  const lst = (source: object, o: object = {}) => ({ source: src(source), baseRef: "origin/main", mergeBase: "0123456789abcdef", head: "", files: [], truncated: false, ...o });

  it("says a live source is live and offers open in editor", () => {
    const h = headerOf(lst({}));
    expect(h.mode).toBe("live");
    expect(h.canOpenInEditor).toBe(true);
    expect(h.root).toBe("/wt");
  });

  it("says a branch whose worktree is gone is the committed branch, and does not offer open in editor", () => {
    const h = headerOf(lst({ kind: "branch", root: "", worktreeGone: true }));
    expect(h.mode).toBe("branch_gone");
    expect(h.canOpenInEditor).toBe(false);
    expect(headerOf(lst({ kind: "branch", root: "", worktreeGone: false })).mode).toBe("branch");
    expect(headerOf(lst({ kind: "remote", root: "" })).canOpenInEditor).toBe(false);
  });

  // Go's branchSource (desktop/taskdiff_list.go) uses origin/orch/<id> only
  // when the worktree is gone, and says so with worktreeGone (FR-22).
  it("says why a remote branch is read when the worktree is gone", () => {
    expect(headerOf(lst({ kind: "remote", root: "", ref: "origin/orch/T1", worktreeGone: true })).mode).toBe("remote_gone");
    expect(headerOf(lst({ kind: "remote", root: "", ref: "origin/orch/T1", worktreeGone: false })).mode).toBe("remote");
  });

  it("says a merged task is merged, with its 7-character commit", () => {
    const h = headerOf(lst({ kind: "branch", root: "", ref: "", worktreeGone: true, commit: "89abcdef0123456789" }));
    expect(h.mode).toBe("merged");
    expect(h.commit).toBe("89abcde");
    expect(h.canOpenInEditor).toBe(false);
  });

  it("names the base ref and a 7-character merge-base", () => {
    const h = headerOf(lst({}));
    expect(h.baseRef).toBe("origin/main");
    expect(h.mergeBase).toBe("0123456");
    expect(h.mergeBase).toHaveLength(7);
  });

  it("moves the selection through the list and stops at the ends", () => {
    expect(moveSelection(-1, 1, 3)).toBe(0);
    expect(moveSelection(0, 1, 3)).toBe(1);
    expect(moveSelection(2, 1, 3)).toBe(2);
    expect(moveSelection(1, -1, 3)).toBe(0);
    expect(moveSelection(0, -1, 3)).toBe(0);
    expect(moveSelection(-1, -1, 3)).toBe(0);
    expect(moveSelection(0, 1, 0)).toBe(-1);
  });

  it("picks the notice of a binary side, a too large side and an error", () => {
    const ok = { text: "x", missing: false, binary: false, tooLarge: false };
    expect(entryNotice({ Base: ok, Head: ok }, "")).toBeNull();
    expect(entryNotice({ Base: ok, Head: { ...ok, binary: true } }, "")).toBe("binary");
    expect(entryNotice({ Base: { ...ok, tooLarge: true }, Head: ok }, "")).toBe("too_large");
    expect(entryNotice(null, "boom")).toBe("error");
    expect(entryNotice(null, "")).toBeNull();
  });

  // Monaco's own early-exit flag decides, whatever the two texts look like:
  // two sides with no line in common that Monaco did finish are not a timeout,
  // and a timed-out pair is one whatever its contents.
  it("reports a diff as not computed only from Monaco's explicit quitEarly, as a coded notice", () => {
    expect(diffNotice({ quitEarly: true }, 5000)).toEqual({ code: "taskdiff.diff_timeout", params: { seconds: "5" }, text: "The diff took longer than 5 s and was not computed" });
    expect(diffNotice({ quitEarly: false }, 5000)).toBeNull();
    expect(diffNotice(null, 5000)).toBeNull();
    expect(diffNotice(undefined, 5000)).toBeNull();
  });

  it("gives every notice a code its text is read through, in the current language", () => {
    const timeout = diffNotice({ quitEarly: true }, 5000)!;
    expect(codedText(timeout.code, timeout.params, timeout.text)).toBe("The diff took longer than 5 s and was not computed");
    setLanguage("es");
    expect(codedText(timeout.code, timeout.params, timeout.text)).toBe("La comparación tardó más de 5 s y no se calculó");
    for (const kind of ["binary", "too_large", "truncated"] as const) {
      const n = noticeOf(kind);
      expect(n.code).toBe(`taskdiff.${kind}`);
      expect(codedText(n.code, n.params, n.text)).not.toBe(n.text);
    }
  });

  it("offers open in editor for a live file that still exists, never for a deleted one or a branch", () => {
    const live = headerOf(lst({}));
    expect(canOpenFile(live, { status: "M" })).toBe(true);
    expect(canOpenFile(live, { status: "A" })).toBe(true);
    expect(canOpenFile(live, { status: "R" })).toBe(true);
    expect(canOpenFile(live, { status: "D" })).toBe(false);
    expect(canOpenFile(headerOf(lst({ kind: "branch", root: "", worktreeGone: true })), { status: "M" })).toBe(false);
  });

  it("picks the truncated notice for a cut-short list only", () => {
    expect(listNotice(lst({}, { truncated: true }))).toBe("truncated");
    expect(listNotice(lst({}))).toBeNull();
  });
});
