import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { LAST_SEEN_KEY, LAST_SEEN_MAX, seen, watchLastSeen } from "./lastSeen";

const MIN = 60_000;
const T = Date.parse("2026-12-26T12:00:00Z");
const A = "/p/a";
const B = "/r/srv/p/b";

function memory(initial?: string) {
  const data = new Map<string, string>(initial === undefined ? [] : [[LAST_SEEN_KEY, initial]]);
  return { data, getItem: (k: string) => data.get(k) ?? null, setItem: (k: string, v: string) => void data.set(k, v) };
}
const stored = (s: ReturnType<typeof memory>) => JSON.parse(s.data.get(LAST_SEEN_KEY)!) as Record<string, number>;
const fail = () => {
  throw new Error("blocked");
};

describe("seen", () => {
  it("gives nothing for a project seen for the first time", () => {
    const s = memory();
    expect(seen([A, B], T, s)).toEqual(new Map());
    expect(stored(s)).toEqual({ [A]: T, [B]: T });
  });

  it("gives nothing after 9 minutes and since after 10", () => {
    const s = memory();
    seen([A], T, s);
    expect(seen([A], T + 9 * MIN, s)).toEqual(new Map());
    expect(seen([A], T + 19 * MIN, s)).toEqual(new Map([[A, T + 9 * MIN]]));
    expect(seen([A], T + 19 * MIN, s)).toEqual(new Map());
  });

  it("keeps each project's own time, across a restart", () => {
    const s = memory(JSON.stringify({ [A]: T, [B]: T + 55 * MIN }));
    expect(seen([A, B], T + 60 * MIN, s)).toEqual(new Map([[A, T]]));
  });

  it("keeps the projects it was not asked about", () => {
    const s = memory(JSON.stringify({ [B]: T }));
    seen([A], T + MIN, s);
    expect(stored(s)).toEqual({ [A]: T + MIN, [B]: T });
  });

  it("announces nothing for a time in the future, and records the clock's", () => {
    const s = memory(JSON.stringify({ [A]: T + 60 * MIN }));
    expect(seen([A], T, s)).toEqual(new Map());
    expect(stored(s)).toEqual({ [A]: T });
  });

  it.each(["{", "null", "7", "[1,2]", '"x"', `{"${A}":"yesterday"}`, `{"${A}":null}`, `{"${A}":-5}`, `{"${A}":0}`, `{"${A}":1e999}`])("reads %s as never seen", (raw) => {
    const s = memory(raw);
    expect(seen([A], T, s)).toEqual(new Map());
    expect(stored(s)).toEqual({ [A]: T });
  });

  it("survives a storage that throws or is missing", () => {
    expect(seen([A], T, { getItem: fail, setItem: fail })).toEqual(new Map());
    expect(seen([A], T, null)).toEqual(new Map());
  });

  it("does not announce an absence because writes fail", () => {
    const s = { getItem: () => JSON.stringify({ [A]: T }), setItem: fail };
    seen([A], T + MIN, s);
    for (let m = 2; m <= 30; m++) expect(seen([A], T + m * MIN, s)).toEqual(new Map());
    expect(seen([A], T + 45 * MIN, s)).toEqual(new Map([[A, T + 30 * MIN]]));
  });

  it("drops the oldest entries past the cap", () => {
    const old = Object.fromEntries(Array.from({ length: LAST_SEEN_MAX }, (_, i) => [`/p/old${i}`, T - MIN - i]));
    const s = memory(JSON.stringify(old));
    seen([A], T, s);
    const kept = stored(s);
    expect(Object.keys(kept)).toHaveLength(LAST_SEEN_MAX);
    expect(kept[A]).toBe(T);
    expect(kept[`/p/old${LAST_SEEN_MAX - 1}`]).toBeUndefined();
  });
});

describe("watchLastSeen", () => {
  let visibility: DocumentVisibilityState;
  let target: EventTarget & { readonly visibilityState: DocumentVisibilityState };
  const turn = (v: DocumentVisibilityState) => {
    visibility = v;
    target.dispatchEvent(new Event("visibilitychange"));
  };

  beforeEach(() => {
    vi.useFakeTimers({ now: T });
    visibility = "visible";
    target = Object.defineProperty(new EventTarget(), "visibilityState", { get: () => visibility }) as typeof target;
  });
  afterEach(() => vi.useRealTimers());

  it("writes at once and every 30 s while visible, and stops", () => {
    const s = memory();
    const stop = watchLastSeen([A], () => {}, { doc: target, store: s });
    expect(stored(s)[A]).toBe(T);
    vi.advanceTimersByTime(30_000);
    expect(stored(s)[A]).toBe(T + 30_000);
    stop();
    vi.advanceTimersByTime(60_000);
    turn("hidden");
    expect(stored(s)[A]).toBe(T + 30_000);
  });

  it("does not write while hidden, and reports the absence on the way back", () => {
    const s = memory();
    const onAway = vi.fn();
    const stop = watchLastSeen([A], onAway, { doc: target, store: s });
    vi.advanceTimersByTime(10_000);
    turn("hidden");
    vi.advanceTimersByTime(20 * MIN);
    expect(stored(s)[A]).toBe(T + 10_000);
    expect(onAway).not.toHaveBeenCalled();
    turn("visible");
    expect(onAway).toHaveBeenCalledExactlyOnceWith(new Map([[A, T + 10_000]]));
    stop();
  });

  it("writes nothing when it starts hidden, and reports what a restart left", () => {
    visibility = "hidden";
    const s = memory(JSON.stringify({ [A]: T - 15 * MIN }));
    const onAway = vi.fn();
    const stop = watchLastSeen([A], onAway, { doc: target, store: s });
    expect(stored(s)[A]).toBe(T - 15 * MIN);
    turn("visible");
    expect(onAway).toHaveBeenCalledExactlyOnceWith(new Map([[A, T - 15 * MIN]]));
    stop();
  });
});
