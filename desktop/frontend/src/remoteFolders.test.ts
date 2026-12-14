import { describe, expect, it, vi } from "vitest";

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Servers: { Folders: vi.fn() } }));

import { createRemoteFolders } from "./remoteFolders";
import type { RemoteFolder } from "./hosts";

describe("createRemoteFolders", () => {
  it("starts empty, then holds what a reload reads and tells its listeners", async () => {
    const store = createRemoteFolders(async () => [{ server: "ab12cd34", path: "/srv/app" }]);
    expect(store.get()).toEqual([]);
    const heard = vi.fn();
    store.subscribe(heard);
    await store.reload();
    expect(store.get()).toEqual([{ server: "ab12cd34", path: "/srv/app" }]);
    expect(heard).toHaveBeenCalledTimes(1);
  });

  it("reads null as no folders", async () => {
    const store = createRemoteFolders(async () => null);
    await store.reload();
    expect(store.get()).toEqual([]);
  });

  it("keeps the last list when a read fails", async () => {
    let fail = false;
    const store = createRemoteFolders(async () => {
      if (fail) throw new Error("gone");
      return [{ server: "ab12cd34", path: "/srv/app" }];
    });
    await store.reload();
    fail = true;
    await expect(store.reload()).rejects.toThrow("gone");
    expect(store.get()).toHaveLength(1);
  });

  it("drops a read that answers after a later one", async () => {
    const answers: ((v: RemoteFolder[]) => void)[] = [];
    const store = createRemoteFolders(() => new Promise((r) => answers.push(r)));
    const first = store.reload();
    const second = store.reload();
    answers[1]([{ server: "b", path: "/new" }]);
    await second;
    answers[0]([{ server: "a", path: "/old" }]);
    await first;
    expect(store.get()).toEqual([{ server: "b", path: "/new" }]);
  });

  it("stops telling a listener that unsubscribed", async () => {
    const store = createRemoteFolders(async () => []);
    const heard = vi.fn();
    const off = store.subscribe(heard);
    off();
    await store.reload();
    expect(heard).not.toHaveBeenCalled();
  });
});
