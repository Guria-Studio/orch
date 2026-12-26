import { describe, expect, it, vi } from "vitest";
import { createFileWatch, FRESH_DIRS, FRESH_FILES, FRESH_POLL_MS, FRESH_RETRY_MAX_MS, FRESH_RETRY_MS, type Fresh } from "./fileWatch";
import type { FreshFileChange, FreshRequest, FreshResult } from "./models";

const flush = () => new Promise<void>((ok) => setTimeout(ok, 0));

function fakeScheduler() {
  let now = 0;
  const tasks = new Set<{ at: number; fn: () => void }>();
  return {
    now: () => now,
    after(ms: number, fn: () => void) {
      const task = { at: now + ms, fn };
      tasks.add(task);
      return () => void tasks.delete(task);
    },
    pending: () => tasks.size,
    async advance(ms: number) {
      const end = now + ms;
      await flush();
      for (;;) {
        const due = [...tasks].filter((x) => x.at <= end).sort((a, b) => a.at - b.at)[0];
        if (!due) break;
        tasks.delete(due);
        now = due.at;
        due.fn();
        await flush();
      }
      now = end;
    },
  };
}

function fakeVisibility() {
  let shown = true;
  const listeners = new Set<() => void>();
  return {
    visible: () => shown,
    onChange(fn: () => void) {
      listeners.add(fn);
      return () => void listeners.delete(fn);
    },
    set(v: boolean) {
      shown = v;
      listeners.forEach((l) => l());
    },
    listeners: () => listeners.size,
  };
}

const answer = (part: Partial<FreshResult> = {}): FreshResult => ({ files: [], dirs: [], truncated: false, filesSeen: 0, dirsSeen: 0, ...part });
const file = (path: string, stamp: string, version: string): FreshFileChange => ({ path, stamp, version, gone: false });
const gone = (path: string): FreshFileChange => ({ path, stamp: "", version: "", gone: true });

function bed() {
  const scheduler = fakeScheduler();
  const visibility = fakeVisibility();
  const calls: { root: string; req: FreshRequest }[] = [];
  // What the next calls answer, oldest first; then empty answers.
  const queue: (FreshResult | Promise<FreshResult>)[] = [];
  const fresh = vi.fn((root: string, req: FreshRequest) => {
    calls.push({ root, req: structuredClone(req) });
    const seen = { filesSeen: req.files?.length ?? 0, dirsSeen: req.dirs?.length ?? 0 };
    return Promise.resolve(queue.shift() ?? answer(seen));
  });
  const watch = createFileWatch({ fresh, scheduler, visibility });
  const last = () => calls[calls.length - 1].req;
  return { scheduler, visibility, calls, queue, fresh, watch, last, tick: (n = 1) => scheduler.advance(n * FRESH_POLL_MS) };
}

const paths = (items: { path: string }[] | null) => (items ?? []).map((i) => i.path);
const noop = () => {};

