// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
import { setLanguage } from "../i18n";

// The judge's mark on a card (F32.2.T4): only for a concern, beside what the
// card already says, with its reason on hover and focus.
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Projects: { AttachRunOutput: () => Promise.resolve() },
  Servers: { List: () => Promise.resolve([]) },
  Files: {},
  Judge: {},
}));

import { Tasks } from "./Tasks";

const root = "/Users/me/app";
const task = (id: string, more: Partial<Task> = {}): Task => ({
  id, phase: 1, title: `Title of ${id}`, description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "", ...more,
});
const project = (tasks: Task[]): ProjectTasks => ({ project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0, tasks });

const configured = { destination: "openrouter", model: "m", url: "u", on: true, approved: true, key_set: true };
let status: unknown;
let code: number;
const fetchFake = vi.fn((url: string) =>
  url.endsWith("/api/judge") && code !== 0
    ? Promise.resolve({ ok: code < 300, status: code, json: () => Promise.resolve(status) })
    : Promise.reject(new Error("offline")),
);

beforeEach(() => {
  code = 200;
  status = { configured, tasks: { F1: { concern: true, attempt: 1, reasons: ["Saves the name", "Was a <b>test</b> weakened?"] } } };
  vi.stubGlobal("fetch", fetchFake);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  setLanguage("en");
  localStorage.clear();
});

const settle = () => act(() => vi.dynamicImportSettled());
const onSelect = vi.fn();
async function mount(tasks = [task("F1"), task("F2")]) {
  render(<Tasks workspace={{ root, name: "app", project: project(tasks) }} selected="" onSelect={onSelect} onInit={() => {}} />);
  await settle();
  fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
  await settle();
  await settle();
}
const card = (id: string) => screen.getByText(`Title of ${id}`).closest("[data-task-card]") as HTMLElement;
const mark = (id: string) => within(card(id)).queryByRole("button", { name: /Judge: look|Juez: revisar|Juiz: revisar/ });

describe("the judge's mark on a card", () => {
  it("shows for a concern, with the reason on hover and focus, and opens the task", async () => {
    await mount();
    const chip = await vi.waitFor(() => mark("F1")!);
    const reason = document.getElementById(chip.getAttribute("aria-describedby")!)!;
    expect(reason.textContent).toBe("Only an opinion, it does not block. Look at: Saves the name · Was a <b>test</b> weakened?");
    expect(reason.querySelector("b")).toBeNull();
    expect(reason.className).toMatch(/group-hover:block/);
    expect(reason.className).toMatch(/group-focus-within:block/);
    expect(mark("F2")).toBeNull();
    // A column can be 160px: the chip is cut and the reason breaks anywhere.
    expect(chip.className).toMatch(/max-w-full/);
    expect(reason.className).toMatch(/wrap-anywhere/);
    fireEvent.click(chip);
    expect(onSelect).toHaveBeenCalledWith("F1");
  });

  it("says where to read it when no reason is given", async () => {
    status = { configured, tasks: { F1: { concern: true, attempt: 1 } } };
    await mount();
    expect(await screen.findByText("Only an opinion, it does not block. Open the task to read it.")).toBeTruthy();
  });

  it("leaves the block reason where it was", async () => {
    await mount([task("F1", { status: "blocked", comments: [{ author: "orch", body: "tests failed", at: "" }] })]);
    await vi.waitFor(() => expect(mark("F1")).toBeTruthy());
    expect(within(card("F1")).getByText(/tests failed/)).toBeTruthy();
    expect(within(card("F1")).getByRole("button", { name: "Unblock" })).toBeTruthy();
  });

  it.each([
    ["no concern", 200, { configured, tasks: { F1: { concern: false, attempt: 1 } } }],
    ["no opinion", 200, { configured, tasks: {} }],
    ["off", 200, { configured: { ...configured, on: false }, tasks: { F1: { concern: true, attempt: 1 } } }],
    ["an older server", 404, {}],
    ["a failed read", 500, {}],
    ["no network", 0, {}],
  ])("shows nothing for %s", async (_, c, body) => {
    code = c;
    status = body;
    await mount();
    expect(mark("F1")).toBeNull();
    expect(card("F1").textContent).toBe("F1Title of F1");
  });

  it("signs a folded column that holds a mark, without widening it", async () => {
    localStorage.setItem("orch.tasks.folds", JSON.stringify({ "column:todo": "folded" }));
    render(<Tasks workspace={{ root, name: "app", project: project([task("F1"), task("F2")]) }} selected="" onSelect={onSelect} onInit={() => {}} />);
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
    const column = document.querySelector('[data-column="todo"]') as HTMLElement;
    const sign = await vi.waitFor(() => within(column).getByRole("img", { name: "Judge: look in this column (1)" }));
    expect(sign.getAttribute("title")).toBe("Judge: look in this column (1)");
    expect(column.className).toContain("w-8");
    // Right under the count, and said with the column's button.
    const button = within(column).getByRole("button");
    expect(sign.previousElementSibling?.textContent).toBe("2");
    expect(sign.parentElement).toBe(button);
    expect(button.getAttribute("aria-describedby")).toBe(sign.id);
    expect(within(document.querySelector('[data-column="blocked"]') as HTMLElement).queryByRole("img", { name: /Judge/ })).toBeNull();
  });

  it("asks once for the whole board", async () => {
    await mount();
    expect(fetchFake.mock.calls.filter(([url]) => url.endsWith("/api/judge"))).toHaveLength(1);
  });

  it.each([
    ["es", "Juez: revisar"],
    ["pt", "Juiz: revisar"],
  ])("in %s", async (lang, name) => {
    setLanguage(lang as "es");
    render(<Tasks workspace={{ root, name: "app", project: project([task("F1")]) }} selected="" onSelect={onSelect} onInit={() => {}} />);
    await settle();
    fireEvent.click(screen.getByRole("button", { name: /Kanban/ }));
    await settle();
    expect(await screen.findByRole("button", { name })).toBeTruthy();
  });
});
