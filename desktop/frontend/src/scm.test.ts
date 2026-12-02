import { afterEach, describe, expect, it } from "vitest";
import type { DiscardFacts, GitChange, GitCommitResult, GitLine } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import { setLanguage, t } from "./i18n";
import { commitErrorText, discardSummary, gitErrorText, statusName, statusErrorText, type ScmStatus as GitStatus, tidyDiff, tidyStatus, headerNotes, highlightPlan, changeStarts, commitBlock, foldRuns, groupChanges, nextStart, pairRows, splitPath, statusColor, statusLetter, totalChanges, readDiffMode } from "./scm";

const ch = (path: string, status = "modified", staged = false): GitChange => ({ path, status, staged }) as GitChange;
const st = (p: Partial<GitStatus> = {}): GitStatus =>
  ({ isRepo: true, branch: "main", detached: false, head: "abc1234", ahead: 0, behind: 0, hasCommits: true, staged: [], changes: [], untracked: [], conflicted: [], truncated: false, gitMissing: false, error: "", ...p }) as GitStatus;
const line = (kind: string, text: string, oldNo = 0, newNo = 0): GitLine => ({ kind, text, oldNo, newNo }) as GitLine;

afterEach(() => setLanguage("en"));

describe("status letters and colours", () => {
  it("uses VS Code's letters", () => {
    expect(["modified", "added", "deleted", "renamed", "copied", "typechange", "untracked", "conflicted"].map(statusLetter)).toEqual(["M", "A", "D", "R", "C", "T", "U", "!"]);
    expect(statusLetter("something new")).toBe("?");
  });
  it("gives every status a colour, deleted red and added green", () => {
    expect(statusColor("deleted")).toContain("red");
    expect(statusColor("added")).toContain("emerald");
    expect(statusColor("nope")).toContain("muted");
  });
});

describe("paths", () => {
  it("splits a name from its dim directory", () => {
    expect(splitPath("src/shell/Diff.tsx")).toEqual({ name: "Diff.tsx", dir: "src/shell" });
    expect(splitPath("README.md")).toEqual({ name: "README.md", dir: "" });
  });
});

describe("grouping", () => {
  it("orders the groups conflicts, staged, changes, untracked and drops the empty ones", () => {
    const g = groupChanges(st({ staged: [ch("b.go", "added", true)], untracked: [ch("z.txt", "untracked")], conflicted: [ch("c.go", "conflicted")] }));
    expect(g.map((x) => x.id)).toEqual(["conflicted", "staged", "untracked"]);
    expect(g.map((x) => x.label)).toEqual(["Merge conflicts", "Staged changes", "Untracked"]);
  });
  it("sorts by folder, then name, ignoring case", () => {
    const g = groupChanges(st({ changes: [ch("src/b.go"), ch("a.go"), ch("src/A.go"), ch("Zed.go"), ch("lib/x.go")] }));
    expect(g[0].items.map((c) => c.path)).toEqual(["a.go", "Zed.go", "lib/x.go", "src/A.go", "src/b.go"]);
  });
  it("counts a file edited both staged and unstaged once", () => {
    const s = st({ staged: [ch("a.go", "modified", true), ch("b.go", "added", true)], changes: [ch("a.go")], untracked: [ch("n.txt", "untracked")] });
    expect(totalChanges(s)).toBe(3);
    expect(totalChanges(st())).toBe(0);
  });
});

describe("commit button", () => {
  const staged = st({ staged: [ch("a.go", "modified", true)] });
  it("is enabled with something staged and a message", () => {
    expect(commitBlock(staged, "fix: x", false)).toBeNull();
  });
  it("says why it is not", () => {
    expect(commitBlock(st({ isRepo: false }), "x", false)).toMatch(/not a git repository/i);
    expect(commitBlock(st({ gitMissing: true }), "x", false)).toMatch(/git/i);
    expect(commitBlock(st({ staged: staged.staged, conflicted: [ch("c", "conflicted")] }), "x", false)).toMatch(/conflict/i);
    expect(commitBlock(st(), "x", false)).toMatch(/nothing staged/i);
    expect(commitBlock(staged, "  \n ", false)).toMatch(/message/i);
    expect(commitBlock(staged, "x", true)).toMatch(/committing/i);
  });
  it("checks the conflicts before the message", () => {
    expect(commitBlock(st({ conflicted: [ch("c", "conflicted")] }), "", false)).toMatch(/conflict/i);
  });
});

