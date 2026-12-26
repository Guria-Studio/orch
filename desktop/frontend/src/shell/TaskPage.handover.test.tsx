// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";

vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Git: { TaskSource: () => new Promise(() => {}) },
  Files: { Worktrees: () => new Promise(() => {}) },
}));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("./TaskActivity", () => ({ TaskActivity: () => null }));
vi.mock("./TaskEvidence", () => ({ TaskEvidence: () => null }));
vi.mock("./Worktrees", () => ({ useWorktrees: () => ({ list: [], truncated: false, error: "", refresh: () => {} }), Worktrees: () => null }));

import { TaskProperties } from "./TaskPage";

afterEach(cleanup);

const base: Task = { id: "T1", phase: 1, title: "Build it", description: "", model: "pi/small", status: "in-progress", dependencies: [], files: [], last_updated: "" };
const line = "From pi/small: cut while silent, after 10m 12s";

function mount(task: Task) {
  const project = { root: "/Users/me/app", project_id: "p1", project_name: "app", tasks: [task] } as unknown as ProjectTasks;
  render(<TaskProperties project={project} task={task} onOpenTask={() => {}} onChanged={() => {}} />);
}

describe("the page of a task that was handed over", () => {
  it("shows the route that has it now, marked, and one line with why", () => {
    mount({ ...base, handover: { from: "pi/small", to: "claude/sonnet", cause: "stalled", at: "", after_s: 612 } });
    // The model row, and the agent at work.
    expect(screen.getAllByText("claude/sonnet")).toHaveLength(2);
    expect(screen.getAllByRole("img", { name: "Handed over" }).map((m) => m.getAttribute("title"))).toEqual([line, line]);
    expect(screen.getByText(line)).toBeTruthy();
    expect(screen.queryByText("pi/small")).toBeNull();
  });

  it.each([{}, { handover: null }])("is as before without one (%o)", (over) => {
    mount({ ...base, ...over });
    expect(screen.getAllByText("pi/small")).toHaveLength(2);
    expect(screen.queryByRole("img", { name: "Handed over" })).toBeNull();
    expect(screen.queryByText(/^From /)).toBeNull();
  });
});
