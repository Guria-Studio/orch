// @vitest-environment jsdom
import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";

// The task page's note of a task's advice, and the Task size row of its properties.
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Git: { TaskSource: () => new Promise(() => {}) },
  Files: { Worktrees: () => new Promise(() => {}) },
}));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("./TaskActivity", () => ({ TaskActivity: () => null }));
vi.mock("./TaskEvidence", () => ({ TaskEvidence: () => null }));
vi.mock("./Worktrees", () => ({ useWorktrees: () => ({ list: [], truncated: false, error: "", refresh: () => {} }), Worktrees: () => null }));

import { TaskPage, TaskProperties } from "./TaskPage";

afterEach(cleanup);

const base: Task = { id: "T1", phase: 1, title: "Build it", description: "", model: "pi/small", status: "todo", dependencies: [], files: [], last_updated: "" };

function mount(task: Task) {
  const project = { root: "/Users/me/app", project_id: "p1", project_name: "app", tasks: [task] } as unknown as ProjectTasks;
  render(
    <>
      <TaskPage project={project} task={task} onOpenTask={() => {}} onChanged={() => {}} onOpenWorktree={() => {}} onOpenTerminal={() => {}} onOpenTaskDiff={() => {}} />
      <TaskProperties project={project} task={task} onOpenTask={() => {}} onChanged={() => {}} />
    </>,
  );
}

describe("a task's page", () => {
  it("notes the advice and says the size of a small task, after the model", () => {
    mount({ ...base, task_size: "small", advice: [{ kind: "size.files", value: 5, limit: 3 }, { kind: "estimate.missing", value: 0, limit: 0 }] });
    const note = within(screen.getByRole("note"));
    expect(note.getByText("Before running it")).toBeTruthy();
    expect(note.getAllByRole("listitem").map((li) => li.textContent)).toEqual([
      "Names 5 files; a small task names up to 3.",
      "No estimate: its agent gets the default time limit.",
    ]);
    const labels = [...document.querySelectorAll("dt")].map((dt) => dt.textContent);
    expect(labels[labels.indexOf("Model") + 1]).toBe("Task size");
    expect(screen.getByText("Task size").nextElementSibling?.textContent).toBe("Small");
  });

  it("has neither for a task without the fields", () => {
    mount(base);
    expect(screen.queryByRole("note")).toBeNull();
    expect(screen.queryByText("Task size")).toBeNull();
  });
});
