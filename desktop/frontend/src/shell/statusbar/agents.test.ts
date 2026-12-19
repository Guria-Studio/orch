// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { CLIUsage } from "../../models";

const h = vi.hoisted(() => ({ connected: vi.fn() }));
vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ ChatService: { ConnectedAgents: h.connected } }));

import { useHostAgents } from "./agents";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const local = [{ id: "claude", detected: true }] as CLIUsage[];
const REMOTE = "ssh://box/work/app";

describe("useHostAgents", () => {
  it("derives a local folder's answer with no call", () => {
    const { result } = renderHook(() => useHostAgents("/work/app", true, 0, local));
    expect(result.current?.found).toEqual(["claude"]);
    expect(h.connected).not.toHaveBeenCalled();
  });

  it("asks a remote folder once, again on a refreshKey change and on focus", async () => {
    h.connected.mockResolvedValue([{ id: "o", name: "O", cli: "opencode" }]);
    const { result, rerender } = renderHook(({ k }) => useHostAgents(REMOTE, true, k, null), { initialProps: { k: 0 } });
    await vi.waitFor(() => expect(result.current?.found).toEqual(["opencode"]));
    expect(h.connected).toHaveBeenCalledTimes(1);
    expect(h.connected).toHaveBeenCalledWith(REMOTE);
    rerender({ k: 1 });
    await vi.waitFor(() => expect(h.connected).toHaveBeenCalledTimes(2));
    act(() => void window.dispatchEvent(new Event("focus")));
    await vi.waitFor(() => expect(h.connected).toHaveBeenCalledTimes(3));
  });

  it("keeps the previous answer when a call is rejected", async () => {
    h.connected.mockResolvedValueOnce([{ id: "o", name: "O", cli: "opencode" }]);
    const { result } = renderHook(() => useHostAgents(REMOTE, true, 0, null));
    await vi.waitFor(() => expect(result.current?.found).toEqual(["opencode"]));
    h.connected.mockRejectedValueOnce(new Error("link down"));
    act(() => void window.dispatchEvent(new Event("focus")));
    await vi.waitFor(() => expect(h.connected).toHaveBeenCalledTimes(2));
    await act(async () => {});
    expect(result.current?.found).toEqual(["opencode"]);
  });

  it("makes no call when disabled", () => {
    const { result } = renderHook(() => useHostAgents(REMOTE, false, 0, null));
    act(() => void window.dispatchEvent(new Event("focus")));
    expect(h.connected).not.toHaveBeenCalled();
    expect(result.current).toBeNull();
  });
});
