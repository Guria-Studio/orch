// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { useProjects } from "./api";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// A folder is added while a poll is on its way: the poll's answer, from before
// the folder, lands last and must not take the folder away (#980).
it("drops a load answered after a later one", async () => {
  const answers: ((roots: string[]) => void)[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(() => new Promise((resolve) => answers.push((roots) => resolve(new Response(JSON.stringify({ projects: [], unavailable: roots.map((root) => ({ root, reason: "r" })) })))))),
  );
  const { result } = renderHook(() => useProjects());
  void result.current.refresh();
  expect(answers).toHaveLength(2);
  await act(async () => answers[1](["/w/a", "/w/new"]));
  await act(async () => answers[0](["/w/a"]));
  expect(result.current.unavailable.map((u) => u.root)).toEqual(["/w/a", "/w/new"]);
});
