// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const git = vi.hoisted(() => ({ TaskSource: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Git: git }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
// The page's other parts have their own tests; here they are stand-ins.
vi.mock("./Worktrees", () => ({ useWorktrees: () => ({ list: [] }) }));
vi.mock("./TaskActivity", () => ({ TaskActivity: () => null }));
vi.mock("./TestsView", () => ({ TaskEvidence: () => null }));
vi.mock("./Code", () => ({ Markdown: ({ text }: { text: string }) => <p>{text}</p> }));
vi.mock("../vaultStatus", () => ({ useVaultConfigured: () => false, taskVaultLink: () => Promise.resolve(null) }));

import type { ProjectTasks, Task } from "../api";
import { TaskPage } from "./TaskPage";
import { Toaster } from "./Toaster";
import { toasts } from "../toasts";

const task = { id: "T1", title: "A task", description: "", status: "done", files: [], dependencies: [] } as unknown as Task;
const project = { root: "/r", project_id: "proj", project_name: "Proj", tasks: [task] } as unknown as ProjectTasks;

// A lookup that fails says why in a toast, so the window's Toaster is mounted beside the page.
const mount = (onOpenTaskDiff = vi.fn()) => {
  render(
    <>
      <TaskPage
        project={project}
        task={task}
        onOpenTask={() => {}}
        onChanged={() => {}}
        onOpenWorktree={() => {}}
        onOpenTerminal={() => {}}
        onOpenTaskDiff={onOpenTaskDiff}
      />
      <Toaster />
    </>,
  );
  return onOpenTaskDiff;
};

afterEach(() => {
  cleanup();
  git.TaskSource.mockReset();
  toasts.clear();
});

describe("TaskPage changes side by side", () => {
  it("opens the comparison of this task from the header action", async () => {
    git.TaskSource.mockResolvedValue({ kind: "branch", root: "", ref: "orch/T1", worktreeGone: false });
    const open = mount();

    fireEvent.click(await screen.findByText("Changes side by side"));

    expect(open).toHaveBeenCalledWith("/p/proj", "T1"); // the project as a task tab names it: its projectBase
  });

  it("says there is nothing to compare when the lookup finds no source", async () => {
    git.TaskSource.mockResolvedValue({ kind: "none", root: "", ref: "", worktreeGone: false });
    mount();

    await screen.findByText("Nothing to compare yet");
    expect(screen.queryByText("Changes side by side")).toBeNull();
  });

  it("says there is nothing to compare, not an error, for the answer Go gives a task with no source", async () => {
    // desktop/taskdiff.go's noSource: Kind "none" carries git.task_no_source as its reason.
    git.TaskSource.mockResolvedValue({ kind: "none", root: "", ref: "", worktreeGone: false, errorCode: "git.task_no_source", error: "x", params: { task: "T1" } });
    mount();

    await screen.findByText("Nothing to compare yet");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText("Changes side by side")).toBeNull();
  });

  it("toasts the coded reason, not the empty message, when the lookup answers with an error", async () => {
    git.TaskSource.mockResolvedValue({ kind: "none", root: "", ref: "", worktreeGone: false, errorCode: "git.bad_task_id", error: "x", params: { task: "T1" } });
    mount();

    await screen.findByText("T1 is not a task id");
    expect(screen.queryByText("Nothing to compare yet")).toBeNull();
  });

  it("toasts an uncoded reason as an error, not as nothing to compare", async () => {
    git.TaskSource.mockResolvedValue({ kind: "none", root: "", ref: "", worktreeGone: false, error: "open /r: permission denied" });
    mount();

    expect((await screen.findByRole("alert")).textContent).toBe("open /r: permission denied");
    expect(screen.queryByText("Nothing to compare yet")).toBeNull();
  });

  it("toasts the reason when the lookup is rejected, the Go text kept behind Details", async () => {
    git.TaskSource.mockRejectedValue(new Error("boom"));
    mount();

    await screen.findByText("The changes could not be loaded");
    expect(screen.queryByText("boom")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Details" }));
    expect(screen.getByText("boom")).toBeTruthy();
    expect(screen.queryByText("Nothing to compare yet")).toBeNull();
  });

  it("toasts a coded rejection of the lookup in the current language", async () => {

    git.TaskSource.mockRejectedValue(Object.assign(new Error("the Go side's own text"), { cause: { code: "git.bad_task_id", params: { task: "T1" } } }));
    mount();

    await screen.findByText("T1 is not a task id");
    expect(screen.queryByText("the Go side's own text")).toBeNull();
    expect(screen.queryByText("Changes side by side")).toBeNull();
  });
});
