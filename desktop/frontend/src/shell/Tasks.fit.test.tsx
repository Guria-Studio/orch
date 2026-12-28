// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
import { setLanguage } from "../i18n";
import { FOLDS_KEY } from "../viewFold";

// The Tasks view in a narrow window. jsdom has no layout: the board's width is
// told by a fake ResizeObserver, and what CSS does at a width is read off the
// classes.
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
const tasks = [task("B1", "backlog"), task("T1", "todo"), task("P1", "in-progress"), task("X1", "blocked", { comments: [{ author: "orch", kind: "block", body: "no key" }] }), task("D1", "done")];
const project: ProjectTasks = { project_id: "app", project_name: "app", root, available: true, in_progress: 1, blocked: 1, done: 1, tasks };

let width = 0;
const resizers = new Set<() => void>();
class FakeResizeObserver {
  constructor(private readonly cb: () => void) {}
  observe() {
    resizers.add(this.cb);
  }
  unobserve() {}
  disconnect() {
    resizers.delete(this.cb);
  }
}
const resize = (w: number) =>
  act(() => {
    width = w;
    resizers.forEach((f) => f());
  });

beforeEach(() => {
  width = 0;
  vi.stubGlobal("ResizeObserver", FakeResizeObserver);
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockImplementation(() => width);
  h.servers.List.mockResolvedValue([]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  resizers.clear();
  setLanguage("en");
  localStorage.clear();
});

async function mount(view: "List" | "Kanban") {
  render(<Tasks workspace={{ root, name: "app", project }} selected="" onSelect={() => {}} onInit={() => {}} onPlan={() => {}} />);
  await act(() => vi.dynamicImportSettled()); // the run panel
  fireEvent.click(screen.getByRole("button", { name: view }));
}

const folded = () =>
  [...document.querySelectorAll("[data-column]")].filter((c) => c.querySelector("button")?.getAttribute("aria-expanded") === "false").map((c) => c.getAttribute("data-column"));
const header = (status: string) => document.querySelector(`[data-column="${status}"] button`) as HTMLElement;
const saved = () => localStorage.getItem(FOLDS_KEY);
const classes = (el: Element | null) => el?.className.split(/\s+/) ?? [];

describe("the board in a narrow window", () => {
  it("folds what does not fit, saves nothing, and opens it again with room", async () => {
    width = 491;
    await mount("Kanban");
    expect(folded()).toEqual(["backlog", "todo", "done"]);
    expect(saved()).toBeNull();
    resize(1096);
    expect(folded()).toEqual([]);
    resize(291);
    expect(folded()).toEqual(["backlog", "todo", "in-progress", "done"]);
    expect(saved()).toBeNull();
  });

  it("opens the one the person asks for, folding another, and saves only that", async () => {
    width = 491;
    await mount("Kanban");
    fireEvent.click(header("done"));
    expect(folded()).toEqual(["backlog", "todo", "in-progress"]);
    expect(JSON.parse(saved() as string)).toEqual({ "column:done": "open" });
    resize(1096);
    expect(folded()).toEqual([]);
  });
});

describe("columns opened by hand with no room for them", () => {
  it("shows the one just asked for, and all of them again with room", async () => {
    const all = Object.fromEntries(["backlog", "todo", "in-progress", "blocked", "done"].map((s) => [`column:${s}`, "open"]));
    localStorage.setItem(FOLDS_KEY, JSON.stringify(all));
    width = 291;
    await mount("Kanban");
    expect(folded()).toEqual(["backlog", "todo", "in-progress", "done"]);
    fireEvent.click(header("done"));
    expect(folded()).toEqual(["backlog", "todo", "in-progress", "blocked"]);
    expect(JSON.parse(saved() as string)).toEqual(all);
    resize(1096);
    expect(folded()).toEqual([]);
  });
});

describe("the header in a narrow window", () => {
  it("keeps the view buttons' names when they are only icons", async () => {
    await mount("List");
    for (const name of ["List", "Kanban", "Phases", "Graph"]) {
      const b = screen.getByRole("button", { name });
      expect(b.getAttribute("title")).toBe(name);
      expect(classes(b)).toContain("shrink-0");
      expect(classes(b.querySelector("span"))).toContain("@max-[640px]:sr-only");
    }
    expect(classes(screen.getByRole("button", { name: "Plan" }))).toEqual(expect.arrayContaining(["shrink-0", "whitespace-nowrap"]));
  });

  it("lets the counters give way first, all of them on hover", async () => {
    await mount("List");
    const counters = screen.getByTitle(/1\/5 done/);
    expect(classes(counters)).toEqual(expect.arrayContaining(["truncate", "min-w-0", "flex-1"]));
  });

  it("never wraps the run panel's buttons", async () => {
    await mount("List");
    const log = screen.getByRole("button", { name: "View log" });
    expect(classes(log)).toEqual(expect.arrayContaining(["whitespace-nowrap"]));
    expect(classes(log.parentElement)).toContain("shrink-0");
    expect(classes(screen.getByRole("button", { name: /^(Start|Stop) / }))).toContain("whitespace-nowrap");
  });
});

describe("the run panel's title in a narrow window", () => {
  it("gives the words and where it runs away, never the time", async () => {
    h.projects.AttachRunOutput.mockResolvedValue(undefined);
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => {
        const body = String(url).includes("/api/now")
          ? { run: { run_id: "r1", started_at: "2026-12-27T23:17:00", status: "live" }, summary: { total: 5, done: 1 }, waiting_for_budget: [] }
          : String(url).includes("/api/estimate") ? { tasks: [], cost_usd: 0, wall_s: 0 } : { events: [] };
        return new Response(JSON.stringify(body), { status: 200 });
      }),
    );
    await mount("List");
    const time = await screen.findByText(/^· .*(11|23):17/);
    expect(classes(time)).toContain("shrink-0");
    expect(classes(time)).not.toContain("truncate");
    const short = time.parentElement as Element;
    expect(classes(short)).toEqual(expect.arrayContaining(["hidden", "@max-[600px]:flex"]));
    const heading = short.closest("h3") as Element;
    expect(classes(heading.firstElementChild)).toContain("@max-[600px]:hidden");
    expect(heading.textContent).toContain("started");
    expect(classes(heading.nextElementSibling)).toContain("@max-[600px]:hidden");
  });
});

