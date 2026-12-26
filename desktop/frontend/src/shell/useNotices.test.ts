// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  setLanguage: vi.fn(),
  handlers: new Map<string, (e: { data: unknown }) => void>(),
}));
vi.mock("@wailsio/runtime", () => ({
  Events: {
    On: (name: string, fn: (e: { data: unknown }) => void) => {
      h.handlers.set(name, fn);
      return () => h.handlers.delete(name);
    },
  },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: { SetNoticeLanguage: h.setLanguage } }));

import type { ProjectRef } from "../api";
import { setLanguage } from "../i18n";
import { useNotices } from "./useNotices";

const SID = "ab12cd34";
const here = { project_id: "app" };
const there = { project_id: "app", server: SID };

const mount = (projects: ProjectRef[]) => {
  const onOpenTask = vi.fn();
  const onOpenProject = vi.fn();
  const hook = renderHook((p: { projects: ProjectRef[] }) => useNotices(p.projects, onOpenTask, onOpenProject), { initialProps: { projects } });
  return { ...hook, onOpenTask, onOpenProject };
};
const click = (server: string, project: string, task: string) => act(() => h.handlers.get("open-target")?.({ data: { server, project, task } }));

beforeEach(() => {
  h.setLanguage.mockResolvedValue(undefined);
  setLanguage("en");
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("useNotices", () => {
  it("tells the notices' language at start and when it changes", () => {
    const { rerender } = mount([]);
    expect(h.setLanguage.mock.calls).toEqual([["en"]]);
    rerender({ projects: [here] });
    expect(h.setLanguage.mock.calls).toEqual([["en"]]);
    act(() => setLanguage("pt"));
    expect(h.setLanguage.mock.calls).toEqual([["en"], ["pt"]]);
  });

  it("goes on when the language cannot be told", async () => {
    h.setLanguage.mockRejectedValue(new Error("no"));
    const { onOpenTask } = mount([here]);
    await act(async () => {}); // an unhandled rejection fails the run
    click("", "app", "T1");
    expect(onOpenTask).toHaveBeenCalledOnce();
  });

  it("opens the task, on this machine or on the server with the same project id", () => {
    const { onOpenTask, onOpenProject } = mount([there, here]);
    click("", "app", "T1");
    click(SID, "app", "T2");
    expect(onOpenTask.mock.calls).toEqual([["/p/app", "T1"], [`/r/${SID}/p/app`, "T2"]]);
    expect(onOpenProject).not.toHaveBeenCalled();
  });

  it("opens the project's tasks when there is no task", () => {
    const { onOpenTask, onOpenProject } = mount([here, there]);
    click(SID, "app", "");
    expect(onOpenProject.mock.calls).toEqual([[`/r/${SID}/p/app`]]);
    expect(onOpenTask).not.toHaveBeenCalled();
  });

  it("opens nothing for a project that is not in the window, and looks at the projects it has now", () => {
    const { rerender, onOpenTask, onOpenProject } = mount([here]);
    click("", "gone", "T1");
    click(SID, "app", "T1");
    click(SID, "app", "");
    expect(onOpenTask).not.toHaveBeenCalled();
    expect(onOpenProject).not.toHaveBeenCalled();
    rerender({ projects: [there] });
    click("", "app", "T1");
    expect(onOpenTask).not.toHaveBeenCalled();
    click(SID, "app", "T1");
    expect(onOpenTask).toHaveBeenCalledOnce();
  });

  it("stops listening when it unmounts", () => {
    const { unmount } = mount([here]);
    expect(h.handlers.has("open-target")).toBe(true);
    unmount();
    expect(h.handlers.has("open-target")).toBe(false);
  });
});
