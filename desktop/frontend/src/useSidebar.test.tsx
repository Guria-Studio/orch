// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Workspace } from "./api";
import { LAST_KNOWN_KEY, readLastKnown } from "./lastKnown";
import type { SidebarInput, SidebarModel } from "./sidebarModel";
import { emptyOverviews } from "./sidebarSnapshot";
import { useSidebar } from "./useSidebar";

type In = Omit<SidebarInput, "now">;

const base = (workspaces: Workspace[]): In => ({
  workspaces,
  overviews: emptyOverviews(),
  conversations: [],
  servers: { servers: [] },
  hits: null,
  expanded: new Set(),
  dismissed: {},
  localLabel: "This Mac",
});

const ws = (root: string): Workspace => ({ root, name: root.split("/").pop() ?? root, project: null });
const saved = (root: string): SidebarModel => ({
  groups: [
    {
      host: "local",
      label: "This Mac",
      stale: false,
      projects: [
        {
          root,
          name: "saved",
          host: "local",
          orch: false,
          warning: null,
          avatar: { initials: "S", hue: 1 },
          checkout: { key: `checkout:${root}`, kind: "checkout", root, projectRoot: root, branch: "main", repo: true, agents: [], prs: [], lastAt: "", idle: false },
          worktrees: [],
          hidden: [],
          showHint: false,
          conversations: [],
          prState: "ok",
        },
      ],
    },
  ],
});

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-01-01T00:00:00Z"));
  localStorage.clear();
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("useSidebar", () => {
  it("relaunch: shows the saved rows first, then the fresh model once workspaces load", () => {
    localStorage.setItem(LAST_KNOWN_KEY, JSON.stringify({ savedAt: "2026-01-01T00:00:00.000Z", model: saved("/old") }));
    const { result, rerender } = renderHook((p: In) => useSidebar(p), { initialProps: base([]) });
    expect(result.current.fromLastKnown).toBe(true);
    expect(result.current.model.groups[0].projects[0].root).toBe("/old");
    rerender(base([ws("/Users/me/new")]));
    expect(result.current.fromLastKnown).toBe(false);
    expect(result.current.model.groups[0].projects.map((p) => p.root)).toEqual(["/Users/me/new"]);
  });

  it("does not save while still showing the last-known model", () => {
    const raw = JSON.stringify({ savedAt: "2026-01-01T00:00:00.000Z", model: saved("/old") });
    localStorage.setItem(LAST_KNOWN_KEY, raw);
    renderHook((p: In) => useSidebar(p), { initialProps: base([]) });
    expect(localStorage.getItem(LAST_KNOWN_KEY)).toBe(raw);
  });

  it("starts from an empty model when the saved value is corrupt", () => {
    localStorage.setItem(LAST_KNOWN_KEY, "{");
    const { result } = renderHook((p: In) => useSidebar(p), { initialProps: base([]) });
    expect(result.current.fromLastKnown).toBe(false);
    expect(result.current.model.groups).toEqual([]);
  });

  it("saves the first fresh build at once, then at most every 10 s", () => {
    const { rerender } = renderHook((p: In) => useSidebar(p), { initialProps: base([]) });
    expect(localStorage.getItem(LAST_KNOWN_KEY)).toBeNull(); // nothing loaded: nothing to save
    const setItem = vi.spyOn(Storage.prototype, "setItem");
    rerender(base([ws("/a")]));
    expect(setItem).toHaveBeenCalledTimes(1);
    act(() => void vi.advanceTimersByTime(3000));
    rerender(base([ws("/a"), ws("/b")]));
    expect(setItem).toHaveBeenCalledTimes(1);
    act(() => void vi.advanceTimersByTime(10_000));
    rerender(base([ws("/a"), ws("/b"), ws("/c")]));
    expect(setItem).toHaveBeenCalledTimes(2);
    const got = readLastKnown(localStorage);
    expect(got?.model.groups[0].projects).toHaveLength(3);
    setItem.mockRestore();
  });
});
