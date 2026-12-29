// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import type { UsageSnapshot, UsageStore } from "../usageStore";

vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Browser: { Listening: () => Promise.resolve([]) },
  Tunnels: { List: () => Promise.resolve([]) },
  Updates: { Status: () => Promise.resolve({ current: "dev", off: "dev" }) },
  Projects: { CLIUsage: () => Promise.resolve([]), UsageSpend: () => Promise.resolve([]) },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("./UpdateNotice", () => ({ UpdateNotice: () => <span>update notice</span>, UpdateReady: () => null }));
vi.mock("./statusbar/BranchItem", () => ({ BranchItem: () => <span>branch item</span> }));

import { StatusBar } from "./StatusBar";

afterEach(cleanup);

const snap: UsageSnapshot = { local: [], spend: [], quotas: [], readAt: 1, reading: false };
const store: UsageStore = { get: () => snap, subscribe: () => () => {}, setProjects: () => {}, refresh: () => Promise.resolve(), reveal: () => {}, pendingReveal: () => null, takeReveal: () => null };
const actions = { revealUsage: vi.fn(), openSettings: vi.fn(), openServerSessions: vi.fn(), openTerminal: vi.fn(), showSourceControl: vi.fn(), onOpenURL: vi.fn() };
const projects = [{ in_progress: 2, blocked: 1, done: 3 }] as unknown as ProjectTasks[];

const mount = (off: string[]) => render(<StatusBar projects={projects} root="/r" localTerminals={0} off={off} actions={actions} store={store} />);

describe("StatusBar switches", () => {
  it("shows the branch item unless branch is off", () => {
    mount([]);
    expect(screen.getByText("branch item")).toBeTruthy();
    cleanup();
    mount(["branch"]);
    expect(screen.queryByText("branch item")).toBeNull();
  });

  it("hides running, blocked and done with tasks, and nothing else of the counts", () => {
    mount([]);
    expect(screen.getByText("2 in progress")).toBeTruthy();
    expect(screen.getByText("1 blocked")).toBeTruthy();
    expect(screen.getByText("3 done")).toBeTruthy();
    cleanup();
    mount(["tasks"]);
    expect(screen.queryByText("2 in progress")).toBeNull();
    expect(screen.queryByText("1 blocked")).toBeNull();
    expect(screen.queryByText("3 done")).toBeNull();
    expect(screen.getByText("1 project")).toBeTruthy();
  });

  it("hides the project count with projects", () => {
    mount(["projects"]);
    expect(screen.queryByText("1 project")).toBeNull();
  });

  it("always shows the update notice, whatever off holds", () => {
    mount(["tasks", "quota", "agents", "spend", "server", "terminals", "branch", "ports", "projects", "refresh", "update"]);
    expect(screen.getByText("update notice")).toBeTruthy();
  });
});
