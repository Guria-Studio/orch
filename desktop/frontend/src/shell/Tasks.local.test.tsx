// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task, Workspace } from "../api";

// The tasks view of a project on this Mac: the run panel shows as it does for
// a server's (start, stop and follow `orch run` here), and a Plan entry opens
// a planning chat, with or without tasks. The run panel is the real one, over
// mocked bindings.
const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn() },
  servers: { List: vi.fn() },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers }));
vi.mock("./Delivery", () => ({ CIView: () => null, ReviewView: () => null }));
vi.mock("./TestsView", () => ({ TestsView: () => null }));

import { Tasks } from "./Tasks";

const root = "/Users/me/app";
const task: Task = { id: "T1", phase: 1, title: "Do the thing", description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "" };
const project = (tasks: Task[]): ProjectTasks => ({ project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0, tasks });
const workspace = (tasks: Task[]): Workspace => ({ root, name: "app", project: project(tasks) });

async function mount(tasks: Task[], onPlan = vi.fn()) {
  render(<Tasks workspace={workspace(tasks)} selected="" onSelect={() => {}} onInit={() => {}} onPlan={onPlan} />);
  await act(() => vi.dynamicImportSettled()); // the lazy run panel
  return onPlan;
}

beforeEach(() => {
  h.servers.List.mockResolvedValue([]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  h.projects.StartRun.mockResolvedValue({ running: true, pid: 4242 });
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("Tasks of a project on this Mac", () => {
  it("shows the run panel, which starts the run here", async () => {
    await mount([]);
    const panel = screen.getByRole("region", { name: "Run" });
    expect(within(panel).getByText("on this Mac")).toBeTruthy();
    expect(h.projects.AttachRunOutput).toHaveBeenCalledWith(root, 0);
    fireEvent.click(within(panel).getByRole("button", { name: "Start run" }));
    fireEvent.click(within(await within(panel).findByRole("dialog", { name: "Before the run" })).getByRole("button", { name: "Start" }));
    expect(await within(panel).findByRole("button", { name: "Stop run" })).toBeTruthy();
    expect(h.projects.StartRun).toHaveBeenCalledWith(root, { small: false, stop_after_s: 0 });
  });

  it("with no tasks, points to Plan in the app, the CLI as a second line", async () => {
    const onPlan = await mount([]);
    expect(screen.getByText("No tasks yet")).toBeTruthy();
    expect(screen.getByText(/Plan the work with an agent/)).toBeTruthy();
    expect(screen.getByText(/From a terminal/)).toBeTruthy();
    const plans = screen.getAllByRole("button", { name: /^Plan/ });
    expect(plans.length).toBe(2); // the header's and the empty state's
    fireEvent.click(plans[1]);
    expect(onPlan).toHaveBeenCalledWith(root);
  });

  it("with tasks, keeps Plan in the header", async () => {
    const onPlan = await mount([task]);
    expect(screen.getByText("Do the thing")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Start run" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /^Plan/ }));
    expect(onPlan).toHaveBeenCalledWith(root);
  });

  // CI, Review and Tests moved to the Quality page: Tasks keeps the ways of
  // viewing the tasks, and nothing else.
  it("offers only List, Kanban, Phases and Graph", async () => {
    await mount([task]);
    for (const name of ["List", "Kanban", "Phases", "Graph"]) expect(screen.getByRole("button", { name })).toBeTruthy();
    for (const name of ["CI", "Review", "Tests"]) expect(screen.queryByRole("button", { name })).toBeNull();
  });

  // The kanban's columns share the panel's width, none narrower than
  // min-w-52: no empty gap on a wide screen, the board's own scroll on a
  // narrow one. A fixed w-64 left both. (An empty column is left out, so
  // the five here each hold a task.)
  it("lays the kanban columns out to share the width, with a minimum", async () => {
    const statuses = ["backlog", "todo", "in-progress", "blocked", "done"] as const;
    await mount(statuses.map((status, i) => ({ ...task, id: `T${i}`, title: i === 1 ? task.title : `Other ${i}`, status })));
    fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
    const column = screen.getByText("Do the thing").closest("section");
    const columns = Array.from(column?.parentElement?.children ?? []);
    expect(columns.length).toBe(5);
    for (const c of columns) {
      const cls = c.className.split(/\s+/);
      expect(cls).toEqual(expect.arrayContaining(["flex-1", "basis-0", "min-w-52"]));
      expect(cls).not.toContain("w-64");
    }
    expect(column?.parentElement?.className).toContain("overflow-x-auto");
  });
});
