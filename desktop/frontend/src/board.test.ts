import { afterEach, describe, expect, it } from "vitest";
import { setLanguage, type Lang } from "./i18n";
import type { Task, TaskStatus } from "./api";
import { COLUMNS, drawing, filterTasks, kanban, phases, statusLabel } from "./board";

afterEach(() => setLanguage("en"));

const task = (id: string, status: TaskStatus, phase = 1, dependencies: string[] = []): Task => ({
  id, phase, title: id, description: "", model: "", status, dependencies, files: [], last_updated: "",
});

describe("kanban", () => {
  it("puts each task in its status's column", () => {
    const k = kanban([task("a", "todo"), task("b", "done"), task("c", "todo"), task("d", "in-progress")]);
    expect(k.todo.map((t) => t.id)).toEqual(["a", "c"]);
    expect(k.done.map((t) => t.id)).toEqual(["b"]);
    expect(k["in-progress"].map((t) => t.id)).toEqual(["d"]);
    expect(k.blocked).toEqual([]);
  });
});

describe("phases", () => {
  it("groups by phase in order and counts what is done", () => {
    const p = phases([task("b1", "done", 2), task("a1", "done", 1), task("a2", "todo", 1)]);
    expect(p.map((x) => [x.phase, x.tasks.length, x.done])).toEqual([
      [1, 2, 1],
      [2, 1, 1],
    ]);
  });
});

describe("drawing", () => {
  it("places a task to the right of what it depends on", () => {
    const d = drawing([task("a", "done"), task("b", "todo", 1, ["a"]), task("c", "todo", 1, ["b"])]);
    expect(d.pos.get("a")!.x).toBeLessThan(d.pos.get("b")!.x);
    expect(d.pos.get("b")!.x).toBeLessThan(d.pos.get("c")!.x);
    expect(d.edges.map((e) => `${e.source}>${e.target}`).sort()).toEqual(["a>b", "b>c"]);
  });

  it("draws no edge to a task that is not in the list", () => {
    const d = drawing([task("b", "todo", 1, ["gone"])]);
    expect(d.edges).toEqual([]);
    expect(d.pos.has("b")).toBe(true);
  });
});

describe("filterTasks", () => {
  it("leaves done tasks out unless asked, matches id or title, newest first", () => {
    const ts = [
      { ...task("F1.T1", "done"), last_updated: "2026-01-01T00:00:00Z" },
      { ...task("F1.T2", "todo"), title: "Login page", last_updated: "2026-01-02T00:00:00Z" },
      { ...task("F2.T1", "blocked"), last_updated: "2026-01-03T00:00:00Z" },
    ];
    expect(filterTasks(ts, "", false).map((t) => t.id)).toEqual(["F2.T1", "F1.T2"]);
    expect(filterTasks(ts, "", true).map((t) => t.id)).toEqual(["F2.T1", "F1.T2", "F1.T1"]);
    expect(filterTasks(ts, "login", true).map((t) => t.id)).toEqual(["F1.T2"]);
    expect(filterTasks(ts, "f2.", true).map((t) => t.id)).toEqual(["F2.T1"]);
  });
});

describe("statusLabel", () => {
  // The kanban's columns and the status picker name a status in the window's language.
  it.each([
    ["en", ["Backlog", "To do", "In progress", "Blocked", "Done"]],
    ["es", ["Backlog", "Por hacer", "En curso", "Bloqueada", "Hecha"]],
    ["pt", ["Backlog", "A fazer", "Em andamento", "Bloqueada", "Concluída"]],
  ] as [Lang, string[]][])("names each column in %s", (lang, want) => {
    setLanguage(lang);
    expect(COLUMNS.map((c) => statusLabel(c.status))).toEqual(want);
  });
});
