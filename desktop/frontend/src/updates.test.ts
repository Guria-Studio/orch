import { describe, expect, it, vi } from "vitest";
import type { UpdateStatus } from "./models";
import { createUpdateStore, updateNotice } from "./updates";

const newer = { current: "v0.30.0", latest: "v0.31.0", url: "https://github.com/Guria-Studio/orch/releases/tag/v0.31.0" };

describe("updateNotice", () => {
  it("shows a newer app with its release page", () => {
    expect(updateNotice(newer, null)).toEqual({ latest: "v0.31.0", url: newer.url });
  });

  it("shows nothing when up to date, off, or not answered", () => {
    expect(updateNotice({ current: "v0.31.0" }, null)).toBeNull();
    expect(updateNotice({ current: "dev", off: "dev" }, null)).toBeNull();
    expect(updateNotice({ ...newer, off: "setting" }, null)).toBeNull();
    expect(updateNotice(null, null)).toBeNull();
  });

  it("stays hidden for a dismissed version, and comes back for the next one", () => {
    expect(updateNotice(newer, "v0.31.0")).toBeNull();
    expect(updateNotice({ ...newer, latest: "v0.32.0" }, "v0.31.0")).not.toBeNull();
  });

  it("never opens a page outside github.com", () => {
    expect(updateNotice({ ...newer, url: "https://evil.example/orch.dmg" }, null)).toBeNull();
    expect(updateNotice({ ...newer, url: "http://github.com/x" }, null)).toBeNull();
  });
});

function fake(first: Partial<UpdateStatus> = {}) {
  let hear: (s: UpdateStatus) => void = () => {};
  const off = vi.fn();
  const listen = vi.fn((fn: (s: UpdateStatus) => void) => ((hear = fn), off));
  const api = {
    Status: vi.fn(async () => ({ current: "v0.30.0", phase: "idle", ...first }) as UpdateStatus),
    CheckNow: vi.fn(async () => ({ current: "v0.30.0", phase: "idle" }) as UpdateStatus),
    Download: vi.fn(async () => {}),
    Cancel: vi.fn(async () => {}),
    RestartNow: vi.fn(async () => {}),
    InstallAtQuit: vi.fn(async (_: boolean) => {}),
  };
  const fail = vi.fn();
  const store = createUpdateStore({ api, listen, fail });
  const send = (s: Partial<UpdateStatus>) => hear({ current: "v0.30.0", phase: "idle", ...s } as UpdateStatus);
  return { store, api, listen, off, send, fail };
}

describe("the update store", () => {
  it("listens once for any number of readers, and stops with the last", async () => {
    const h = fake();
    const a = h.store.subscribe(() => {});
    const b = h.store.subscribe(() => {});
    await vi.waitFor(() => expect(h.store.snapshot().status?.phase).toBe("idle"));
    expect(h.listen).toHaveBeenCalledTimes(1);
    expect(h.api.Status).toHaveBeenCalledTimes(1);
    a();
    expect(h.off).not.toHaveBeenCalled();
    b();
    expect(h.off).toHaveBeenCalledTimes(1);
    expect(h.store.snapshot().status).toBeNull();
  });

  it("keeps the event's answer over an older one still on its way", async () => {
    const h = fake();
    h.store.subscribe(() => {});
    h.send({ phase: "ready", version: "v0.31.0" });
    await Promise.resolve();
    await Promise.resolve();
    expect(h.store.snapshot().status?.phase).toBe("ready");
  });

  it("asks before restarting once a download the person pressed for is ready", async () => {
    const h = fake();
    h.store.subscribe(() => {});
    await h.store.install();
    expect(h.api.Download).toHaveBeenCalled();
    h.send({ phase: "downloading", version: "v0.31.0", percent: 40 });
    expect(h.store.snapshot().confirm).toBe(false);
    h.send({ phase: "ready", version: "v0.31.0" });
    expect(h.store.snapshot().confirm).toBe(true);
    expect(h.api.RestartNow).not.toHaveBeenCalled();
  });

  it("does not ask for a download that came by itself, or after Cancel or a failure", async () => {
    const h = fake();
    h.store.subscribe(() => {});
    h.send({ phase: "ready", version: "v0.31.0" });
    expect(h.store.snapshot().confirm).toBe(false);
    for (const end of [() => h.store.cancel(), () => h.send({ phase: "error", reason: "network" })]) {
      h.send({ phase: "idle" });
      await h.store.install();
      end();
      h.send({ phase: "ready", version: "v0.31.0" });
      expect(h.store.snapshot().confirm).toBe(false);
    }
  });

  it("closes the question when the update is gone", () => {
    const h = fake();
    h.store.subscribe(() => {});
    h.send({ phase: "ready", version: "v0.31.0" });
    h.store.ask();
    h.send({ phase: "idle" });
    expect(h.store.snapshot().confirm).toBe(false);
  });
});
