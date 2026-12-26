import { describe, expect, it } from "vitest";
import type { ProjectTasks, Task } from "./api";
import { agentCounters } from "./agentsPanel";

function task(over: Partial<Task> & { id: string }): Task {
  return {
    phase: 1,
    title: `Task ${over.id}`,
    description: "",
    model: "claude/haiku",
    status: "todo",
    dependencies: [],
    files: [],
    last_updated: "2026-12-18T10:00:00Z",
    ...over,
  };
}

function project(over: Partial<ProjectTasks> & { tasks: Task[] }): ProjectTasks {
  return {
    project_id: "orch",
    project_name: "orch",
    root: "/work/orch",
    available: true,
    in_progress: 0,
    blocked: 0,
    done: 0,
    ...over,
  };
}

describe("agentCounters", () => {
  it("three in progress and one blocked on a question give working 3 and waiting 1", () => {
    const counters = agentCounters([
      project({
        tasks: [
          task({ id: "A", status: "in-progress" }),
          task({ id: "B", status: "in-progress" }),
          task({ id: "C", status: "in-progress" }),
          task({ id: "D", status: "blocked", question: { text: "Which DB?" } }),
        ],
      }),
    ]);
    expect(counters).toEqual({ working: 3, waiting: 1 });
  });

  it("the same task answered (now todo) drops waiting to 0", () => {
    const counters = agentCounters([project({ tasks: [task({ id: "D", status: "todo" })] })]);
    expect(counters).toEqual({ working: 0, waiting: 0 });
  });

  it("a stalled in-progress task counts waiting", () => {
    const counters = agentCounters([project({ tasks: [task({ id: "A", status: "in-progress", stalled: true })] })]);
    expect(counters).toEqual({ working: 0, waiting: 1 });
  });

  it("todo, backlog, done and blocked without a question count nothing", () => {
    const counters = agentCounters([
      project({
        tasks: [
          task({ id: "A", status: "todo" }),
          task({ id: "B", status: "backlog" }),
          task({ id: "C", status: "done" }),
          task({ id: "D", status: "blocked" }),
        ],
      }),
    ]);
    expect(counters).toEqual({ working: 0, waiting: 0 });
  });

  it("a looping agent counts waiting, as the server says", () => {
    const counters = agentCounters([
      project({
        tasks: [task({ id: "A", status: "in-progress" })],
        needs_attention: { items: [{ task_id: "A", title: "Task A", reason: "looping", since: "", detail: "" }], total: 1 },
      }),
    ]);
    expect(counters).toEqual({ working: 0, waiting: 1 });
  });

  it("counts span every project", () => {
    const counters = agentCounters([
      project({ project_id: "one", tasks: [task({ id: "A", status: "in-progress" })] }),
      project({ project_id: "two", server: "office", tasks: [task({ id: "B", status: "in-progress", stalled: true }), task({ id: "C", status: "blocked", question: { text: "q" } })] }),
    ]);
    expect(counters).toEqual({ working: 1, waiting: 2 });
  });
});
