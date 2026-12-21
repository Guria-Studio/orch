// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ sessions: vi.fn() }));
vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Servers: { Sessions: h.sessions } }));

import { countSessions, SESSIONS_POLL_MS, useSessionCount } from "./sessions";

const s = (ID: string, Kind: string) => ({ ID, Kind, Title: "", Dir: "", Started: "" });
const settle = () => act(async () => {});

beforeEach(() => {
  // Only the interval is faked: the promises the hook awaits stay real.
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  h.sessions.mockResolvedValue([s("1", "terminal"), s("2", "terminal"), s("3", "chat")]);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.clearAllMocks();
});

type P = { id: string; state: string; enabled: boolean; key: number };
const mount = (p: P) => renderHook((q: P) => useSessionCount(q.id, q.state, q.enabled, q.key), { initialProps: p });
const base: P = { id: "devbox", state: "connected", enabled: true, key: 0 };

describe("countSessions", () => {
  it("counts every session and keeps the split", () => {
    expect(countSessions([s("1", "terminal"), s("2", "terminal"), s("3", "chat")], 7)).toEqual({ count: 3, terminals: 2, chats: 1, asOf: 7, stale: false });
    expect(countSessions(null, 7).count).toBe(0);
  });
});

describe("useSessionCount", () => {
  it("makes no call for a local folder", async () => {
    const { result } = mount({ ...base, id: "" });
    await settle();
    expect(h.sessions).not.toHaveBeenCalled();
    expect(result.current).toBeNull();
  });

  it("makes no call when disabled", async () => {
    const { result } = mount({ ...base, enabled: false });
    await settle();
    expect(h.sessions).not.toHaveBeenCalled();
    expect(result.current).toBeNull();
  });

  it("reads a connected server on mount and counts terminals and chats together", async () => {
    const { result } = mount(base);
    await settle();
    expect(h.sessions).toHaveBeenCalledTimes(1);
    expect(h.sessions).toHaveBeenCalledWith("devbox");
    expect(result.current).toMatchObject({ count: 3, terminals: 2, chats: 1, stale: false });
  });

  it("reads again when the server's state goes reconnecting then connected", async () => {
    const { rerender } = mount(base);
    await settle();
    rerender({ ...base, state: "reconnecting" });
    await settle();
    expect(h.sessions).toHaveBeenCalledTimes(1);
    rerender({ ...base, state: "connected" });
    await settle();
    expect(h.sessions).toHaveBeenCalledTimes(2);
  });

  it("reads again on refreshKey", async () => {
    const { rerender } = mount(base);
    await settle();
    rerender({ ...base, key: 1 });
    await settle();
    expect(h.sessions).toHaveBeenCalledTimes(2);
  });

  it("reads again on the 60 s tick", async () => {
    mount(base);
    await settle();
    await act(async () => {
      vi.advanceTimersByTime(SESSIONS_POLL_MS);
    });
    expect(h.sessions).toHaveBeenCalledTimes(2);
  });

  it("makes no call while offline and returns the last count, stale", async () => {
    const { result, rerender } = mount(base);
    await settle();
    const asOf = result.current!.asOf;
    rerender({ ...base, state: "offline" });
    await act(async () => {
      vi.advanceTimersByTime(SESSIONS_POLL_MS * 2);
    });
    expect(h.sessions).toHaveBeenCalledTimes(1);
    expect(result.current).toMatchObject({ count: 3, asOf, stale: true });
  });

  it("keeps the last count, stale, when a read fails", async () => {
    const { result, rerender } = mount(base);
    await settle();
    h.sessions.mockRejectedValue(new Error("gone"));
    rerender({ ...base, key: 1 });
    await settle();
    expect(result.current).toMatchObject({ count: 3, stale: true });
  });

  it("does not show one server's count for another", async () => {
    const { result, rerender } = mount(base);
    await settle();
    rerender({ ...base, id: "other", state: "offline" });
    expect(result.current).toBeNull();
  });
});
