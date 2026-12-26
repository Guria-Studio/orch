// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
import { adviceLines } from "../taskSize";

// The line about the tasks a run would start from, under the panel's header.
const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn() },
  servers: { List: vi.fn() },
  files: {},
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers, Files: h.files }));

import { RunPanel } from "./RunPanel";
import { Tasks } from "./Tasks";

const root = "/Users/me/app";
const task = (id: string, more: Partial<Task> = {}): Task => ({
  id, phase: 1, title: `Title of ${id}`, description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "", ...more,
});
const advice = [{ kind: "estimate.missing", value: 0, limit: 0 }];
const some = [task("T1", { task_size: "small" }), task("T2", { advice }), task("T3")];

async function mount(tasks: Task[] | undefined, running = false, onOpenTask = vi.fn()) {
  render(<RunPanel root={root} server="" running={running} tasks={tasks} onOpenTask={onOpenTask} />);
  await act(async () => {});
  return onOpenTask;
}
const line = () => screen.queryByText(/^To do:/);

beforeEach(() => {
  h.servers.List.mockResolvedValue([]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  h.projects.StartRun.mockResolvedValue({ running: true, pid: 4242 });
  vi.stubGlobal("fetch", vi.fn());
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

describe("RunPanel before a run", () => {
  it("says what is to do, and a press on an advised task opens it", async () => {
    const open = await mount(some);
    expect(line()?.textContent).toBe("To do: 3 (small: 1)");
    expect(screen.getByText("Review first:")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^T1/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /^T2/ }));
    expect(open).toHaveBeenCalledWith("T2");
  });

  it("asks for no review when the tasks are only small", async () => {
    await mount([task("T1", { task_size: "small" })]);
    expect(line()?.textContent).toBe("To do: 1 (small: 1)");
    expect(screen.queryByText("Review first:")).toBeNull();
  });

  it("shows five of seven advised tasks, then +2", async () => {
    await mount([1, 2, 3, 4, 5, 6, 7].map((n) => task(`T${n}`, { advice })));
    expect(screen.getAllByRole("button", { name: /^T\d/ }).map((b) => b.firstChild?.textContent)).toEqual(["T1", "T2", "T3", "T4", "T5"]);
    expect(screen.getByText("+2")).toBeTruthy();
  });

  it("counts no rest when five or fewer tasks are advised", async () => {
    await mount([1, 2, 3, 4, 5].map((n) => task(`T${n}`, { advice })));
    expect(screen.queryByText(/^\+/)).toBeNull();
  });

  it("says why a task is named, on hover and to a screen reader", async () => {
    const two = [
      { kind: "size.files", value: 5, limit: 3 },
      { kind: "estimate.missing", value: 0, limit: 0 },
    ];
    await mount([task("T2", { advice: two })]);
    const chip = screen.getByRole("button", { name: /^T2/ });
    const [files, missing] = adviceLines(task("T2", { advice: two }));
    expect(chip.getAttribute("title")).toBe(`Open T2\n${files}\n${missing}`);
    expect(within(chip).getByText(`${files} ${missing}`).className).toBe("sr-only");
  });

  it("follows the tasks while the panel is open", async () => {
    const panel = (tasks: Task[]) => <RunPanel root={root} server="" running={false} tasks={tasks} />;
    const { rerender } = render(panel(some));
    await act(async () => {});
    rerender(panel([some[0], task("T2", { advice, status: "done" }), some[2]]));
    expect(line()?.textContent).toBe("To do: 2 (small: 1)");
    expect(screen.queryByRole("button", { name: /^T2/ })).toBeNull();
  });

  it("stays while the panel asks to start the run", async () => {
    render(<RunPanel root={root} server="" running={false} tasks={some} confirmRun />);
    await act(async () => {});
    expect(screen.getByRole("alertdialog")).toBeTruthy();
    expect(line()).toBeTruthy();
  });

  it.each([
    ["a run goes", some, true],
    ["there are no tasks to read", undefined, false],
    ["nothing is small or advised", [task("T3")], false],
  ] as const)("shows no line while %s", async (_, tasks, running) => {
    await mount(tasks && [...tasks], running);
    expect(line()).toBeNull();
    expect(screen.queryByText("Review first:")).toBeNull();
  });

  it("does not block Start run, and goes once the run does", async () => {
    await mount(some);
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    expect(h.projects.StartRun).toHaveBeenCalledWith(root, { small: false, stop_after_s: 0 });
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(await screen.findByRole("button", { name: "Stop run" })).toBeTruthy();
    expect(line()).toBeNull();
  });

  it("is given the tasks of the tasks view, and opens one there", async () => {
    const project: ProjectTasks = { project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0, tasks: some };
    const select = vi.fn();
    render(<Tasks workspace={{ root, name: "app", project }} selected="" onSelect={select} onInit={() => {}} />);
    await act(() => vi.dynamicImportSettled()); // the run panel
    expect(line()?.textContent).toBe("To do: 3 (small: 1)");
    fireEvent.click(screen.getByRole("button", { name: /^T2/ }));
    expect(select).toHaveBeenCalledWith("T2");
  });
});
