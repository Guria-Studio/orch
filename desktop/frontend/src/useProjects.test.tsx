// @vitest-environment jsdom
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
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

// A window coming back to the front does not wait for the next poll; a hidden
// one does not poll.
describe("useProjects, the window", () => {
  let visibility: DocumentVisibilityState;
  let asked: number;
  beforeEach(() => {
    visibility = "visible";
    asked = 0;
    vi.useFakeTimers();
    vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visibility);
    vi.stubGlobal("fetch", async () => (asked++, new Response(JSON.stringify({ projects: [], unavailable: [] }))));
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });
  const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

  it("reads nothing while hidden, and at once when it shows again", async () => {
    renderHook(() => useProjects());
    await pass(0);
    expect(asked).toBe(1);
    visibility = "hidden";
    await pass(60_000);
    expect(asked).toBe(1);
    visibility = "visible";
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event("focus")); // both fire: one read
    await pass(0);
    expect(asked).toBe(2);
  });

  it("reads once when the window takes the focus", async () => {
    renderHook(() => useProjects());
    await pass(3000);
    window.dispatchEvent(new Event("focus"));
    await pass(0);
    expect(asked).toBe(2);
  });
});
