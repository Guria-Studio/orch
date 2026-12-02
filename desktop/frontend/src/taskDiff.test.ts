import { describe, expect, it } from "vitest";
import { diffProblem, diffTotals, parsePatch } from "./taskDiff";

describe("parsePatch", () => {
  it("turns a file's hunks into the diff view's hunks, numbering each side", () => {
    const patch = ["@@ -1,3 +1,4 @@ func main() {", " a", "-b", "+B", "+c", " d", "@@ -10 +11,2 @@", " x", "+y", ""].join("\n");
    const hunks = parsePatch(patch);
    expect(hunks.map((h) => [h.header, h.oldStart, h.oldLines, h.newStart, h.newLines])).toEqual([
      ["@@ -1,3 +1,4 @@ func main() {", 1, 3, 1, 4],
      ["@@ -10 +11,2 @@", 10, 1, 11, 2],
    ]);
    expect(hunks[0].lines).toEqual([
      { kind: "context", oldNo: 1, newNo: 1, text: "a" },
      { kind: "del", oldNo: 2, newNo: 0, text: "b" },
      { kind: "add", oldNo: 0, newNo: 2, text: "B" },
      { kind: "add", oldNo: 0, newNo: 3, text: "c" },
      { kind: "context", oldNo: 3, newNo: 4, text: "d" },
    ]);
    expect(hunks[1].lines).toEqual([
      { kind: "context", oldNo: 10, newNo: 11, text: "x" },
      { kind: "add", oldNo: 0, newNo: 12, text: "y" },
    ]);
  });

  it("keeps a no-newline marker as a meta line, numbered on neither side", () => {
    const hunks = parsePatch("@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+a\n");
    expect(hunks[0].lines.map((l) => [l.kind, l.oldNo, l.newNo, l.text])).toEqual([
      ["del", 1, 0, "a"],
      ["meta", 0, 0, "\\ No newline at end of file"],
      ["add", 0, 1, "a"],
    ]);
  });

  it("reads a bare empty line inside a hunk as an empty context line", () => {
    const hunks = parsePatch("@@ -1,2 +1,2 @@\n\n-x\n+y\n");
    expect(hunks[0].lines[0]).toEqual({ kind: "context", oldNo: 1, newNo: 1, text: "" });
  });

  it("is empty for no patch, and ignores lines before the first hunk", () => {
    expect(parsePatch("")).toEqual([]);
    expect(parsePatch("Binary files a/x and b/x differ\n")).toEqual([]);
  });

  it("keeps the lines of a patch cut in the middle", () => {
    const hunks = parsePatch("@@ -1,5 +1,5 @@\n a\n-b\n+par");
    expect(hunks[0].lines.map((l) => l.text)).toEqual(["a", "b", "par"]);
  });
});

describe("diffTotals", () => {
  it("adds up the files", () => {
    const f = (additions: number, deletions: number) => ({ path: "p", additions, deletions, patch: "" });
    expect(diffTotals([f(3, 1), f(0, 4)])).toEqual({ files: 2, additions: 3, deletions: 5 });
    expect(diffTotals([])).toEqual({ files: 0, additions: 0, deletions: 0 });
  });
});

describe("diffProblem", () => {
  it("tells the 404s apart by the server's words", () => {
    expect(diffProblem(404, "the task's work is on no branch here (orch/T-1)")).toBe("no-branch");
    expect(diffProblem(404, "the base branch main is not in this repository")).toBe("no-base");
    expect(diffProblem(404, "no task T-1")).toBe("no-task");
    expect(diffProblem(500, "git diff: exit status 128")).toBe("other");
    expect(diffProblem(404, "not found")).toBe("other");
  });
});