describe("when it asks", () => {
  it("asks at once when a folder is registered, then every 2 000 ms", async () => {
    const b = bed();
    b.watch.watchDir("/a", "lib", noop);
    expect(b.calls).toEqual([{ root: "/a", req: { files: [], dirs: [{ path: "lib", stamp: "" }] } }]);
    await b.scheduler.advance(1_999);
    expect(b.calls).toHaveLength(1);
    await b.scheduler.advance(1);
    expect(b.calls).toHaveLength(2);
    await b.tick();
    expect(b.calls).toHaveLength(3);
    expect(FRESH_POLL_MS).toBe(2_000);
  });

  it("makes one call per root and tick, and one for two folders of a root", async () => {
    const b = bed();
    b.watch.watchDir("/a", "", noop);
    b.watch.watchDir("/a", "lib", noop);
    b.watch.watchDir("/b", "", noop);
    const before = b.calls.length;
    await b.tick();
    const tick = b.calls.slice(before);
    expect(tick.map((c) => c.root)).toEqual(["/a", "/b"]);
    expect(paths(tick[0].req.dirs).sort()).toEqual(["", "lib"]); // one call for both; their order moves with each answer
    expect(b.scheduler.pending()).toBe(1); // one timer for the window
  });

  it("does not double a call that has not answered, even after registering again", async () => {
    const b = bed();
    let release = (_: FreshResult) => {};
    b.queue.push(new Promise((ok) => (release = ok)));
    const stop = b.watch.watchDir("/a", "", noop);
    await b.tick(3);
    expect(b.calls).toHaveLength(1);
    stop();
    b.watch.watchDir("/a", "", noop);
    await b.tick();
    expect(b.calls).toHaveLength(1);
    release(answer());
    await b.tick();
    expect(b.calls).toHaveLength(2);
  });

  it("stops while the window is hidden and asks at once when it shows", async () => {
    const b = bed();
    b.watch.watchDir("/a", "", noop);
    await b.scheduler.advance(0);
    b.visibility.set(false);
    expect(b.scheduler.pending()).toBe(0);
    await b.tick(5);
    expect(b.calls).toHaveLength(1);
    b.visibility.set(true);
    expect(b.calls).toHaveLength(2);
    await b.tick();
    expect(b.calls).toHaveLength(3);
  });

  it("does not ask for what is registered while hidden, until the window shows", async () => {
    const b = bed();
    b.visibility.set(false);
    b.watch.watchDir("/a", "", noop);
    await b.tick(2);
    expect(b.calls).toHaveLength(0);
    expect(b.scheduler.pending()).toBe(0);
    b.visibility.set(true);
    expect(b.calls).toHaveLength(1);
  });

  it("stops the timer when the last item is removed", async () => {
    const b = bed();
    const a = b.watch.watchDir("/a", "", noop);
    const f = b.watch.watchFile("/a", "x", () => "v", noop);
    await b.scheduler.advance(0);
    a();
    a(); // twice is once
    expect(b.scheduler.pending()).toBe(1);
    f();
    expect(b.scheduler.pending()).toBe(0);
    expect(b.visibility.listeners()).toBe(0);
    await b.tick(3);
    expect(b.calls).toHaveLength(1);
  });

  it("shares the item of a path registered twice, until both stop", async () => {
    const b = bed();
    const first = vi.fn();
    const second = vi.fn();
    const stop = b.watch.watchDir("/a", "lib", first);
    b.watch.watchDir("/a", "lib", second);
    await b.tick();
    expect(paths(b.last().dirs)).toEqual(["lib"]);
    stop();
    b.queue.push(answer({ dirs: [{ path: "lib", stamp: "h", gone: false }] }));
    await b.tick();
    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledTimes(1);
  });

  it("asks a failed root again after 10 000 ms, and says nothing", async () => {
    const b = bed();
    const heard = vi.fn();
    b.fresh.mockImplementationOnce((root, req) => (b.calls.push({ root, req }), Promise.reject(new Error("no such method"))));
    b.watch.watchFile("/a", "x", () => "v", heard);
    await b.scheduler.advance(FRESH_RETRY_MS - 1);
    expect(b.calls).toHaveLength(1);
    await b.scheduler.advance(1);
    expect(b.calls).toHaveLength(2);
    expect(heard).not.toHaveBeenCalled();
    expect(FRESH_RETRY_MS).toBe(10_000);
  });

  it("takes a fresh that is not a function as a failed call", async () => {
    const scheduler = fakeScheduler();
    const heard = vi.fn();
    const watch = createFileWatch({ fresh: undefined as unknown as Fresh, scheduler, visibility: fakeVisibility() });
    const stop = watch.watchDir("/a", "", heard);
    await scheduler.advance(FRESH_RETRY_MS);
    expect(heard).not.toHaveBeenCalled();
    stop();
    expect(scheduler.pending()).toBe(0);
  });

  it("drops a failed root's wait with its last item", async () => {
    const b = bed();
    b.fresh.mockImplementationOnce(() => Promise.reject(new Error("x")));
    const stop = b.watch.watchDir("/a", "", noop);
    await b.scheduler.advance(0);
    stop();
    expect(b.scheduler.pending()).toBe(0);
    b.watch.watchDir("/a", "", noop);
    expect(b.calls).toHaveLength(1); // the first was not recorded; this one is asked at once
  });
});

