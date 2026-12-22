// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task, Workspace } from "../api";

// The Graph view of a project's tasks: its cards sit inside the canvas, which
// is a lazy chunk, and a click on a card selects the task.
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
const task = (id: string, dependencies: string[] = []): Task => ({ id, phase: 1, title: `Title of ${id}`, description: "", model: "", status: "todo", dependencies, files: [], last_updated: "" });
const project = (tasks: Task[]): ProjectTasks => ({ project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0, tasks });
const workspace = (tasks: Task[]): Workspace => ({ root, name: "app", project: project(tasks) });

beforeEach(() => {
  h.servers.List.mockResolvedValue([]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("Tasks › Graph", () => {
  it("draws the cards inside the canvas and a click on one selects the task", async () => {
    const onSelect = vi.fn();
    render(<Tasks workspace={workspace([task("T1"), task("T2", ["T1"])])} selected="" onSelect={onSelect} onInit={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Graph" }));

    await act(() => vi.dynamicImportSettled()); // the lazy chunk, not findBy's one second for it
    const canvas = screen.getByRole("group", { name: "Task graph" });
    const card = within(canvas).getByTitle("Title of T2");
    expect(card.getAttribute("data-canvas-node")).toBe("T2");
    expect(within(canvas).getByTitle("Title of T1").getAttribute("data-canvas-node")).toBe("T1");

    fireEvent.click(card);
    expect(onSelect).toHaveBeenCalledWith("T2");
  });
});
