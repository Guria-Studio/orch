// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";

// The chips of a task's size and advice, in the list and on the kanban's card.
const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn() },
  servers: { List: vi.fn() },
  files: {},
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers, Files: h.files }));

import { Tasks } from "./Tasks";

const root = "/Users/me/app";
const task = (id: string, more: Partial<Task> = {}): Task => ({
  id, phase: 1, title: `Title of ${id}`, description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "", ...more,
});
const advice = [
  { kind: "size.files", value: 5, limit: 3 },
  { kind: "size.estimate", value: 2, limit: 1 },
];
const sentences = "Names 5 files; a small task names up to 3.\nEstimated at 2h; a small task takes up to 1h.";

async function mount(tasks: Task[], view: "List" | "Kanban") {
  const project: ProjectTasks = { project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0, tasks };
  render(<Tasks workspace={{ root, name: "app", project }} selected="" onSelect={() => {}} onInit={() => {}} />);
  await act(() => vi.dynamicImportSettled()); // the run panel
  fireEvent.click(screen.getByRole("button", { name: view }));
}

const card = (id: string) => screen.getByText(`Title of ${id}`).closest("[data-task-card]") as HTMLElement;
const row = (id: string) => screen.getByText(`Title of ${id}`).closest("tr") as HTMLElement;

beforeEach(() => {
  h.servers.List.mockResolvedValue([]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  vi.stubGlobal("fetch", vi.fn());
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

describe.each([
  ["List", row],
  ["Kanban", card],
] as const)("the %s's chips of size and advice", (view, of) => {
  it("shows both, with the sentences on hover", async () => {
    await mount([task("T1", { task_size: "small", advice })], view);
    const at = within(of("T1"));
    expect(at.getByText("Small")).toBeTruthy();
    expect(at.getByText("Review").getAttribute("title")).toBe(sentences);
    // A title alone is not heard on the card's button: the reason is in its text too.
    expect(at.getByText(sentences.replace("\n", " ")).className).toBe("sr-only");
  });

  it("shows only the one the task has", async () => {
    await mount([task("T1", { task_size: "small" }), task("T2", { advice: [{ kind: "estimate.missing", value: 0, limit: 0 }] })], view);
    expect(within(of("T1")).getByText("Small")).toBeTruthy();
    expect(within(of("T1")).queryByText("Review")).toBeNull();
    expect(within(of("T2")).getByText("Review")).toBeTruthy();
    expect(within(of("T2")).queryByText("Small")).toBeNull();
  });

  it("shows no chip for a task without the fields", async () => {
    await mount([task("T1")], view);
    expect(within(of("T1")).queryByText("Small")).toBeNull();
    expect(within(of("T1")).queryByText("Review")).toBeNull();
    if (view === "Kanban") expect(of("T1").querySelector(".flex-wrap")).toBeNull();
    // The card's first line: the time floats right of the id whatever the model does.
    if (view === "Kanban") {
      const head = of("T1").querySelector("button > div")!;
      expect(head.firstElementChild!.className).toContain("float-right");
      expect(head.className).not.toContain("flex");
    }
  });
});
