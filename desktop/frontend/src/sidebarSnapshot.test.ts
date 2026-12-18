// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { HostState, SidebarSnapshot } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import type { FolderOverview } from "./models";

const snapshot = vi.hoisted(() => vi.fn());
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Sidebar: { Snapshot: snapshot } }));

import { emptyOverviews, mergeSnapshot, SNAPSHOT_PERIOD_MS, useSidebarSnapshot } from "./sidebarSnapshot";

const folder = (root: string, branch = "main") => ({ root, checkout: { branch } }) as unknown as FolderOverview;
const branchOf = (o: FolderOverview | undefined) => (o as unknown as { checkout: { branch: string } }).checkout.branch;
const ok = (host: string): HostState => ({ host, ok: true });
const down = (host: string): HostState => ({ host, ok: false, errorCode: "remote.offline" });
const snap = (at: string, hosts: HostState[], folders: FolderOverview[]): SidebarSnapshot => ({ at, hosts, folders });

describe("mergeSnapshot", () => {
  it("mergeSnapshot replaces an ok host's entries", () => {
    const prev = mergeSnapshot(emptyOverviews(), snap("t1", [ok("local")], [folder("/a", "old")]));
    const next = mergeSnapshot(prev, snap("t2", [ok("local")], [folder("/a", "new")]));
    expect(branchOf(next.byRoot.get("/a"))).toBe("new");
    expect(next.hosts.get("local")?.ok).toBe(true);
  });

  it("drops a root an ok host no longer returns", () => {
    const prev = mergeSnapshot(emptyOverviews(), snap("t1", [ok("local")], [folder("/a"), folder("/b")]));
    const next = mergeSnapshot(prev, snap("t2", [ok("local")], [folder("/a")]));
    expect([...next.byRoot.keys()]).toEqual(["/a"]);
  });

  it("keeps a not-ok host's entries and stamps staleSince", () => {
    const prev = mergeSnapshot(emptyOverviews(), snap("t1", [ok("local"), ok("s1")], [folder("/a"), folder("remote://s1/x")]));
    const next = mergeSnapshot(prev, snap("t2", [ok("local"), down("s1")], [folder("/a")]));
    expect(next.byRoot.has("remote://s1/x")).toBe(true);
    expect(next.staleSince.get("s1")).toBe("t2");
    expect(next.staleSince.has("local")).toBe(false);
  });

  it("keeps the first staleSince across failures", () => {
    let o = mergeSnapshot(emptyOverviews(), snap("t1", [ok("s1")], [folder("remote://s1/x")]));
    o = mergeSnapshot(o, snap("t2", [down("s1")], []));
    o = mergeSnapshot(o, snap("t3", [down("s1")], []));
    expect(o.staleSince.get("s1")).toBe("t2");
  });

  it("clears staleSince when the host answers again", () => {
    let o = mergeSnapshot(emptyOverviews(), snap("t1", [ok("s1")], [folder("remote://s1/x")]));
    o = mergeSnapshot(o, snap("t2", [down("s1")], []));
    o = mergeSnapshot(o, snap("t3", [ok("s1")], [folder("remote://s1/y")]));
    expect(o.staleSince.has("s1")).toBe(false);
    expect([...o.byRoot.keys()]).toEqual(["remote://s1/y"]);
  });

  it("does not mutate prev", () => {
    const prev = mergeSnapshot(emptyOverviews(), snap("t1", [ok("s1")], [folder("remote://s1/x")]));
    const dump = () => ({ byRoot: [...prev.byRoot], hosts: [...prev.hosts], staleSince: [...prev.staleSince] });
    const before = dump();
    mergeSnapshot(prev, snap("t2", [down("s1")], []));
    mergeSnapshot(prev, snap("t2", [ok("s1")], [folder("remote://s1/z")]));
    expect(dump()).toEqual(before);
  });
});

describe("useSidebarSnapshot", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    snapshot.mockReset();
    snapshot.mockResolvedValue(snap("t", [ok("local")], []));
  });
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
  });
  const flush = () => act(async () => {});
  const focus = () =>
    act(async () => {
      window.dispatchEvent(new Event("focus"));
    });

  it("the hook reads once when enabled", async () => {
    renderHook(() => useSidebarSnapshot(["/a"], { enabled: true, connectedKey: "" }));
    await flush();
    expect(snapshot).toHaveBeenCalledTimes(1);
    expect(snapshot).toHaveBeenCalledWith(["/a"]);
  });

  it("reads again after SNAPSHOT_PERIOD_MS", async () => {
    renderHook(() => useSidebarSnapshot(["/a"], { enabled: true, connectedKey: "" }));
    await flush();
    await act(async () => {
      vi.advanceTimersByTime(SNAPSHOT_PERIOD_MS);
    });
    expect(snapshot).toHaveBeenCalledTimes(2);
  });

  it("reads nothing while disabled", async () => {
    renderHook(() => useSidebarSnapshot(["/a"], { enabled: false, connectedKey: "" }));
    await act(async () => {
      vi.advanceTimersByTime(SNAPSHOT_PERIOD_MS * 3);
    });
    await focus();
    expect(snapshot).not.toHaveBeenCalled();
  });

  it("reads on window focus", async () => {
    renderHook(() => useSidebarSnapshot(["/a"], { enabled: true, connectedKey: "" }));
    await flush();
    await focus();
    expect(snapshot).toHaveBeenCalledTimes(2);
  });

  it("reads when connectedKey changes", async () => {
    const { rerender } = renderHook(({ k }) => useSidebarSnapshot(["/a"], { enabled: true, connectedKey: k }), { initialProps: { k: "a" } });
    await flush();
    rerender({ k: "b" });
    await flush();
    expect(snapshot).toHaveBeenCalledTimes(2);
  });

  it("an older answer arriving after a newer one is ignored", async () => {
    const resolvers: Array<(s: SidebarSnapshot) => void> = [];
    snapshot.mockImplementation(() => new Promise<SidebarSnapshot>((r) => resolvers.push(r)));
    const { result } = renderHook(() => useSidebarSnapshot(["/a"], { enabled: true, connectedKey: "" }));
    await focus();
    expect(resolvers).toHaveLength(2);
    await act(async () => resolvers[1](snap("new", [ok("local")], [folder("/new")])));
    await act(async () => resolvers[0](snap("old", [ok("local")], [folder("/old")])));
    expect([...result.current.byRoot.keys()]).toEqual(["/new"]);
  });
});
