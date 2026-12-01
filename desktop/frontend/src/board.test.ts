import { describe, expect, it } from "vitest";
import type { Task, TaskStatus } from "./api";
import { drawing, kanban, phases } from "./board";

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
