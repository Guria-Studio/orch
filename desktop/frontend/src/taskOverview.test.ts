import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import type { Task, TaskStatus } from "./api";
import { blockReason, overview, overviewSummary } from "./taskOverview";

afterEach(() => setLanguage("en"));

const task = (id: string, status: TaskStatus, extra: Partial<Task> = {}): Task => ({
  id, phase: 1, title: `title of ${id}`, description: "", model: "", status, dependencies: [], files: [], last_updated: "", ...extra,
});

describe("overview", () => {
  const tasks = [task("a", "todo"), task("b", "in-progress"), task("c", "done"), task("d", "blocked"), task("e", "backlog"), task("f", "done"), task("g", "in-progress")];

  it("groups in progress, blocked, to do and done, in that order, keeping the project's order inside a group", () => {
    const o = overview(tasks, "");
    expect(o.groups.map((g) => [g.status, g.tasks.map((t) => t.id)])).toEqual([
      ["in-progress", ["b", "g"]],
      ["blocked", ["d"]],
      ["todo", ["a", "e"]],
      ["done", ["c", "f"]],
    ]);
  });

  it("counts every task, a backlog one as to do", () => {
    expect(overview(tasks, "").counts).toEqual({ "in-progress": 2, blocked: 1, todo: 2, done: 2 });
  });

  it("folds only the done group", () => {
    expect(overview(tasks, "").groups.map((g) => g.folded)).toEqual([false, false, false, true]);
  });

  it("filters by id or title, ignoring case and spaces around; counts stay the project's", () => {
    const o = overview([task("T-1", "todo", { title: "Wire the API" }), task("T-2", "done", { title: "Docs" }), task("x9", "blocked")], "  api ");
    expect(o.groups.map((g) => [g.status, g.tasks.map((t) => t.id)])).toEqual([["todo", ["T-1"]]]);
    expect(overview([task("T-1", "todo"), task("x9", "blocked")], "t-1").groups.flatMap((g) => g.tasks.map((t) => t.id))).toEqual(["T-1"]);
    expect(o.counts).toEqual({ "in-progress": 0, blocked: 1, todo: 1, done: 1 });
  });

  it("leaves empty groups out", () => {
    expect(overview([task("a", "done")], "").groups.map((g) => g.status)).toEqual(["done"]);
    expect(overview([], "").groups).toEqual([]);
  });
});

describe("overviewSummary", () => {
  it("names each non-zero count, in the groups' order", () => {
    expect(overviewSummary({ "in-progress": 3, blocked: 1, todo: 8, done: 12 })).toBe("3 in progress · 1 blocked · 8 to do · 12 done");
    expect(overviewSummary({ "in-progress": 0, blocked: 0, todo: 1, done: 0 })).toBe("1 to do");
  });

  it("says so when there is nothing", () => {
    expect(overviewSummary({ "in-progress": 0, blocked: 0, todo: 0, done: 0 })).toBe("No tasks yet");
  });

  it("speaks the window's language, with plurals", () => {
    setLanguage("es");
    expect(overviewSummary({ "in-progress": 1, blocked: 2, todo: 1, done: 1 })).toBe("1 en curso · 2 bloqueadas · 1 por hacer · 1 hecha");
    setLanguage("pt");
    expect(overviewSummary({ "in-progress": 0, blocked: 1, todo: 0, done: 2 })).toBe("1 bloqueada · 2 concluídas");
  });
});

describe("blockReason", () => {
  it("is the latest comment that is not an operator's note, on a blocked task only", () => {
    const comments = [
      { author: "agent", body: "first" },
      { author: "agent", body: "tests fail on CI" },
      { author: "me", body: "look at the fixture", kind: "operator_note" },
      { author: "agent", body: "  " },
    ];
    expect(blockReason(task("a", "blocked", { comments }))).toBe("tests fail on CI");
    expect(blockReason(task("a", "todo", { comments }))).toBeUndefined();
    expect(blockReason(task("a", "blocked"))).toBeUndefined();
  });
});
