// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ checkout: vi.fn() }));
vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: { Checkout: h.checkout } }));

import { CHECKOUT_POLL_MS, useCheckout } from "./checkout";

const settle = () => act(async () => {});
const wt = { Branch: "feat/x", Repo: true, Worktree: true };

beforeEach(() => {
  // Only the interval is faked: the promises the hook awaits stay real.
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  h.checkout.mockResolvedValue(wt);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.clearAllMocks();
});

type P = { root: string; remote: boolean; enabled: boolean; key: number };
const mount = (p: P) => renderHook((q: P) => useCheckout(q.root, q.remote, q.enabled, q.key), { initialProps: p });
const local: P = { root: "/p", remote: false, enabled: true, key: 0 };
const remote: P = { root: "devbox:/p", remote: true, enabled: true, key: 0 };

describe("useCheckout, a local folder", () => {
  it("reads on mount", async () => {
    const { result } = mount(local);
    await settle();
    expect(h.checkout).toHaveBeenCalledTimes(1);
    expect(h.checkout).toHaveBeenCalledWith("/p");
    expect(result.current).toEqual(wt);
  });

  it("reads again on refreshKey", async () => {
    const { rerender } = mount(local);
    await settle();
    rerender({ ...local, key: 1 });
    await settle();
    expect(h.checkout).toHaveBeenCalledTimes(2);
  });

  it("reads again on window focus", async () => {
    mount(local);
    await settle();
    await act(async () => {
      window.dispatchEvent(new Event("focus"));
    });
    expect(h.checkout).toHaveBeenCalledTimes(2);
  });

  it("reads again on the 60 s tick", async () => {
    mount(local);
    await settle();
    await act(async () => {
      vi.advanceTimersByTime(CHECKOUT_POLL_MS);
    });
    expect(h.checkout).toHaveBeenCalledTimes(2);
  });

  it("reads the new folder when the root changes", async () => {
    const { result, rerender } = mount(local);
    await settle();
    h.checkout.mockResolvedValue({ Branch: "main", Repo: true, Worktree: false });
    rerender({ ...local, root: "/q" });
    await settle();
    expect(h.checkout).toHaveBeenLastCalledWith("/q");
    expect(result.current?.Branch).toBe("main");
  });

  it("does not show one folder's answer for another", async () => {
    const { result, rerender } = mount(local);
    await settle();
    h.checkout.mockReturnValue(new Promise(() => {}));
    rerender({ ...local, root: "/q" });
    expect(result.current).toBeNull();
  });

  it("answers null when the call is rejected", async () => {
    h.checkout.mockRejectedValue(new Error("gone"));
    const { result } = mount(local);
    await settle();
    expect(result.current).toBeNull();
  });

  it("makes no call when disabled", async () => {
    const { result } = mount({ ...local, enabled: false });
    await settle();
    expect(h.checkout).not.toHaveBeenCalled();
    expect(result.current).toBeNull();
  });
});

describe("useCheckout, a remote folder", () => {
  it("reads on mount and on refreshKey", async () => {
    const { rerender } = mount(remote);
    await settle();
    expect(h.checkout).toHaveBeenCalledTimes(1);
    expect(h.checkout).toHaveBeenCalledWith("devbox:/p");
    rerender({ ...remote, key: 1 });
    await settle();
    expect(h.checkout).toHaveBeenCalledTimes(2);
  });

  it("does not read on the 60 s tick nor on focus", async () => {
    mount(remote);
    await settle();
    await act(async () => {
      vi.advanceTimersByTime(CHECKOUT_POLL_MS * 3);
      window.dispatchEvent(new Event("focus"));
    });
    await settle();
    expect(h.checkout).toHaveBeenCalledTimes(1);
  });
});
