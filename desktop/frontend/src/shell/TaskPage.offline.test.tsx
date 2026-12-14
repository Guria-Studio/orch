// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task, Workspace } from "../api";
import { qualify } from "../hosts";
import type { ServersState } from "../servers";

// A remote project's task page while its server is offline: it keeps the last
// data, says so, and refuses the operator's actions without a request (FR-33).
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Git: { TaskSource: () => new Promise(() => {}) },
  Files: { Worktrees: () => new Promise(() => {}) },
}));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("./TaskActivity", () => ({ TaskActivity: () => null }));
vi.mock("./TestsView", () => ({ TaskEvidence: () => null }));
vi.mock("./Worktrees", () => ({ useWorktrees: () => ({ list: [], truncated: false, error: "", refresh: () => {} }), Worktrees: () => null }));
vi.mock("./Servers", () => ({ Servers: () => null }));
vi.mock("./Usage", () => ({ Usage: () => null }));
vi.mock("./Shares", () => ({ ShareBadge: () => null }));
vi.mock("../vaultStatus", () => ({ useVaultConfigured: () => false, useVaultStatus: () => null, taskVaultLink: () => Promise.resolve(null) }));

import { Sidebar } from "./Sidebar";
import { TaskPage } from "./TaskPage";
import { Toaster } from "./Toaster";
import { toasts } from "../toasts";

const fetchMock = vi.fn();
beforeEach(() => vi.stubGlobal("fetch", fetchMock));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  toasts.clear();
});

const ROOT = qualify("s1", "/srv/app");
const server = (state: string) => ({ id: "s1", name: "alpha", target: "me@alpha", state, step: "", progress: 0, lastContact: "10:42", os: "", arch: "", home: "" });
const servers = (state: string) => ({ servers: [server(state)] }) as unknown as ServersState;

const task = { id: "T1", title: "Build it", status: "in-progress", description: "", files: [], dependencies: [] } as unknown as Task;
const project = (root: string) => ({ root, project_id: "p1", project_name: "app", tasks: [task] }) as unknown as ProjectTasks;

// The refusal is a toast: the window's Toaster is mounted beside the page.
const page = (root: string, state?: string) => (
  <>
    <TaskPage
      project={project(root)}
      task={task}
      onOpenTask={() => {}}
      onChanged={() => {}}
      onOpenWorktree={() => {}}
      onOpenTerminal={() => {}}
      onOpenTaskDiff={() => {}}
      servers={state ? servers(state) : undefined}
    />
    <Toaster />
  </>
);


describe("task page of a remote project", () => {
  it("shows the offline marker and refuses Stop and hold with the coded message, without a fetch", async () => {
    render(page(ROOT, "offline"));

    expect(screen.getByTestId("task-offline").textContent).toContain("alpha");
    expect(screen.getByTestId("task-offline").textContent).toContain("10:42");
    expect(screen.getByText("Build it")).toBeTruthy(); // the last data stays

    fireEvent.click(screen.getByRole("button", { name: "Stop and hold" }));

    expect(await screen.findByText(/alpha is offline \(offline since 10:42\)/)).toBeTruthy();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("has no marker while the server is connected, nor for a local project", () => {
    const { rerender } = render(page(ROOT, "connected"));
    expect(screen.queryByTestId("task-offline")).toBeNull();
    rerender(page("/Users/me/app", "offline"));
    expect(screen.queryByTestId("task-offline")).toBeNull();
  });
});

describe("sidebar projects", () => {
  const noop = () => {};
  const ws = (root: string): Workspace => ({ root, name: "local-app", project: null });
  const sidebar = (workspaces: Workspace[]) => (
    <Sidebar
      width={260}
      onResize={noop}
      workspaces={workspaces}
      activeRoot=""
      remoteFolders={[{ server: "s1", path: "/srv/app" }]}
      servers={[server("offline")] as never}
      running={0}
      conversations={[]}
      chatId=""
      view="home"
      query=""
      searchRef={{ current: null }}
      onQuery={noop}
      onView={noop}
      onConversation={noop}
      onWorkspace={noop}
      onInitOrch={noop}
      onOpenWorktree={noop}
      onOpenTerminal={noop}
      onServerTerminal={noop}
      onNewConversation={noop}
      onToggle={noop}
      onAdd={noop}
      onSetup={noop}
    />
  );

  it("labels a remote project with its server name and leaves local ones unchanged", () => {
    render(sidebar([ws("/Users/me/local-app")]));
    const group = screen.getByRole("group", { name: "alpha" });
    expect(group.textContent).toContain("app"); // the remote folder, under its server
    expect(screen.getAllByRole("group")).toHaveLength(1); // the local project is not put in a host group
    expect(screen.getByText("local-app")).toBeTruthy();
  });
});