describe("the caps", () => {
  it("asks about 300 folders within two ticks, 256 at a time", async () => {
    const b = bed();
    const all = Array.from({ length: 300 }, (_, i) => `d${i}`);
    all.forEach((d) => b.watch.watchDir("/a", d, noop));
    await b.scheduler.advance(0);
    const before = b.calls.length;
    await b.tick(2);
    const asked = b.calls.slice(before).map((c) => paths(c.req.dirs));
    expect(asked.map((a) => a.length)).toEqual([FRESH_DIRS, FRESH_DIRS]);
    expect(new Set(asked.flat()).size).toBe(300);
    expect(FRESH_DIRS).toBe(256);
  });

  it("asks about every file in turn, 32 at a time", async () => {
    const b = bed();
    for (let i = 0; i < 40; i++) b.watch.watchFile("/a", `f${i}`, () => "v", noop);
    await b.scheduler.advance(0);
    const before = b.calls.length;
    await b.tick(2);
    const asked = b.calls.slice(before).map((c) => paths(c.req.files));
    expect(asked.map((a) => a.length)).toEqual([FRESH_FILES, FRESH_FILES]);
    expect(new Set(asked.flat()).size).toBe(40);
    expect(FRESH_FILES).toBe(32);
  });

  // A slow disk: each call looks at only the first few items of each list.
  it.each([
    { folders: 40, seen: 9, polls: 5 },
    { folders: 256, seen: 20, polls: 13 },
  ])("asks about each of $folders folders when a call looks at $seen", async ({ folders, seen, polls }) => {
    const b = bed();
    b.fresh.mockImplementation((root, req) => {
      b.calls.push({ root, req: structuredClone(req) });
      return Promise.resolve(answer({ truncated: true, dirsSeen: Math.min(seen, req.dirs!.length) }));
    });
    for (let i = 0; i < folders; i++) b.watch.watchDir("/a", `d${i}`, noop);
    await b.scheduler.advance(0);
    const before = b.calls.length;
    await b.tick(polls);
    const looked = b.calls.slice(before).flatMap((c) => paths(c.req.dirs).slice(0, seen));
    expect(new Set(looked).size).toBe(folders);
  });

  it("moves each list on by its own count", async () => {
    const b = bed();
    for (const x of ["a", "b", "c"]) {
      b.watch.watchFile("/r", `f${x}`, () => "v", noop);
      b.watch.watchDir("/r", `d${x}`, noop);
    }
    await b.scheduler.advance(0);
    await b.tick();
    const before = { files: paths(b.last().files), dirs: paths(b.last().dirs) };
    b.queue.push(answer({ truncated: true, filesSeen: 2, dirsSeen: 1 }));
    await b.tick(2);
    const moved = (list: string[], n: number) => [...list.slice(n), ...list.slice(0, n)];
    expect(paths(b.last().files)).toEqual(moved(before.files, 2));
    expect(paths(b.last().dirs)).toEqual(moved(before.dirs, 1));
  });

  it("moves on by one when a list was not looked at, so its first item cannot hold the rest", async () => {
    const b = bed();
    ["a", "b", "c"].forEach((d) => b.watch.watchDir("/r", d, noop));
    await b.scheduler.advance(0);
    await b.tick();
    const [first, ...rest] = paths(b.last().dirs);
    b.queue.push(answer({ truncated: true }));
    await b.tick(2);
    expect(paths(b.last().dirs)).toEqual([...rest, first]);
  });
});

