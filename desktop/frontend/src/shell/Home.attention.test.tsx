// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Workspace } from "../api";
import { Home } from "./Home";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const workspace: Workspace = {
  root: "/code/orch",
  name: "orch",
  project: { project_id: "orch", project_name: "orch", root: "/code/orch", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] },
};

describe("Home's attention list", () => {
  it("a died run opens its folder, not a task", async () => {
    const now = { run: null, working: [], needs_attention: { items: [{ task_id: "", title: "", reason: "run_died", since: "", detail: "" }], total: 1 } };
    vi.stubGlobal("fetch", async (url: string) => ({ ok: url.endsWith("/now"), json: async () => now }));
    const onOpenFolder = vi.fn();
    const onOpenTask = vi.fn();
    render(<Home workspaces={[workspace]} conversations={[]} chatOrder={[]} onInit={vi.fn()} onOpenFolder={onOpenFolder} onOpenTask={onOpenTask} onOpenChat={vi.fn()} />);
    fireEvent.click(await screen.findByRole("button", { name: /the run died/ }));
    expect(onOpenFolder).toHaveBeenCalledWith("/code/orch");
    expect(onOpenTask).not.toHaveBeenCalled();
  });

  it("says how many the server left out", async () => {
    const now = { run: null, working: [], needs_attention: { items: [{ task_id: "T-1", title: "One", reason: "blocked", since: "", detail: "" }], total: 8 } };
    vi.stubGlobal("fetch", async (url: string) => ({ ok: url.endsWith("/now"), json: async () => now }));
    render(<Home workspaces={[workspace]} conversations={[]} chatOrder={[]} onInit={vi.fn()} onOpenFolder={vi.fn()} onOpenTask={vi.fn()} onOpenChat={vi.fn()} />);
    expect(await screen.findByText("7 more not shown")).toBeTruthy();
  });
});