describe("split rows", () => {
  it("shows context on both sides", () => {
    expect(pairRows([line("context", "a", 1, 1)])).toEqual([{ left: line("context", "a", 1, 1), right: line("context", "a", 1, 1) }]);
  });
  it("pairs a run of deletions with the additions that follow, by position", () => {
    const rows = pairRows([line("del", "a", 1, 0), line("del", "b", 2, 0), line("add", "A", 0, 1), line("add", "B", 0, 2), line("add", "C", 0, 3)]);
    expect(rows.map((r) => [r.left?.text ?? null, r.right?.text ?? null])).toEqual([["a", "A"], ["b", "B"], [null, "C"]]);
  });
  it("leaves the other side empty for a lone deletion or a lone addition", () => {
    const rows = pairRows([line("context", "x", 1, 1), line("del", "gone", 2, 0), line("context", "y", 3, 2), line("add", "new", 0, 3)]);
    expect(rows.map((r) => [r.left?.text ?? null, r.right?.text ?? null])).toEqual([["x", "x"], ["gone", null], ["y", "y"], [null, "new"]]);
  });
  it("puts a deletion run longer than the additions first, then the rest alone", () => {
    const rows = pairRows([line("del", "a", 1, 0), line("del", "b", 2, 0), line("del", "c", 3, 0), line("add", "A", 0, 1)]);
    expect(rows.map((r) => [r.left?.text ?? null, r.right?.text ?? null])).toEqual([["a", "A"], ["b", null], ["c", null]]);
  });
  it("hangs the no-newline marker on the side of the line it follows", () => {
    const marker = line("meta", "\\ No newline at end of file");
    const rows = pairRows([line("del", "a", 1, 0), marker, line("add", "b", 0, 1), marker]);
    expect(rows.map((r) => [r.left?.text ?? null, r.right?.text ?? null])).toEqual([["a", "b"], [marker.text, marker.text]]);
    const both = pairRows([line("context", "z", 1, 1), marker]);
    expect(both).toHaveLength(2);
    expect(both[1].left?.kind).toBe("meta");
    expect(both[1].right?.kind).toBe("meta");
  });
});

describe("folding", () => {
  const isChange = (n: number) => n !== 0;
  it("keeps `keep` lines of context around a change and folds the rest of a long run", () => {
    const items = [1, 0, 0, 0, 0, 0, 0, 0, 0, 2];
    const out = foldRuns(items, isChange, 2);
    expect(out.map((o) => (typeof o === "object" ? `fold:${o.fold.length}` : o))).toEqual([1, 0, 0, "fold:4", 0, 0, 2]);
  });
  it("does not fold a run that is not longer than what it would keep", () => {
    expect(foldRuns([1, 0, 0, 0, 0, 2], isChange, 2)).toEqual([1, 0, 0, 0, 0, 2]);
  });
  it("keeps only `keep` lines at the edge of a hunk, with nothing to fold above", () => {
    const out = foldRuns([0, 0, 0, 0, 0, 1], isChange, 2);
    expect(out.map((o) => (typeof o === "object" ? `fold:${o.fold.length}` : o))).toEqual(["fold:3", 0, 0, 1]);
  });
  it("a hunk with no change at all folds into one block", () => {
    const out = foldRuns([0, 0, 0, 0, 0, 0, 0], isChange, 2);
    expect(out).toHaveLength(1);
    expect(typeof out[0]).toBe("object");
  });
  it("never loses a line", () => {
    const items = [0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 2, 0, 0, 0, 0, 0];
    const flat = foldRuns(items, isChange, 1).flatMap((o) => (typeof o === "object" ? o.fold : [o]));
    expect(flat).toEqual(items);
  });
});

describe("change navigation", () => {
  const rows = [0, 1, 1, 0, 0, 2, 0, 3, 3];
  it("finds the first row of each run of changes", () => {
    expect(changeStarts(rows, (n) => n !== 0)).toEqual([1, 5, 7]);
  });
  it("moves to the next and previous, and stops at the ends", () => {
    const s = [1, 5, 7];
    expect(nextStart(s, -1, 1)).toBe(0);
    expect(nextStart(s, 0, 1)).toBe(1);
    expect(nextStart(s, 2, 1)).toBe(2);
    expect(nextStart(s, 2, -1)).toBe(1);
    expect(nextStart(s, 0, -1)).toBe(0);
    expect(nextStart([], -1, 1)).toBe(-1);
  });
});

describe("the remembered view mode", () => {
  const store = (v: string | null, throws = false) => ({ getItem: () => { if (throws) throw new Error("blocked"); return v; } }) as unknown as Storage;
  it("is unified unless split was saved", () => {
    expect(readDiffMode(store("split"))).toBe("split");
    expect(readDiffMode(store(null))).toBe("unified");
    expect(readDiffMode(store("garbage"))).toBe("unified");
    expect(readDiffMode(store(null, true))).toBe("unified");
    expect(readDiffMode(undefined)).toBe("unified");
  });
});