describe("failures in a row", () => {
  // Every call fails until works is set; at holds when each call was made.
  function failing() {
    const b = bed();
    const at: number[] = [];
    const state = { works: false };
    b.fresh.mockImplementation(() => {
      at.push(b.scheduler.now());
      return state.works ? Promise.resolve(answer({ dirsSeen: 1 })) : Promise.reject(new Error("dead disk"));
    });
    return { ...b, at, state };
  }

  it("waits 10, 20, 40 s and on, 5 minutes at most, and starts again after a good answer", async () => {
    const b = failing();
    b.watch.watchDir("/a", "", noop);
    await b.scheduler.advance(910_000);
    expect(b.at).toEqual([0, 10_000, 30_000, 70_000, 150_000, 310_000, 610_000, 910_000]);
    expect(FRESH_RETRY_MAX_MS).toBe(300_000);

    b.state.works = true;
    await b.scheduler.advance(FRESH_RETRY_MAX_MS);
    b.state.works = false;
    b.at.length = 0;
    await b.scheduler.advance(FRESH_POLL_MS);
    const [failed] = b.at;
    await b.scheduler.advance(FRESH_RETRY_MS);
    expect(b.at).toEqual([failed, failed + FRESH_RETRY_MS]);
  });

  it("asks at once when the window shows during a long wait", async () => {
    const b = failing();
    b.watch.watchDir("/a", "", noop);
    await b.scheduler.advance(70_000); // the wait is now 80 s
    b.visibility.set(false);
    b.at.length = 0;
    b.visibility.set(true);
    expect(b.at).toEqual([70_000]);
  });

  it("keeps counting when the root is registered again", async () => {
    const b = failing();
    const stop = b.watch.watchDir("/a", "", noop);
    await b.scheduler.advance(0);
    stop();
    b.watch.watchDir("/a", "", noop);
    await b.scheduler.advance(0);
    b.at.length = 0;
    await b.scheduler.advance(19_999);
    expect(b.at).toEqual([]);
    await b.scheduler.advance(1);
    expect(b.at).toEqual([20_000]);
  });
});

describe("folders", () => {
  it("keeps the answered stamp and says so, the first answer too", async () => {
    const b = bed();
    const changed = vi.fn();
    b.queue.push(answer({ dirs: [{ path: "lib", stamp: "h1", gone: false }] }));
    b.watch.watchDir("/a", "lib", changed);
    await b.tick();
    expect(changed).toHaveBeenCalledTimes(1);
    expect(b.last().dirs).toEqual([{ path: "lib", stamp: "h1" }]);
    await b.tick();
    expect(changed).toHaveBeenCalledTimes(1);
  });

  it("says nothing of a folder that is gone, and calls when it is back", async () => {
    const b = bed();
    const changed = vi.fn();
    b.queue.push(answer({ dirs: [{ path: "lib", stamp: "h1", gone: false }] }), answer({ dirs: [{ path: "lib", stamp: "", gone: true }] }));
    b.watch.watchDir("/a", "lib", changed);
    await b.tick();
    expect(changed).toHaveBeenCalledTimes(1);
    b.queue.push(answer({ dirs: [{ path: "lib", stamp: "h1", gone: false }] }));
    await b.tick();
    expect(b.last().dirs).toEqual([{ path: "lib", stamp: "" }]);
    expect(changed).toHaveBeenCalledTimes(2);
  });

  it("asks without a stamp when a folder is registered again, so the new one hears", async () => {
    const b = bed();
    b.queue.push(answer({ dirs: [{ path: "lib", stamp: "h1", gone: false }] }));
    b.watch.watchDir("/a", "lib", noop);
    await b.tick();
    b.watch.watchDir("/a", "lib", noop);
    await b.tick();
    expect(b.last().dirs).toEqual([{ path: "lib", stamp: "" }]);
  });
});

