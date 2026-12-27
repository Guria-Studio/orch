// @vitest-environment jsdom
import { cleanup, render, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import type { CLIUsage } from "../models";

vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Browser: { Listening: () => Promise.resolve([]) },
  Tunnels: { List: () => Promise.resolve([]) },
  Updates: { Status: () => Promise.resolve({ current: "dev", off: "dev" }) },
  Projects: { CLIUsage: () => Promise.resolve([]), UsageSpend: () => Promise.resolve([]) },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("./UpdateNotice", () => ({ UpdateNotice: () => <span>update notice</span>, UpdateReady: () => null }));

import { createUsageStore } from "../usageStore";
import { StatusBar } from "./StatusBar";
import { Usage } from "./Usage";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

const cli = (id: string, utilization: number): CLIUsage =>
  ({ id, name: id, via: "", detected: true, off: false, asOf: "", note: "", windows: [{ window: "five_hour", utilization, resets_at: 0 }] }) as unknown as CLIUsage;

const actions = { revealUsage: vi.fn(), openSettings: vi.fn(), openServerSessions: vi.fn(), openTerminal: vi.fn(), showSourceControl: vi.fn(), onOpenURL: vi.fn() };
const ALL = ["tasks", "quota", "agents", "spend", "server", "terminals", "branch", "ports", "projects", "refresh"];

// A store whose subscribers are counted: the panel's one, and the footer's if
// it ever subscribed.
function counted() {
  const store = createUsageStore({ cliUsage: async () => [cli("claude", 0.4), cli("codex", 0.82)], usageSpend: async () => [], quota: async () => [] });
  const subscribe = vi.fn(store.subscribe);
  return { store: { ...store, subscribe }, subscribe };
}

describe("StatusBar with every switch off, beside the Usage panel", () => {
  it("leaves the panel showing every provider, read only by the panel's subscription", async () => {
    localStorage.setItem("orch.usage.collapsed", "0");
    const { store, subscribe } = counted();
    render(
      <>
        <Usage store={store} />
        <StatusBar projects={[] as ProjectTasks[]} root="/r" localTerminals={0} off={ALL} actions={actions} store={store} />
      </>,
    );
    await waitFor(() => expect(document.getElementById("usage-card-claude")).not.toBeNull());
    expect(document.getElementById("usage-card-codex")).not.toBeNull();
    // The panel subscribes (it also listens for reveal requests); the footer does not.
    const before = subscribe.mock.calls.length;
    cleanup();
    render(<StatusBar projects={[] as ProjectTasks[]} root="/r" localTerminals={0} off={ALL} actions={actions} store={store} />);
    expect(subscribe.mock.calls.length).toBe(before);
  });
});