describe("highlight plan", () => {
  it("joins each side's lines once and points every line at its place in them", () => {
    const p = highlightPlan([{ lines: [line("context", "a", 1, 1), line("del", "b", 2, 0), line("add", "B", 0, 2), line("meta", "\\ No newline"), line("context", "c\r", 3, 3)] }]);
    expect(p.oldText).toBe("a\nb\nc");
    expect(p.newText).toBe("a\nB\nc");
    expect(p.refs[0]).toEqual([{ side: "new", i: 0 }, { side: "old", i: 1 }, { side: "new", i: 1 }, null, { side: "new", i: 2 }]);
  });
  it("keeps going across hunks", () => {
    const p = highlightPlan([{ lines: [line("add", "x", 0, 1)] }, { lines: [line("del", "y", 5, 0)] }]);
    expect(p.newText).toBe("x");
    expect(p.oldText).toBe("y");
    expect(p.refs).toEqual([[{ side: "new", i: 0 }], [{ side: "old", i: 0 }]]);
  });
});

describe("header notes", () => {
  it("keeps what a diff header says beyond the file names: modes, renames, new files", () => {
    const h = "diff --git a/o b/n\nsimilarity index 90%\nrename from o\nrename to n\nindex 1..2 100644\n--- a/o\n+++ b/n\n";
    expect(headerNotes(h)).toEqual(["similarity index 90%", "rename from o", "rename to n"]);
    expect(headerNotes("diff --git a/x b/x\nold mode 100644\nnew mode 100755\n")).toEqual(["old mode 100644", "new mode 100755"]);
    expect(headerNotes("")).toEqual([]);
  });
});

describe("nil slices from Go", () => {
  it("become empty lists, in a status and in a diff", () => {
    const s = tidyStatus({ isRepo: true, staged: null, changes: null, untracked: null, conflicted: null } as never);
    expect([s.staged, s.changes, s.untracked, s.conflicted]).toEqual([[], [], [], []]);
    const d = tidyDiff({ path: "a", hunks: [{ header: "@@", lines: null }, null as never].slice(0, 1) } as never);
    expect(d.hunks[0].lines).toEqual([]);
    expect(tidyDiff({ path: "a", hunks: null } as never).hunks).toEqual([]);
  });
});

describe("in Spanish and Portuguese", () => {
  it("names the groups and says why the commit button is off", () => {
    setLanguage("es");
    expect(groupChanges(st({ staged: [ch("a", "added", true)], untracked: [ch("b", "untracked")] })).map((g) => g.label)).toEqual(["Cambios preparados", "Sin seguimiento"]);
    expect(commitBlock(st(), "x", false)).toBe("Nada preparado: prepara los cambios para hacer commit");
    setLanguage("pt");
    expect(commitBlock(st({ isRepo: false }), "x", false)).toBe("Não é um repositório git");
    expect(statusName("deleted")).toBe("excluído");
    expect(statusName("something new")).toBe("something new");
  });

  it("picks the plural of the folded lines", () => {
    setLanguage("es");
    expect([1, 4].map((count) => t("scm.diff.unchanged", { count }))).toEqual(["1 línea sin cambios", "4 líneas sin cambios"]);
    setLanguage("pt");
    expect([1, 4].map((count) => t("scm.ahead", { count }))).toEqual(["1 commit à frente do upstream", "4 commits à frente do upstream"]);
  });

  const facts = (over: Partial<DiscardFacts>): DiscardFacts => ({ root: "/r", path: "a.go", status: "modified", summary: "Go text", summaryCode: "", added: 0, deleted: 0, token: "", expiresAt: "", ...over });
  it("says the discard summary by its code, with the counts", () => {
    const f = facts({ summaryCode: "git.discard.lines_lost", added: 3, deleted: 1 });
    expect(discardSummary(f)).toBe("Unstaged changes will be lost: +3 / -1 lines. The file goes back to its staged (or last committed) version.");
    setLanguage("es");
    expect(discardSummary(f)).toBe("Se perderán los cambios no preparados: +3 / -1 líneas. El archivo vuelve a su versión preparada (o a la del último commit).");
    setLanguage("pt");
    expect(discardSummary(f)).toBe("As alterações não preparadas serão perdidas: +3 / -1 linhas. O arquivo volta à versão preparada (ou à do último commit).");
    expect(discardSummary(facts({ summaryCode: "git.discard.new_one" }))).toBe("Go text");
  });

  it("translates a commit's coded failure, a status error and a thrown git error", () => {
    const r = { ok: false, hash: "", summary: "", error: "The message is too long (64 KB at most).", errorCode: "git.commit.too_long", errorParams: { kb: "64" }, hookOutput: "" } as GitCommitResult;
    setLanguage("es");
    expect(commitErrorText(r)).toBe("El mensaje es demasiado largo (64 KB como máximo).");
    expect(commitErrorText({ ...r, errorCode: "", error: "hook said no" })).toBe("hook said no");
    expect(statusErrorText(st({ error: "this folder is not a git repository", errorCode: "git.not_a_repo" }))).toBe("esta carpeta no es un repositorio git");
    setLanguage("pt");
    const thrown = Object.assign(new Error("a renamed file is staged as a whole, not by hunk"), { cause: { code: "git.whole_file_only", params: { status: "renamed" } } });
    expect(gitErrorText(thrown)).toBe("um arquivo renomeado é preparado inteiro, não por hunk");
  });
});
