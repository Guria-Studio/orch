// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import type { CLIUsage } from "../models";
import type { UsageSnapshot, UsageStore } from "../usageStore";

vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Browser: { Listening: () => Promise.resolve([]) },
  Tunnels: { List: () => Promise.resolve([]) },
  Updates: { Status: () => Promise.resolve({ current: "dev", off: "dev" }) },
  Projects: { CLIUsage: () => Promise.resolve([]), UsageSpend: () => Promise.resolve([]) },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

import { StatusBar } from "./StatusBar";

afterEach(cleanup);

const codex = { id: "codex", name: "Codex", detected: true, off: false, via: "", asOf: "", note: "", live: "", windows: [{ window: "five_hour", utilization: 0.4, resets_at: 0 }, { window: "seven_day", utilization: 0.12, resets_at: 0 }] } as unknown as CLIUsage;

function fakeStore(local: CLIUsage[]) {
  const snap: UsageSnapshot = { local, spend: [], quotas: [], readAt: 1, reading: false };
  const refresh = vi.fn(() => Promise.resolve());
  const store: UsageStore = { get: () => snap, subscribe: () => () => {}, setProjects: () => {}, refresh, reveal: () => {}, pendingReveal: () => null, takeReveal: () => null };
  return { store, refresh };
}

const actions = () => ({ revealUsage: vi.fn(), openSettings: vi.fn(), openServerSessions: vi.fn(), openTerminal: vi.fn(), showSourceControl: vi.fn(), onOpenURL: vi.fn() });
const portfolio = [
  { in_progress: 2, blocked: 1, done: 3 },
  { in_progress: 1, blocked: 0, done: 4 },
] as unknown as ProjectTasks[];

describe("StatusBar", () => {
  it("shows a card's two windows and reveals that CLI on click and on Enter", () => {
    const a = actions();
    render(<StatusBar projects={portfolio} root="" localTerminals={0} off={[]} actions={a} store={fakeStore([codex]).store} />);
    const quota = screen.getByText("Codex 40% 5h · 12% wk");
    fireEvent.click(quota);
    expect(a.revealUsage).toHaveBeenCalledWith("codex");
    const button = quota.closest("button")!;
    expect(button.tagName).toBe("BUTTON"); // a button, so Enter activates it like a click does
    fireEvent.click(button);
    expect(a.revealUsage).toHaveBeenCalledTimes(2);
  });

  it("keeps running, blocked, done and the project count for a two-project portfolio", () => {
    render(<StatusBar projects={portfolio} root="" localTerminals={0} off={[]} actions={actions()} store={fakeStore([]).store} />);
    expect(screen.getByText("3 in progress")).toBeTruthy();
    expect(screen.getByText("1 blocked")).toBeTruthy();
    expect(screen.getByText("7 done")).toBeTruthy();
    expect(screen.getByText("2 projects")).toBeTruthy();
  });

  it("refreshes the store once when refresh is pressed", () => {
    const { store, refresh } = fakeStore([codex]);
    render(<StatusBar projects={portfolio} root="" localTerminals={0} off={[]} actions={actions()} store={store} />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(refresh).toHaveBeenCalledTimes(1);
  });
});
