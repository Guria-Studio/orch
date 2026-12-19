// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { qualify } from "../../hosts";
import type { ServerInfo } from "../../servers";

const m = vi.hoisted(() => ({
  CLIUsage: vi.fn(),
  UsageSpend: vi.fn(),
  ConnectedAgents: vi.fn(),
  Checkout: vi.fn(),
  Sessions: vi.fn(),
}));

vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Projects: { CLIUsage: m.CLIUsage, UsageSpend: m.UsageSpend },
  ChatService: { ConnectedAgents: m.ConnectedAgents },
  Files: { Checkout: m.Checkout },
  Servers: { Sessions: m.Sessions },
}));

import { createUsageStore } from "../../usageStore";
import { useFooterData } from "./data";

const ALL = ["tasks", "quota", "agents", "spend", "server", "terminals", "branch", "ports", "projects", "refresh"];
const without = (...on: string[]) => ALL.filter((s) => !on.includes(s));

// A store on the mocked bindings, fresh per test (the window's singleton keeps
// its last read between tests).
const freshStore = () => createUsageStore({ cliUsage: () => m.CLIUsage(), usageSpend: () => m.UsageSpend(), quota: async () => [] });

const server = { id: "box", state: "connected" } as unknown as ServerInfo;

beforeEach(() => {
  vi.useFakeTimers();
  m.CLIUsage.mockResolvedValue([]);
  m.UsageSpend.mockResolvedValue([]);
  m.ConnectedAgents.mockResolvedValue([]);
  m.Checkout.mockResolvedValue({ branch: "main", repo: true, worktree: false });
  m.Sessions.mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  Object.values(m).forEach((f) => f.mockReset());
});

const ticks = async (n: number) => {
  for (let i = 0; i < n; i++) await act(async () => void (await vi.advanceTimersByTimeAsync(60_000)));
};

const mount = (root: string, off: string[], servers: ServerInfo[] = []) =>
  renderHook(() => useFooterData({ root, servers, off, refreshKey: 0, store: freshStore() }));

describe("useFooterData, with items switched off", () => {
  it("reads no usage, spend or agents with quota, spend and agents off", async () => {
    mount("/r", ["quota", "spend", "agents"]);
    await ticks(10);
    expect(m.CLIUsage).not.toHaveBeenCalled();
    expect(m.UsageSpend).not.toHaveBeenCalled();
    expect(m.ConnectedAgents).not.toHaveBeenCalled();
  });

  it("reads usage but not the server's agents with only agents on, on a local folder", async () => {
    mount("/r", without("agents"));
    await ticks(2);
    expect(m.CLIUsage).toHaveBeenCalled();
    expect(m.ConnectedAgents).not.toHaveBeenCalled();
  });

  it("reads no checkout with branch off", async () => {
    mount("/r", ["branch"]);
    await ticks(10);
    expect(m.Checkout).not.toHaveBeenCalled();
  });

  it("reads the checkout with branch on", async () => {
    mount("/r", []);
    await ticks(1);
    expect(m.Checkout).toHaveBeenCalledWith("/r");
  });

  it("reads no sessions with terminals off, on a connected server", async () => {
    mount(qualify("box", "/srv/app"), ["terminals"], [server]);
    await ticks(10);
    expect(m.Sessions).not.toHaveBeenCalled();
  });

  it("reads sessions with terminals on, on a connected server", async () => {
    mount(qualify("box", "/srv/app"), [], [server]);
    await ticks(1);
    expect(m.Sessions).toHaveBeenCalledWith("box");
  });
});
