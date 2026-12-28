// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useRunData } from "./useRunData";

// The run panel's reads of a server's dashboard: they go over an ssh tunnel,
// so one can fail, and each one costs.
const project = { project_id: "app", server: "ab12cd34" };

let failing = false;
let status = "live";
let reads = 0; // of /api/now
let visibility: DocumentVisibilityState = "visible";

beforeEach(() => {
  failing = false;
  status = "live";
  reads = 0;
  visibility = "visible";
  vi.useFakeTimers();
  vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visibility);
  vi.stubGlobal("fetch", async (url: string) => {
    if (url.includes("/api/now")) reads++;
    if (failing) throw new Error("tunnel");
    const body = url.includes("/api/now") ? { run: { run_id: "r1", status } } : url.includes("/api/events") ? { events: [] } : {};
    return { ok: true, json: async () => body };
  });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
const mount = (running: boolean) => renderHook((p: { running: boolean }) => useRunData(project, p.running), { initialProps: { running } });

describe("a live run whose read fails", () => {
  // The last task ends and the read of that moment fails: the panel said
  // "Running" for good.
  it("is read again after the count drops to none", async () => {
    const hook = mount(true);
    await pass(0);
    failing = true;
    status = "ended";
    hook.rerender({ running: false });
    await pass(0);
    failing = false;
    await pass(30_000);
    expect(hook.result.current.now?.run?.status).toBe("ended");
  });

  it("waits longer after each failure, up to a minute, and goes back to 5 s", async () => {
    mount(true);
    await pass(0);
    failing = true;
    const at: number[] = [];
    let seen = reads;
    for (let s = 1; s <= 200; s++) {
      await pass(1000);
      if (reads > seen) at.push(s);
      seen = reads;
    }
    expect(at).toEqual([5, 10, 20, 40, 80, 140, 200]);
    failing = false;
    await pass(60_000);
    seen = reads;
    await pass(5000);
    expect(reads).toBe(seen + 1);
  });
});

describe("a hidden window", () => {
  it("reads nothing, and reads again within 5 s of showing", async () => {
    mount(true);
    await pass(0);
    visibility = "hidden";
    const before = reads;
    await pass(60_000);
    expect(reads).toBe(before);
    visibility = "visible";
    await pass(5000);
    expect(reads).toBe(before + 1);
  });
});
