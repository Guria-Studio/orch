// @vitest-environment jsdom
import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import type { CiResponse } from "../delivery";

vi.mock("@wailsio/runtime", () => ({ Browser: { OpenURL: vi.fn() } }));

import { CIView } from "./Delivery";

// A workflow's jobs are drawn inside a canvas of a fixed 360 px height.
const ci: CiResponse = {
  config: { worktree_mode: true, base_branch: "main", provider: "github", host: "", auto_pr: true, ci_max_retries: 2, ci_poll_interval_s: 30, auto_merge: false, test_command: "" },
  warnings: [],
  workflows: [
    {
      file: "go.yml",
      name: "Go",
      triggers: ["pull_request"],
      runs_on_pull_requests: true,
      jobs: [
        { id: "build", name: "Build", needs: null, steps: ["checkout", "go build"] },
        { id: "test", name: "Test", needs: ["build"], steps: ["go test"] },
      ],
    },
  ],
};
const project: ProjectTasks = { project_id: "app", project_name: "app", root: "/x/app", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] };

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify(ci), { status: 200 })));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("CI › workflow graph", () => {
  it("renders both jobs inside a 360 px canvas", async () => {
    render(<CIView project={project} selected="" onSelect={() => {}} />);
    const canvas = await screen.findByRole("group", { name: "Jobs of Go" });
    expect(canvas.style.height).toBe("360px");
    expect(within(canvas).getByText("Build")).toBeTruthy();
    expect(within(canvas).getByText("Test")).toBeTruthy();
    expect(canvas.querySelectorAll("[data-canvas-node]").length).toBe(2);
  });
});
