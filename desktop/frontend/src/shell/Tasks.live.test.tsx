// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
import { setLanguage } from "../i18n";

// What the Tasks view says of how current and how alive what it shows is: a
// last-known copy, a run that waits, a card that runs.
const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn() },
  servers: { List: vi.fn() },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers }));

import { Tasks } from "./Tasks";

const root = "/Users/me/app";
const task = (id: string, status: Task["status"], more: Partial<Task> = {}): Task => ({
  id, phase: 1, title: `Title of ${id}`, description: "", model: "", status, dependencies: [], files: [], last_updated: "", ...more,
});
const project = (tasks: Task[], more: Partial<ProjectTasks> = {}): ProjectTasks => ({
  project_id: "app", project_name: "app", root, available: true, in_progress: tasks.filter((x) => x.status === "in-progress").length, blocked: 0, done: 0, tasks, ...more,
});

async function mount(p: ProjectTasks, view: "List" | "Kanban" = "Kanban") {
  const at = (p: ProjectTasks) => <Tasks workspace={{ root, name: "app", project: p }} selected="" onSelect={() => {}} onInit={() => {}} />;
  const r = render(at(p));
  await act(() => vi.dynamicImportSettled()); // the run panel
  const tab = { en: view, es: view, pt: view }.en;
  fireEvent.click(screen.getByRole("button", { name: tab }));
  return { again: (p: ProjectTasks) => r.rerender(at(p)) };
}

beforeEach(() => {
  h.servers.List.mockResolvedValue([]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  vi.stubGlobal("fetch", async () => new Response("{}", { status: 404 }));
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  setLanguage("en");
  localStorage.clear();
});

const ago = (ms: number) => new Date(Date.now() - ms).toISOString();

describe("a last-known copy", () => {
  it("says how old it is, and stops once a read succeeds", async () => {
    const v = await mount(project([task("T1", "todo")], { staleSince: ago(3 * 60_000) }));
    expect(screen.getByText("Not up to date: last read 3m ago")).toBeTruthy();
    v.again(project([task("T1", "todo")]));
    expect(screen.queryByText(/Not up to date/)).toBeNull();
  });

  it.each([
    ["es", "Sin actualizar: última lectura hace menos de un minuto"],
    ["pt", "Desatualizado: última leitura há menos de um minuto"],
  ] as const)("says it in %s", async (lang, line) => {
    await mount(project([task("T1", "todo")], { staleSince: ago(10_000) }));
    act(() => setLanguage(lang));
    expect(screen.getByText(line)).toBeTruthy();
  });

  it("does not call an unread project empty", async () => {
    await mount(project([], { staleSince: "" }));
    expect(screen.getByText("The tasks could not be read yet.")).toBeTruthy();
    expect(screen.queryByText("No tasks yet")).toBeNull();
  });
});
