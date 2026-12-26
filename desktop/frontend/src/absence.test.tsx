// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useAbsence } from "./absence";
import { LAST_SEEN_KEY } from "./lastSeen";

const MIN = 60_000;
const T = Date.parse("2026-12-26T12:00:00Z");
// New for each test: lastSeen.ts remembers what this run wrote, whatever the storage says.
let run = 0;
let A = "";
let B = "";

beforeEach(() => {
  run++;
  A = `/p/a${run}`;
  B = `/r/srv/p/b${run}`;
  vi.useFakeTimers();
  vi.setSystemTime(T);
  localStorage.clear();
  vi.stubGlobal("fetch", async () => ({ ok: true, json: async () => ({ events: [], tasks: [] }) }));
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const hook = (bases: string[]) => renderHook((b: string[]) => useAbsence(b), { initialProps: bases });
const tick = (ms: number) => act(async () => void (await vi.advanceTimersByTimeAsync(ms)));
const since = (r: ReturnType<typeof hook>["result"]) => [...(r.current.absence ?? [])].map(([base, e]) => [base, e.since]);
const lastSeen = (at: Record<string, number>) => localStorage.setItem(LAST_SEEN_KEY, JSON.stringify(at));

describe("useAbsence", () => {
  it("gives the projects last seen long ago, until dismissed", async () => {
    lastSeen({ [A]: T - 60 * MIN, [B]: T - MIN });
    const { result } = hook([A, B]);
    await tick(0);
    expect(since(result)).toEqual([[A, T - 60 * MIN]]);
    act(() => result.current.dismiss());
    await tick(MIN);
    expect(result.current.absence).toBeNull();
  });

  it("is not an absence when a server's project drops off the list and comes back", async () => {
    const h = hook([A, B]);
    await tick(MIN);
    h.rerender([A]);
    await tick(20 * MIN);
    h.rerender([A, B]);
    await tick(MIN);
    expect(h.result.current.absence).toBeNull();
  });

  it("adds a server's project that is listed later to what is shown", async () => {
    lastSeen({ [A]: T - 60 * MIN, [B]: T - 30 * MIN });
    const h = hook([A]);
    await tick(0);
    const first = h.result.current.absence!.get(A);
    h.rerender([A, B]);
    await tick(0);
    expect(since(h.result)).toEqual([[A, T - 60 * MIN], [B, T - 30 * MIN]]);
    expect(h.result.current.absence!.get(A)).toBe(first); // not read again
  });

  it("replaces what is shown with the next absence", async () => {
    lastSeen({ [A]: T - 60 * MIN });
    const h = hook([A]);
    await tick(0);
    // The computer sleeps: the clock moves, no timer runs.
    vi.setSystemTime(T + 120 * MIN);
    await tick(30_000);
    expect(since(h.result)).toEqual([[A, T]]);
  });
});