// A registered file whose held version the test moves, and what it hears.
function heldFile(held: string) {
  const b = bed();
  const state = { held };
  const heard: string[] = [];
  const stop = b.watch.watchFile("/a", "x", () => state.held, (what) => heard.push(what));
  // One answer to the next call, a tick away.
  const say = async (...files: FreshFileChange[]) => {
    b.queue.push(answer({ files }));
    await b.tick();
  };
  return { ...b, state, heard, stop, say };
}

describe("files", () => {
  it("sends the version the tab holds, and the second call the first answer's stamp", async () => {
    const b = heldFile("v1");
    expect(b.last().files).toEqual([{ path: "x", version: "v1", stamp: "" }]);
    await b.say(file("x", "5:10", "v1"));
    await b.tick();
    expect(b.last().files).toEqual([{ path: "x", version: "v1", stamp: "5:10" }]);
    expect(b.heard).toEqual([]);
  });

  it("says changed at each tick until the tab holds the new version", async () => {
    const b = heldFile("v1");
    await b.say(file("x", "5:10", "v1"));
    await b.say(file("x", "6:10", "v2"));
    expect(b.heard).toEqual(["changed"]);
    await b.say(file("x", "6:10", "v2"));
    expect(b.last().files).toEqual([{ path: "x", version: "v1", stamp: "5:10" }]);
    expect(b.heard).toEqual(["changed", "changed"]);
    b.state.held = "v2";
    await b.say(file("x", "6:10", "v2"));
    await b.tick();
    expect(b.heard).toEqual(["changed", "changed"]);
    expect(b.last().files).toEqual([{ path: "x", version: "v2", stamp: "6:10" }]);
  });

  it("says gone once, after two answers in a row", async () => {
    const b = heldFile("v1");
    await b.say(file("x", "5:10", "v1"));
    await b.say(gone("x"));
    expect(b.heard).toEqual([]);
    expect(b.last().files).toEqual([{ path: "x", version: "v1", stamp: "5:10" }]);
    await b.say(gone("x"));
    expect(b.last().files).toEqual([{ path: "x", version: "v1", stamp: "" }]);
    expect(b.heard).toEqual(["gone"]);
    await b.say(gone("x"));
    expect(b.heard).toEqual(["gone"]);
  });

  it("says nothing of a file that was replaced between two calls", async () => {
    const b = heldFile("v1");
    await b.say(file("x", "5:10", "v1"));
    await b.say(gone("x"));
    await b.say(file("x", "5:10", "v1"));
    // Without the old stamp: a file moved back with the same time and size is told.
    expect(b.last().files).toEqual([{ path: "x", version: "v1", stamp: "" }]);
    await b.say(gone("x"));
    expect(b.heard).toEqual([]);
  });

  it("says changed when a file it said gone comes back, even as it was", async () => {
    const b = heldFile("v1");
    await b.say(gone("x"));
    await b.say(gone("x"));
    await b.say(file("x", "5:10", "v1"));
    expect(b.heard).toEqual(["gone", "changed"]);
    await b.say(gone("x"));
    await b.say(gone("x"));
    expect(b.heard).toEqual(["gone", "changed", "gone"]);
  });

  it("goes by the stamp when the tab holds no version, without its ~", async () => {
    const b = heldFile("");
    await b.say(file("x", "5:10", ""));
    await b.say(file("x", "5:10~", ""));
    await b.say(file("x", "5:10", ""));
    expect(b.heard).toEqual([]);
    expect(b.last().files).toEqual([{ path: "x", version: "", stamp: "5:10~" }]);
    await b.say(file("x", "6:10", ""));
    expect(b.heard).toEqual(["changed"]);
    await b.say(file("x", "6:10", ""));
    expect(b.heard).toEqual(["changed"]);
  });

  it("says changed for a young first stamp when the tab holds no version: it may have changed since the tab loaded it", async () => {
    const b = heldFile("");
    await b.say(file("x", "5:10~", ""));
    await b.say(file("x", "5:10", ""));
    expect(b.heard).toEqual(["changed"]);
  });

  it("says changed once when a file grows past what a read returns", async () => {
    const b = heldFile("v1");
    await b.say(file("x", "5:10", "v1"));
    await b.say(file("x", "6:2000000", ""));
    b.state.held = ""; // the tab read it again, and shows it cut
    await b.say(file("x", "6:2000000", ""));
    expect(b.heard).toEqual(["changed"]);
  });

  it("tells a second watcher of a path, whose version is older", async () => {
    const b = heldFile("v2");
    await b.say(file("x", "6:10", "v2"));
    const late = vi.fn();
    b.watch.watchFile("/a", "x", () => "v1", late);
    await b.say(file("x", "6:10", "v2"));
    expect(b.last().files).toEqual([{ path: "x", version: "v2", stamp: "" }]);
    expect(late).toHaveBeenCalledWith("changed");
    expect(b.heard).toEqual([]);
  });

  it("calls nothing for an answer that arrives after unregistering", async () => {
    const b = bed();
    let release = (_: FreshResult) => {};
    b.queue.push(new Promise((ok) => (release = ok)));
    const heard = vi.fn();
    const changed = vi.fn();
    const stopFile = b.watch.watchFile("/a", "x", () => "v1", heard);
    b.watch.watchDir("/a", "lib", changed);
    await b.tick();
    stopFile();
    b.watch.watchDir("/a", "keep", noop);
    release(answer({ files: [file("x", "6:10", "v2")], dirs: [{ path: "lib", stamp: "h", gone: false }] }));
    await b.scheduler.advance(0);
    expect(heard).not.toHaveBeenCalled();
  });
});

