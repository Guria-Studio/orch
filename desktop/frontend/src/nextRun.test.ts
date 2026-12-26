import { describe, expect, it } from "vitest";
import type { Task } from "./api";
import { nextRun } from "./nextRun";

const task = (id: string, more: Partial<Task> = {}): Task => ({
  id, phase: 1, title: id, description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "", ...more,
});
const advice = [{ kind: "estimate.missing", value: 0, limit: 0 }];

describe("nextRun", () => {
  it("counts only the todo tasks", () => {
    const rest = (["backlog", "in-progress", "done", "blocked"] as const).map((status) => task(status, { status, task_size: "small", advice }));
    const got = nextRun([task("A", { task_size: "small" }), task("B"), ...rest]);
    expect(got).toEqual({ todo: 2, small: 1, review: [] });
  });

  it("names the small ones and the advised ones, in the tasks' order", () => {
    const b = task("B", { advice });
    const c = task("C", { task_size: "small", advice });
    const got = nextRun([task("A", { task_size: "small" }), b, c]);
    expect(got).toEqual({ todo: 3, small: 2, review: [b, c] });
  });

  it("has nothing to show when no todo task is small or advised", () => {
    expect(nextRun([])).toBeNull();
    expect(nextRun([task("A"), task("B", { advice: [] }), task("C", { status: "done", task_size: "small", advice })])).toBeNull();
  });
});
