// @vitest-environment jsdom
import { cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { HostState } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import type { Workspace } from "./api";
import { LAST_KNOWN_KEY } from "./lastKnown";
import type { FolderOverview } from "./models";
import type { ServerInfo } from "./servers";
import type { SidebarInput } from "./sidebarModel";
import { emptyOverviews } from "./sidebarSnapshot";
import { useSidebar } from "./useSidebar";

type In = Omit<SidebarInput, "now">;

const LOCAL = "/Users/me/app";
const REMOTE = "remote://devbox/srv/app";
const srv = (state: string): ServerInfo => ({ id: "devbox", name: "devbox", target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });
const ws = (root: string): Workspace => ({ root, name: "app", project: null });

const overview = (root: string): FolderOverview =>
  ({
    root,
    checkout: { branch: "develop", repo: true, worktree: false },
    headAt: "2026-01-01T00:00:00Z",
    orch: true,
    worktrees: [{ taskId: "T7", root: `${root}/.orch/worktrees/T7`, branch: "orch/T7", legacy: false, headAt: "2026-01-01T00:00:00Z" }],
    prs: { state: "ok", open: [{ number: 7, url: "https://x/pull/7", title: "T7", branch: "orch/T7" }] },
  }) as unknown as FolderOverview;

function input(state: string, ok: boolean, staleSince?: string): In {
  const hosts = new Map<string, HostState>([["devbox", { host: "devbox", ok } as HostState]]);
  return {
    workspaces: [ws(LOCAL), ws(REMOTE)],
    overviews: { ...emptyOverviews(), hosts, byRoot: new Map([[LOCAL, overview(LOCAL)], [REMOTE, overview(REMOTE)]]), staleSince: new Map(staleSince ? [["devbox", staleSince]] : []) },
    conversations: [],
    servers: { servers: [srv(state)] },
    hits: null,
    expanded: new Set(),
    dismissed: {},
    localLabel: "This Mac",
  };
}

const fields = (r: { branch: string; agents: unknown[]; prs: unknown[]; lastAt: string; idle: boolean }) => ({ branch: r.branch, agents: r.agents, prs: r.prs, lastAt: r.lastAt, idle: r.idle });
const devbox = (m: { groups: { host: string }[] }) => m.groups.find((g) => g.host === "devbox") as unknown as { stale: boolean; since?: string; projects: { worktrees: Parameters<typeof fields>[0][] }[] };

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-01-02T00:00:00Z"));
  localStorage.clear();
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("useSidebar, stale hosts", () => {
  it("a server's worktree row carries the same fields as the local one", () => {
    const { result } = renderHook((p: In) => useSidebar(p), { initialProps: input("connected", true) });
    const local = result.current.model.groups.find((g) => g.host === "local")?.projects[0].worktrees[0];
    const remote = devbox(result.current.model).projects[0].worktrees[0];
    expect(local).toBeDefined();
    expect(fields(remote)).toEqual(fields(local as never));
  });

  it("disconnecting the server keeps its rows, stale", () => {
    const { result, rerender } = renderHook((p: In) => useSidebar(p), { initialProps: input("connected", true) });
    const before = devbox(result.current.model).projects[0].worktrees.map(fields);
    expect(devbox(result.current.model).stale).toBe(false);
    rerender(input("offline", false, "2026-01-01T23:00:00Z"));
    const g = devbox(result.current.model);
    expect(g.stale).toBe(true);
    expect(g.since).toBe("2026-01-01T23:00:00Z");
    expect(g.projects[0].worktrees.map(fields)).toEqual(before);
    rerender(input("connected", true));
    expect(devbox(result.current.model).stale).toBe(false);
  });

  it("a fresh hook with a saved model and the server offline renders the saved rows, stale, at once", () => {
    const first = renderHook((p: In) => useSidebar(p), { initialProps: input("connected", true) });
    const saved = devbox(first.result.current.model).projects[0].worktrees.map(fields);
    expect(localStorage.getItem(LAST_KNOWN_KEY)).not.toBeNull();
    first.unmount();

    const { result } = renderHook((p: In) => useSidebar(p), { initialProps: { ...input("offline", false), workspaces: [] } });
    expect(result.current.fromLastKnown).toBe(true);
    const g = devbox(result.current.model);
    expect(g.stale).toBe(true);
    expect(g.projects[0].worktrees.map(fields)).toEqual(saved);
  });

  // A snapshot over its 5 s brought back the rows an earlier run of the app
  // saved: an agent long finished showed as working.
  it("a server that is late keeps this session's rows, not the ones saved before", () => {
    const task = (status: string) => ({ id: "T7", title: "t", model: "claude/x", status, phase: 1, description: "", dependencies: [], files: [], last_updated: "2026-01-01T00:00:00Z" });
    const withTask = (status: string, ok: boolean): In => {
      const project = { project_id: "app", project_name: "app", root: REMOTE, server: "devbox", available: true, in_progress: status === "in-progress" ? 1 : 0, blocked: 0, done: 0, tasks: [task(status)] };
      return { ...input("connected", ok), workspaces: [ws(LOCAL), { ...ws(REMOTE), project } as Workspace] };
    };
    const working = (m: unknown) => JSON.stringify((m as { groups: { host: string }[] }).groups.find((g) => g.host === "devbox")).includes('"working":true');

    const before = renderHook((p: In) => useSidebar(p), { initialProps: withTask("in-progress", true) });
    expect(working(before.result.current.model)).toBe(true);
    before.unmount();

    const { result, rerender } = renderHook((p: In) => useSidebar(p), { initialProps: withTask("done", true) });
    expect(working(result.current.model)).toBe(false);
    vi.setSystemTime(new Date("2026-01-02T00:05:00Z"));
    rerender(withTask("done", false));
    expect(devbox(result.current.model).stale).toBe(true);
    expect(working(result.current.model)).toBe(false);
    expect(devbox(result.current.model).since).toBe("2026-01-02T00:00:00.000Z");
  });
});