describe("a watcher that throws", () => {
  const broken = () => {
    throw new Error("boom");
  };

  it.each([
    { what: "held()", held: broken, on: noop },
    { what: "its callback", held: () => "v1", on: broken },
  ])("in $what, does not take the other items with it, nor the next polls", async ({ held, on }) => {
    const log = vi.spyOn(console, "error").mockImplementation(noop);
    const b = bed();
    const heard = vi.fn();
    const changed = vi.fn();
    b.watch.watchFile("/a", "bad", held, on);
    b.watch.watchFile("/a", "good", () => "v1", heard);
    b.watch.watchDir("/a", "lib", broken);
    b.watch.watchDir("/a", "src", changed);
    b.watch.watchDir("/b", "", noop);
    await b.scheduler.advance(0);
    b.queue.push(
      answer({ files: [file("bad", "6:1", "v2"), file("good", "6:1", "v2")], dirs: [{ path: "lib", stamp: "h", gone: false }, { path: "src", stamp: "h", gone: false }], filesSeen: 2, dirsSeen: 2 }),
    );
    await b.tick();
    expect(heard).toHaveBeenCalledWith("changed");
    expect(changed).toHaveBeenCalledTimes(1);
    const before = b.calls.length;
    await b.tick(2);
    expect(b.calls.length).toBe(before + 4); // two roots, two ticks
    expect(log).toHaveBeenCalled();
    log.mockRestore();
  });
});

describe("files that use up every call", () => {
  it("leaves them out of the next call when no folder was looked at, once", async () => {
    const b = bed();
    b.watch.watchFile("/a", "x", () => "v", noop);
    b.watch.watchDir("/a", "lib", noop);
    await b.scheduler.advance(0);
    const starved = () => answer({ truncated: true, filesSeen: 1, dirsSeen: 0 });
    b.queue.push(starved(), starved());
    await b.tick();
    await b.tick();
    expect(paths(b.last().files)).toEqual([]);
    expect(paths(b.last().dirs)).toEqual(["lib"]);
    // Still no folder looked at: the files get their turn again all the same.
    await b.tick();
    expect(paths(b.last().files)).toEqual(["x"]);
  });
});
