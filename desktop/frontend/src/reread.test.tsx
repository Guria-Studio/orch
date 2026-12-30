// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { RETURN_GAP_MS, useLatest, useOnReturn } from "./reread";

const later = (ms: number) => vi.setSystemTime(Date.now() + ms);
const focus = () => act(() => void window.dispatchEvent(new Event("focus")));
const visibility = (state: string) => {
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => state });
  act(() => void document.dispatchEvent(new Event("visibilitychange")));
};

beforeEach(() => vi.useFakeTimers({ toFake: ["Date"] }));
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  delete (document as { visibilityState?: string }).visibilityState;
});

describe("useOnReturn", () => {
  it("reads once per return, not for a second one within the gap", () => {
    const read = vi.fn();
    renderHook(() => useOnReturn(read));
    focus(); // the mount's own read is still fresh
    expect(read).not.toHaveBeenCalled();
    later(RETURN_GAP_MS);
    focus();
    visibility("visible"); // a window that comes back fires both
    expect(read).toHaveBeenCalledTimes(1);
  });

  it("does not read as the window is hidden, and stops with the screen", () => {
    const read = vi.fn();
    const hook = renderHook(() => useOnReturn(read));
    later(RETURN_GAP_MS);
    visibility("hidden");
    expect(read).not.toHaveBeenCalled();
    hook.unmount();
    visibility("visible");
    expect(read).not.toHaveBeenCalled();
  });
});

describe("useLatest", () => {
  it("drops an answer older than one already taken, and one superseded", () => {
    const { result } = renderHook(() => useLatest());
    const first = result.current.ask();
    const second = result.current.ask();
    expect(second()).toBe(true);
    expect(first()).toBe(false);
    const third = result.current.ask();
    result.current.supersede();
    expect(third()).toBe(false);
  });

  it("keeps an older answer when the newer question never answered", () => {
    const { result } = renderHook(() => useLatest());
    const first = result.current.ask();
    result.current.ask(); // fails, or is still on its way
    expect(first()).toBe(true);
  });
});
