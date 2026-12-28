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
  const at = (p: ProjectTasks, selected = "") => <Tasks workspace={{ root, name: "app", project: p }} selected={selected} onSelect={() => {}} onInit={() => {}} />;
  const r = render(at(p));
  await act(() => vi.dynamicImportSettled()); // the run panel
  const tab = { en: view, es: view, pt: view }.en;
  fireEvent.click(screen.getByRole("button", { name: tab }));
  return { again: (p: ProjectTasks, selected?: string) => r.rerender(at(p, selected)) };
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
    // The narrow padding, like the header's above it, only applies inside a container.
    expect(screen.getByText("Not up to date: last read 3m ago").closest(".\\@container")).toBeTruthy();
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

const pr = "https://github.com/o/r/pull/7";
const waiting = task("T2", "done", { pr_url: pr, ci_status: "pending" });
const liveRun = () =>
  vi.stubGlobal("fetch", async (url: string) => {
    const bodies = { "/api/now": { run: { run_id: "r1", status: "live" } }, "/api/events": { events: [] }, "/api/estimate": { tasks: [], cost_usd: 0, wall_s: 0 } };
    const body = Object.entries(bodies).find(([path]) => String(url).includes(path))?.[1];
    return new Response(JSON.stringify(body ?? {}), { status: body ? 200 : 404 });
  });
const column = (status: string) => document.querySelector(`[data-column="${status}"]`) as HTMLElement;
const open = (status: string) => column(status).querySelector("button")?.getAttribute("aria-expanded") === "true";

describe("the run panel of a live run", () => {
  beforeEach(liveRun);
  const panel = () => screen.getByRole("region", { name: "Run" });

  it("says running with a task in progress, whatever waits", async () => {
    await mount(project([task("T1", "in-progress"), waiting]));
    expect(await within(panel()).findByText("Running")).toBeTruthy();
    expect(within(panel()).queryByRole("button", { name: /Waiting for checks/ })).toBeNull();
  });

  it("says it waits for checks with none in progress", async () => {
    await mount(project([waiting, task("T3", "done", { pr_url: pr, ci_status: "pending" })]));
    expect(await within(panel()).findByRole("button", { name: "Waiting for checks (2)" })).toBeTruthy();
    expect(within(panel()).queryByText("Running")).toBeNull();
  });

  it("stays plain between tasks, and with an orch that sends no CI state", async () => {
    await mount(project([task("T1", "todo"), task("T2", "done", { pr_url: pr })]));
    expect(await within(panel()).findByText("Running")).toBeTruthy();
    expect(within(panel()).queryByText(/Waiting for checks/)).toBeNull();
  });

  it("takes the person to the card, opening the column they had folded, without saving it", async () => {
    localStorage.setItem("orch.tasks.folds", JSON.stringify({ "column:done": "folded" }));
    await mount(project([task("T1", "todo"), task("T0", "done"), waiting]), "List");
    fireEvent.click(await screen.findByRole("button", { name: "Waiting for checks (1)" }));
    expect(open("done")).toBe(true);
    const card = document.querySelector('[data-task-card="T2"]') as HTMLElement;
    expect(document.activeElement).toBe(card.querySelector("button"));
    expect(card.className).toContain("ring-2");
    // Inside the card: the column scrolls, and cuts a ring drawn above its first one.
    expect(card.className).toContain("ring-inset");
    expect(JSON.parse(localStorage.getItem("orch.tasks.folds") as string)).toEqual({ "column:done": "folded" });
    fireEvent.click(column("done").querySelector("button")!);
    expect(open("done")).toBe(false);
  });

  const card = (id: string) => document.querySelector(`[data-task-card="${id}"]`) as HTMLElement;
  const button = (id: string) => card(id).querySelector("button")!;
  const ringed = (id: string) => card(id).className.includes("ring-2");
  const show = async () => fireEvent.click(await screen.findByRole("button", { name: "Waiting for checks (1)" }));

  it("gives the revealed card one solid outline", async () => {
    await mount(project([waiting]));
    expect(card("T2").className).toContain("border-dashed");
    await show();
    expect(card("T2").className).toContain("border-accent");
    expect(card("T2").className).not.toContain("border-dashed");
    expect(card("T2").className).not.toContain("border-sky-500");
  });

  it("drops the ring once a card is selected or left, keeping the column, until asked again", async () => {
    localStorage.setItem("orch.tasks.folds", JSON.stringify({ "column:done": "folded" }));
    const tasks = [task("T1", "todo"), task("T0", "done"), waiting];
    const v = await mount(project(tasks));
    const leave = [
      () => fireEvent.click(button("T2")),
      () => fireEvent.click(button("T1")),
      () => act(() => button("T0").focus()), // the keyboard moves on
      () => fireEvent.click(column("todo")),
      () => v.again(project(tasks), "T1"), // opened from outside the board
    ];
    for (const go of leave) {
      await show();
      expect(ringed("T2")).toBe(true);
      expect(document.activeElement).toBe(button("T2"));
      go();
      expect(ringed("T2")).toBe(false);
      expect(open("done")).toBe(true);
    }
  });
});

describe("the column of a card waiting for its checks", () => {
  it("says so on its folded strip", async () => {
    localStorage.setItem("orch.tasks.folds", JSON.stringify({ "column:done": "folded" }));
    await mount(project([waiting]));
    expect(open("done")).toBe(false);
    const mark = within(column("done")).getByTitle("Waiting for checks (1)");
    expect(column("done").querySelector("button")!.getAttribute("aria-describedby")).toContain(mark.id);
  });

  it("lists the waiting cards first", async () => {
    await mount(project([task("T0", "done"), waiting]));
    expect([...column("done").querySelectorAll("[data-task-card]")].map((c) => c.getAttribute("data-task-card"))).toEqual(["T2", "T0"]);
  });
});

// Told apart without colour: a running card has the pulsing dot, with its
// name; a waiting one a dashed border and its chip.
describe("a card's state at a glance", () => {
  const card = (id: string) => document.querySelector(`[data-task-card="${id}"]`) as HTMLElement;
  const classes = (el: Element) => el.className.split(/\s+/);

  it("marks the running one with a named, pulsing dot that stops with reduced motion", async () => {
    await mount(project([task("T1", "in-progress"), waiting]));
    const dot = within(card("T1")).getByRole("img", { name: "In progress" });
    expect(classes(dot.firstElementChild!)).toEqual(expect.arrayContaining(["animate-pulse", "motion-reduce:animate-none"]));
    expect(classes(card("T1"))).toContain("border-yellow-500");
    expect(within(card("T2")).queryByRole("img")).toBeNull();
    expect(classes(card("T2"))).toEqual(expect.arrayContaining(["border-dashed", "border-sky-500"]));
  });
});
