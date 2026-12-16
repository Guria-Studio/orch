// @vitest-environment jsdom
import { cleanup, render, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
import { qualify } from "../hosts";
import type { ServersState } from "../servers";

// A remote project's task page reads everything through its server's
// dashboard (/r/<sid>/p/<id>/…, the bridge), never the local /p/<id>/…: the
// same project id may be a different project on this Mac.
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Git: { TaskSource: () => new Promise(() => {}) },
  Files: { Worktrees: () => new Promise(() => {}) },
}));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("../vaultStatus", () => ({ useVaultConfigured: () => false, useVaultStatus: () => null, taskVaultLink: () => Promise.resolve(null) }));

import { TaskPage } from "./TaskPage";
import { fileURL } from "../testRuns";

const fetched: string[] = [];
beforeEach(() =>
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      fetched.push(url);
      return new Response("{}", { status: 404 });
    }),
  ),
);
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  fetched.length = 0;
});

const servers = { servers: [{ id: "ab12cd34", name: "devbox", target: "me@devbox", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" }] } as unknown as ServersState;
const task = { id: "T1", title: "Build it", status: "in-progress", description: "", files: [], dependencies: [], last_updated: "" } as unknown as Task;
const project = { root: qualify("ab12cd34", "/srv/app"), server: "ab12cd34", project_id: "p1", project_name: "app", available: true, tasks: [task] } as unknown as ProjectTasks;

describe("task page of a remote project", () => {
  it("reads the task's activity and evidence through its server", async () => {
    render(<TaskPage project={project} task={task} onOpenTask={() => {}} onChanged={() => {}} onOpenWorktree={() => {}} onOpenTerminal={() => {}} onOpenTaskDiff={() => {}} servers={servers} />);
    await waitFor(() => expect(fetched.some((u) => u.includes("/tests/evidence/T1"))).toBe(true));
    await waitFor(() => expect(fetched.some((u) => u.includes("/api/events"))).toBe(true));
    expect(fetched.filter((u) => !u.startsWith("/r/ab12cd34/p/p1/"))).toEqual([]);
  });
});

describe("fileURL", () => {
  it("serves a remote project's test artifact through its server", () => {
    expect(fileURL({ project_id: "p1", server: "ab12cd34" }, { run_id: "r", task_id: "T1", attempt: 1 }, "a.png")).toBe("/r/ab12cd34/p/p1/api/tests/r/T1/1/files/a.png");
  });
});
