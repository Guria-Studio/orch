import { describe, expect, it, vi } from "vitest";
import { onceLoader, whenIdle, type IdleHost } from "./chunkLoad";

describe("onceLoader", () => {
  it("loads once, however many ask, during the load and after", async () => {
    const load = vi.fn(async () => "chunk");
    const get = onceLoader(load);
    const a = get();
    const b = get();
    expect(a).toBe(b);
    expect(await a).toBe("chunk");
    expect(await get()).toBe("chunk");
    expect(load).toHaveBeenCalledTimes(1);
  });

  it("forgets a failed load, so the next ask tries again", async () => {
    const load = vi.fn<() => Promise<string>>().mockRejectedValueOnce(new Error("504")).mockResolvedValueOnce("chunk");
    const get = onceLoader(load);
    await expect(get()).rejects.toThrow("504");
    expect(await get()).toBe("chunk");
    expect(await get()).toBe("chunk");
    expect(load).toHaveBeenCalledTimes(2);
  });

  it("shares a load that is still failing with everyone who asked meanwhile", async () => {
    let fail = (_: Error) => {};
    const load = vi.fn(() => new Promise<string>((_, reject) => (fail = reject)));
    const get = onceLoader(load);
    const a = get();
    const b = get();
    fail(new Error("gone"));
    await expect(a).rejects.toThrow("gone");
    await expect(b).rejects.toThrow("gone");
    expect(load).toHaveBeenCalledTimes(1);
  });
});

// A host with only what each case gives it.
function host(over: Partial<IdleHost> = {}): IdleHost {
  return { setTimeout: vi.fn(() => 7), clearTimeout: vi.fn(), ...over };
}

describe("whenIdle", () => {
  it("waits for an idle moment when the webview has requestIdleCallback", () => {
    const fn = vi.fn();
    let idle = () => {};
    const h = host({ requestIdleCallback: vi.fn((cb: () => void) => ((idle = cb), 3)), cancelIdleCallback: vi.fn() });
    whenIdle(fn, h);
    expect(h.requestIdleCallback).toHaveBeenCalledWith(expect.any(Function), { timeout: expect.any(Number) });
    expect(h.setTimeout).not.toHaveBeenCalled();
    expect(fn).not.toHaveBeenCalled();
    idle();
    expect(fn).toHaveBeenCalledTimes(1);
  });

  it("falls back to a delay where there is none (WKWebView)", () => {
    const fn = vi.fn();
    let later = () => {};
    const h = host({ setTimeout: vi.fn((cb: () => void, ms: number) => ((later = cb), expect(ms).toBeGreaterThan(0), 9)) });
    whenIdle(fn, h);
    expect(h.setTimeout).toHaveBeenCalledTimes(1);
    later();
    expect(fn).toHaveBeenCalledTimes(1);
  });

  it("shares one load between a use before the idle prefetch and the prefetch itself", async () => {
    const load = vi.fn(async () => "chunk");
    const get = onceLoader(load);
    let idle = () => {};
    whenIdle(() => void get(), host({ requestIdleCallback: vi.fn((cb: () => void) => ((idle = cb), 3)) }));
    const first = get(); // a view opened before the window went idle
    idle(); // the prefetch fires
    expect(await first).toBe("chunk");
    expect(await get()).toBe("chunk"); // and one more use after it
    expect(load).toHaveBeenCalledTimes(1);
  });

  it("cancels what it scheduled, either way", () => {
    const withIdle = host({ requestIdleCallback: vi.fn(() => 3), cancelIdleCallback: vi.fn() });
    whenIdle(() => {}, withIdle)();
    expect(withIdle.cancelIdleCallback).toHaveBeenCalledWith(3);

    const without = host();
    whenIdle(() => {}, without)();
    expect(without.clearTimeout).toHaveBeenCalledWith(7);
  });
});
