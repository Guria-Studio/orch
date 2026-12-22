// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { Workspace } from "../api";

// The run panel is a lazy chunk. Its own file: the chunk must not have loaded
// yet, and a module that loaded stays loaded. Each load says it started and
// waits for the test; the first then fails (a chunk renamed by a rebuild), and
// vitest runs a factory that threw again on the next import. One that starts
// before the test does (a static import) is not held, only counted.
const chunk = vi.hoisted(() => {
  const load = () => {
    let asked = () => {};
    let open = () => {};
    let fail = (_: Error) => {};
    const started = new Promise<void>((r) => (asked = r));
    const held = new Promise<void>((r, x) => ((open = r), (fail = x)));
    return { started, held, asked, open, fail };
  };
  return { hold: false, count: 0, loads: [load(), load()] };
});
vi.mock("./RunPanel", async (original) => {
  const load = chunk.loads[chunk.count++];
  load.asked();
  if (chunk.hold) await load.held;
  return original();
});
const h = vi.hoisted(() => ({ projects: { AttachRunOutput: vi.fn(async () => {}) }, servers: { List: vi.fn(async () => []) } }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers }));

import { Tasks } from "./Tasks";

const root = "/Users/me/app";
const workspace: Workspace = {
  root,
  name: "app",
  project: {
    project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0,
    tasks: [{ id: "T1", phase: 1, title: "Do the thing", description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "" }],
  },
};
const page = (w: Workspace) => <Tasks workspace={w} selected="" onSelect={() => {}} onInit={() => {}} confirmRun />;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("the tasks show and work without the run panel's chunk, through a failed load, and the panel then appears", async () => {
  chunk.hold = true;
  vi.spyOn(console, "error").mockImplementation(() => {}); // React logs what the boundary caught
  vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.stubGlobal("fetch", vi.fn(async () => new Response("{}", { status: 404 })));

  // A folder with no project has no run panel: nothing is loaded.
  const { rerender } = render(page({ root, name: "app", project: null, reason: "config load failed" }));
  await act(async () => {});
  expect(chunk.count).toBe(0);

  rerender(page(workspace));
  await act(() => chunk.loads[0].started);
  const region = () => screen.getByRole("region", { name: "Run" });
  expect(region().getAttribute("aria-busy")).toBe("true");
  expect(screen.getByText("Do the thing")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
  expect(screen.getByText("Do the thing").closest("[data-task-card]")).toBeTruthy();

  chunk.loads[0].fail(new Error("Failed to fetch dynamically imported module"));
  await act(() => vi.dynamicImportSettled());
  expect(screen.getByRole("alert").textContent).toContain("The run panel did not load");
  expect(screen.getByText("Do the thing")).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  await act(() => chunk.loads[1].started);
  expect(region().getAttribute("aria-busy")).toBe("true");
  chunk.loads[1].open();
  await act(() => vi.dynamicImportSettled());

  // The question an Estimate's Run asked before the chunk was in is still
  // asked, with the focus on its Start.
  expect(screen.getByRole("alertdialog")).toBeTruthy();
  expect(document.activeElement?.textContent).toBe("Start");
  expect(region().getAttribute("aria-busy")).toBeNull();
  expect(screen.getByRole("button", { name: "Start run" })).toBeTruthy();
  expect(h.projects.AttachRunOutput).toHaveBeenCalledWith(root, 0);
});
