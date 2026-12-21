// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from "vitest";
import type { CLISpend, CLIUsage } from "./models";
import type { Quota } from "./shell/Usage";

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: { CLIUsage: vi.fn(), UsageSpend: vi.fn() } }));

import { USAGE_PREFS_EVENT, createUsageStore, type UsageLoaders } from "./usageStore";

const q = (backend: string): Quota => ({ backend, windows: [], seen_at: "2026-01-01T00:00:00Z", disabled: false });

function loaders(over: Partial<UsageLoaders> = {}) {
  return {
    cliUsage: vi.fn(async () => [{ id: "codex" }] as unknown as CLIUsage[]),
    usageSpend: vi.fn(async () => [{ cli: "pi" }] as unknown as CLISpend[]),
    quota: vi.fn(async (id: string) => [q(id)]),
    ...over,
  } as { [K in keyof UsageLoaders]: Mock<UsageLoaders[K]> };
}

let clock = 0;
const make = (l: UsageLoaders) => createUsageStore(l, { every: 60_000, now: () => clock });
// Lets every pending promise settle, without waiting on any timer.
const settle = () => vi.advanceTimersByTimeAsync(0);

beforeEach(() => {
  vi.useFakeTimers();
  clock = 1_000_000;
});
afterEach(() => vi.useRealTimers());

const tick = async () => {
  clock += 60_000;
  await vi.advanceTimersByTimeAsync(60_000);
};

describe("usageStore polling", () => {
  it("calls no loader without a subscriber", async () => {
    const l = loaders();
    make(l);
    await tick();
    await tick();
    await tick();
    expect(l.cliUsage).not.toHaveBeenCalled();
    expect(l.usageSpend).not.toHaveBeenCalled();
  });

  it("reads once for the first subscriber and none for a second within 60 s", async () => {
    const l = loaders();
    const s = make(l);
    s.subscribe(() => {});
    await settle();
    expect(l.cliUsage).toHaveBeenCalledTimes(1);
    s.subscribe(() => {});
    await settle();
    expect(l.cliUsage).toHaveBeenCalledTimes(1);
    expect(s.get().local).toHaveLength(1);
    expect(s.get().readAt).toBe(clock);
  });

  it("repeats every 60 s while subscribed and stops after the last unsubscribe", async () => {
    const l = loaders();
    const s = make(l);
    const off1 = s.subscribe(() => {});
    const off2 = s.subscribe(() => {});
    await settle();
    await tick();
    await tick();
    expect(l.cliUsage).toHaveBeenCalledTimes(3);
    off1();
    await tick();
    expect(l.cliUsage).toHaveBeenCalledTimes(4);
    off2();
    await tick();
    await tick();
    expect(l.cliUsage).toHaveBeenCalledTimes(4);
  });

  it("reads again for a subscriber that arrives after the last read went stale", async () => {
    const l = loaders();
    const s = make(l);
    s.subscribe(() => {})();
    await settle();
    clock += 61_000;
    s.subscribe(() => {});
    await settle();
    expect(l.cliUsage).toHaveBeenCalledTimes(2);
  });
});

describe("usageStore reads", () => {
  it("coalesces refresh calls in flight into one read", async () => {
    const l = loaders();
    const s = make(l);
    await Promise.all([s.refresh(), s.refresh()]);
    expect(l.cliUsage).toHaveBeenCalledTimes(1);
    expect(l.usageSpend).toHaveBeenCalledTimes(1);
  });

  it("delivers spend and quotas when cliUsage rejects", async () => {
    const l = loaders({ cliUsage: vi.fn(async () => Promise.reject(new Error("boom"))) });
    const s = make(l);
    s.setProjects(["a"]);
    await s.refresh();
    expect(s.get().local).toEqual([]);
    expect(s.get().spend).toHaveLength(1);
    expect(s.get().quotas.map((x) => x.backend)).toEqual(["a"]);
    expect(s.get().reading).toBe(false);
  });

  it("reads when the project set changes, not when it is the same", async () => {
    const l = loaders();
    const s = make(l);
    s.setProjects(["a"]);
    await settle();
    s.setProjects(["a"]);
    await settle();
    expect(l.cliUsage).toHaveBeenCalledTimes(1);
    expect(l.quota).toHaveBeenCalledTimes(1);
    s.setProjects(["a", "b"]);
    await settle();
    expect(l.cliUsage).toHaveBeenCalledTimes(2);
    expect(l.quota.mock.calls.map((c) => c[0])).toEqual(["a", "a", "b"]);
  });

  it("rereads with the new set when it changes during a read", async () => {
    const l = loaders();
    const s = make(l);
    s.setProjects(["a"]);
    s.setProjects(["a", "b"]);
    await settle();
    await settle();
    expect(l.quota.mock.calls.map((c) => c[0])).toEqual(["a", "a", "b"]);
  });

  it("reads when settings change a ring", async () => {
    const l = loaders();
    make(l);
    window.dispatchEvent(new Event(USAGE_PREFS_EVENT));
    await settle();
    expect(l.cliUsage).toHaveBeenCalledTimes(1);
  });
});

describe("usageStore reveal", () => {
  it("holds a request until it is taken, once", () => {
    const s = make(loaders());
    expect(s.pendingReveal()).toBeNull();
    s.reveal("codex");
    expect(s.pendingReveal()).toBe("codex");
    expect(s.takeReveal()).toBe("codex");
    expect(s.takeReveal()).toBeNull();
    expect(s.pendingReveal()).toBeNull();
  });

  it("tells the listeners", () => {
    const s = make(loaders());
    const seen = vi.fn();
    s.subscribe(seen);
    seen.mockClear();
    s.reveal("codex");
    expect(seen).toHaveBeenCalled();
  });
});