describe("the list in a narrow window", () => {
  it("gives phase, model and dependencies away before the title", async () => {
    await mount("List");
    const heads = [...document.querySelectorAll("th")];
    for (const name of ["Phase", "Model", "Depends on"]) expect(classes(heads.find((x) => x.textContent === name) as Element)).toContain("@max-[760px]:hidden");
    const cells = [...(screen.getByText("Title of T1").closest("tr") as Element).children];
    expect(cells.filter((c) => classes(c).includes("@max-[760px]:hidden"))).toHaveLength(3);
  });

  it("puts why a task is blocked under its title, not beside it", async () => {
    await mount("List");
    const title = screen.getByText("Title of X1");
    const why = screen.getByText("no key");
    expect(classes(title)).toContain("truncate");
    expect(classes(title)).toContain("block");
    expect(title.parentElement).not.toBe(why.parentElement);
    expect(title.compareDocumentPosition(why) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

describe("a waiting card in a narrow window, in Portuguese", () => {
  afterEach(() => vi.unstubAllGlobals());

  it.each([
    [340, false],
    [560, true],
  ])("at %d px is marked or open, and the run panel's line stays whole", async (w, open) => {
    vi.stubGlobal("fetch", async (url: string) =>
      String(url).includes("/api/now") ? new Response(JSON.stringify({ run: { run_id: "r1", status: "live" } }), { status: 200 }) : new Response("{}", { status: 404 }),
    );
    setLanguage("pt");
    width = w;
    const waits = [task("B1", "backlog"), task("T1", "todo"), task("X1", "blocked"), task("D1", "done", { pr_url: "https://github.com/o/r/pull/7", ci_status: "pending" })];
    render(<Tasks workspace={{ root, name: "app", project: { ...project, in_progress: 0, tasks: waits } }} selected="" onSelect={() => {}} onInit={() => {}} />);
    await act(() => vi.dynamicImportSettled());
    fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
    expect(folded().includes("done")).toBe(!open);
    const line = await screen.findAllByRole("button", { name: "Aguardando CI (1)" });
    expect(classes(line[0])).not.toContain("truncate");
    expect(classes(line[0].parentElement)).not.toContain("flex");
    if (!open) expect(document.querySelector('[data-column="done"] [title="Aguardando CI (1)"]')).toBeTruthy();
  });
});
