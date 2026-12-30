// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
import { clearDecisions } from "../decision";
import { setLanguage } from "../i18n";

// What a task's card and its list row say beyond the column: the PR's CI
// after the agent exits, why it is blocked and how to unblock it, and the
// tool calls its CLI refused, with Allow… writing claude's rules. The run
// panel is the real one over mocked bindings; the dashboard's write is a
// mocked fetch.
const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn() },
  servers: { List: vi.fn() },
  files: { ClaudeAllowProposal: vi.fn(), AllowClaude: vi.fn() },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers, Files: h.files }));

import { Tasks } from "./Tasks";
import { toasts } from "../toasts";

const root = "/Users/me/app";
const pr = "https://github.com/o/r/pull/7";
const task = (id: string, status: Task["status"], more: Partial<Task> = {}): Task => ({
  id, phase: 1, title: `Title of ${id}`, description: "", model: "", status, dependencies: [], files: [], last_updated: "", ...more,
});
const project = (tasks: Task[], counts: Partial<ProjectTasks> = {}): ProjectTasks => ({
  project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0, tasks, ...counts,
});

// The import itself, not a findBy: its second can run out on a loaded machine.
const lazyChunks = () => act(() => vi.dynamicImportSettled());

async function mount(tasks: Task[], view: "List" | "Kanban", opts: { onChanged?: () => void; counts?: Partial<ProjectTasks> } = {}) {
  render(<Tasks workspace={{ root, name: "app", project: project(tasks, opts.counts) }} selected="" onSelect={() => {}} onInit={() => {}} onChanged={opts.onChanged} />);
  await lazyChunks(); // the run panel
  fireEvent.click(screen.getByRole("button", { name: view }));
}

const fetchMock = vi.fn();
beforeEach(() => {
  clearDecisions();
  h.servers.List.mockResolvedValue([]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  setLanguage("en");
  toasts.clear();
  localStorage.clear();
});

describe("a card after its agent exits", () => {
  // The run log said `waiting on CI task=F1.3.T1` while the card sat in Done
  // looking finished.
  it("a done task waiting on its PR's CI says so, on the card and in the list", async () => {
    const tasks = [task("F1.3.T1", "done", { pr_url: pr, ci_status: "pending" }), task("F1.3.T2", "done", { pr_url: pr, ci_status: "success" })];
    await mount(tasks, "Kanban");
    const waiting = screen.getByText("Title of F1.3.T1").closest("[data-task-card]") as HTMLElement;
    expect(within(waiting).getByText("Waiting on CI")).toBeTruthy();
    const passed = screen.getByText("Title of F1.3.T2").closest("[data-task-card]") as HTMLElement;
    expect(within(passed).getByText("CI passed")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "List" }));
    // In the list without Show done: it is not finished.
    const row = screen.getByText("Title of F1.3.T1").closest("tr") as HTMLElement;
    expect(within(row).getByText("Waiting on CI")).toBeTruthy();
    expect(screen.queryByText("Title of F1.3.T2")).toBeNull();
  });
});

describe("a blocked card", () => {
  const reason = "verify failed after 2 attempts: the review blocks\n- `a.go:3` **nil map**";
  const blocked = task("T3", "blocked", { comments: [{ author: "orch", body: reason, kind: "block" }] });

  it("shows the reason's first line, the whole reason on hover", async () => {
    await mount([blocked], "Kanban");
    const line = screen.getByText("verify failed after 2 attempts: the review blocks");
    expect(line.getAttribute("title")).toBe(reason);
    fireEvent.click(screen.getByRole("button", { name: "List" }));
    const row = screen.getByText("Title of T3").closest("tr") as HTMLElement;
    expect(within(row).getByText("verify failed after 2 attempts: the review blocks")).toBeTruthy();
  });

  it("unblocks from the card, as the task page's Unblock does", async () => {
    // The run panel reads the project through the same fetch (useRunData), and
    // a Response's body can be read once: only the POST gets this answer.
    fetchMock.mockImplementation(async (_url: string, init?: RequestInit) =>
      init?.method === "POST" ? new Response(JSON.stringify({ message: "T3 is todo" }), { status: 200 }) : new Response("{}", { status: 404 }),
    );
    const onChanged = vi.fn();
    await mount([blocked], "Kanban", { onChanged });
    fireEvent.click(screen.getByRole("button", { name: "Unblock" }));
    await act(async () => {});
    expect(fetchMock).toHaveBeenCalledWith("/p/app/api/task/T3/status", expect.objectContaining({ method: "POST", body: JSON.stringify({ status: "todo", note: "", client: "desktop" }) }));
    expect(onChanged).toHaveBeenCalled();
  });
});

describe("a card whose CLI refused tool calls", () => {
  const calls = ["Bash(cd /srv/app && cat go.mod; grep -n x y; ls -la)"];

  it("marks it, and Allow… writes the rules the person kept to the folder's claude settings", async () => {
    h.files.ClaudeAllowProposal.mockResolvedValue(["Bash(cat:*)", "Bash(grep:*)", "Bash(ls:*)"]);
    h.files.AllowClaude.mockResolvedValue(["Bash(cat:*)", "Bash(ls:*)"]);
    await mount([task("F1.3.T1", "done", { permission_denials: { backend: "claude", calls, at: "" } })], "Kanban");

    const marker = screen.getByText("Permissions denied");
    expect(marker.closest("[title]")?.getAttribute("title")).toContain("cat go.mod");
    await lazyChunks(); // the notice's, which finds no permissions route and leaves Allow…
    fireEvent.click(await screen.findByRole("button", { name: "Allow…" }));
    await lazyChunks();
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(calls[0])).toBeTruthy();
    await within(dialog).findByRole("button", { name: "Allow 0 rules" });
    expect(h.files.ClaudeAllowProposal).toHaveBeenCalledWith(calls);
    const boxes = within(dialog).getAllByRole("checkbox") as HTMLInputElement[];
    // This orch says nothing about what a command reaches: no command's rule is ticked.
    expect(boxes.map((b) => [b.name, b.checked])).toEqual([
      ["Bash(cat:*)", false],
      ["Bash(grep:*)", false],
      ["Bash(ls:*)", false],
    ]);
    expect(within(dialog).queryByText(/Bash\(\*\)/)).toBeNull();
    fireEvent.click(boxes[0]);
    fireEvent.click(boxes[2]); // not grep
    fireEvent.click(within(dialog).getByRole("button", { name: "Allow 2 rules" }));
    await act(async () => {});
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(cat:*)", "Bash(ls:*)"]);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("leaves a rule for one file unticked in Allow…", async () => {
    h.files.ClaudeAllowProposal.mockResolvedValue(["Bash(cat:*)", "Read(./.env)", "Edit(src/a.ts)"]);
    await mount([task("F1.3.T1", "done", { permission_denials: { backend: "claude", calls, at: "" } })], "Kanban");
    await lazyChunks();
    fireEvent.click(await screen.findByRole("button", { name: "Allow…" }));
    await lazyChunks();
    const dialog = screen.getByRole("dialog");
    await within(dialog).findByRole("button", { name: "Allow 0 rules" });
    const boxes = within(dialog).getAllByRole("checkbox") as HTMLInputElement[];
    expect(boxes.map((b) => [b.name, b.checked])).toEqual([["Bash(cat:*)", false], ["Read(./.env)", false], ["Edit(src/a.ts)", false]]);
  });

  it("says nothing when an older orch has no route to note the rules in", async () => {
    h.files.ClaudeAllowProposal.mockResolvedValue(["Bash(cat:*)"]);
    h.files.AllowClaude.mockResolvedValue(["Bash(cat:*)"]);
    fetchMock.mockImplementation(async (_url: string, init?: RequestInit) =>
      init?.method === "POST" ? new Response(JSON.stringify({ error: "not found" }), { status: 404 }) : new Response("{}", { status: 404 }),
    );
    await mount([task("F1.3.T1", "todo", { permission_denials: { backend: "claude", calls, at: "" } })], "Kanban");
    fireEvent.click(screen.getByRole("button", { name: "Allow…" }));
    await lazyChunks();
    fireEvent.click(await within(screen.getByRole("dialog")).findByRole("checkbox", { name: "Bash(cat:*)" }));
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Allow 1 rule" }));
    await act(async () => {});
    expect(toasts.snapshot().visible.filter((x) => x.kind === "error")).toEqual([]);
    expect(screen.getByText(/^You allowed: cat/)).toBeTruthy();
  });

  it("another backend's refusals are marked, with no Allow…", async () => {
    await mount([task("T9", "done", { permission_denials: { backend: "agy", calls: ["run_command"], at: "" } })], "Kanban");
    expect(screen.getByText("Permissions denied")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Allow…" })).toBeNull();
  });
});

const column = (name: string) => screen.getByRole("button", { name: new RegExp(`^${name}, \\d+ task`) });
const folded = (name: string) => column(name).getAttribute("aria-expanded") === "false";
const NAMES = ["Backlog", "To do", "In progress", "Blocked", "Done"];

describe("the board", () => {
  it("shows all five columns in order, the empty ones folded", async () => {
    await mount([task("A", "todo"), task("B", "done")], "Kanban");
    const headers = screen.getAllByRole("button", { expanded: false }).concat(screen.getAllByRole("button", { expanded: true }));
    expect(headers.filter((b) => b.closest("[data-column]")).length).toBe(5);
    expect(Array.from(document.querySelectorAll("[data-column]")).map((c) => c.getAttribute("data-column"))).toEqual(["backlog", "todo", "in-progress", "blocked", "done"]);
    expect(NAMES.map(folded)).toEqual([true, false, true, true, false]);
    expect(column("To do").getAttribute("aria-label")).toBe("To do, 1 task");
    expect(column("Backlog").getAttribute("aria-label")).toBe("Backlog, 0 tasks");
  });

  it("a folded column has no cards, and opening an empty one says so", async () => {
    await mount([task("A", "todo")], "Kanban");
    fireEvent.click(column("To do"));
    expect(folded("To do")).toBe(true);
    expect(screen.queryByText("Title of A")).toBeNull();
    fireEvent.click(column("Blocked"));
    expect(within(column("Blocked").closest("section") as HTMLElement).getByText("No tasks")).toBeTruthy();
  });

  it("opens an untouched column when its first task arrives, and keeps the person's choice", async () => {
    const view = (tasks: Task[]) => <Tasks workspace={{ root, name: "app", project: project(tasks) }} selected="" onSelect={() => {}} onInit={() => {}} />;
    const { rerender } = render(view([task("A", "todo")]));
    await lazyChunks();
    fireEvent.click(screen.getByRole("button", { name: "Kanban" }));
    fireEvent.click(column("To do")); // folded by the person
    fireEvent.click(column("Done")); // opened by the person while empty
    rerender(view([task("A", "todo"), task("B", "blocked"), task("C", "todo")]));
    expect(NAMES.map(folded)).toEqual([true, true, true, false, false]);
  });

  it("remembers the choice across restarts", async () => {
    await mount([task("A", "todo")], "Kanban");
    fireEvent.click(column("To do"));
    cleanup();
    await mount([task("A", "todo")], "Kanban");
    expect(folded("To do")).toBe(true);
  });

  it("keeps the title to two lines", async () => {
    await mount([task("A", "todo")], "Kanban");
    expect(screen.getByText("Title of A").className).toContain("line-clamp-2");
  });

  it("says one blocked task in the singular", async () => {
    setLanguage("es");
    await mount([task("A", "blocked")], "Lista" as "List", { counts: { blocked: 1 } });
    expect(screen.getByText(/1 bloqueada$/)).toBeTruthy();
  });
});

describe("a task a person decided about", () => {
  const blocked = task("T3", "blocked", { comments: [{ author: "orch", body: "needs ffmpeg" }] });

  // Only Date is faked, at a fixed time: the line has the date once the day is past.
  it.each([
    ["the same day", "2026-12-26T23:00:00", /^You answered · 22:51$/],
    ["the next day", "2026-12-27T02:50:00", /^You answered · Dec 26,? 22:51$/],
  ])("shows what was decided and what happens now, %s, in the card and the list", async (_, now, line) => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date(now));
    const answered = task("T3", "todo", { comments: [{ author: "operator", body: "answered by the operator", decision: "answered", via: "desktop", at: "2026-12-26T22:51:00" }] });
    await mount([answered], "Kanban");
    expect(screen.getByText(line)).toBeTruthy();
    expect(screen.getByText("Back in the queue")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "List" }));
    const row = screen.getByText("Title of T3").closest("tr") as HTMLElement;
    expect(within(row).getByText(line)).toBeTruthy();
    vi.useRealTimers();
  });

  it("changes the card on click, and puts the reason back when the call fails", async () => {
    let answer = (_: Response) => {};
    fetchMock.mockImplementation((_url: string, init?: RequestInit) =>
      init?.method === "POST" ? new Promise<Response>((r) => (answer = r)) : Promise.resolve(new Response("{}", { status: 404 })),
    );
    await mount([blocked], "Kanban");
    fireEvent.click(screen.getByRole("button", { name: "Unblock" }));
    expect(screen.getByText(/^You unblocked it · /)).toBeTruthy();
    expect(screen.queryByText("needs ffmpeg")).toBeNull();
    await act(async () => answer(new Response(JSON.stringify({ detail: "no" }), { status: 409 })));
    expect(screen.queryByText(/^You unblocked it/)).toBeNull();
    expect(screen.getByText("needs ffmpeg")).toBeTruthy();
  });
});

// The keyboard: a row opens as a board card and a phase row do, by a native
// button (Enter and Space), and the table stays a table.
describe("the list's rows by keyboard", () => {
  it("has a button named by the title in each row, which opens the task once", async () => {
    const onSelect = vi.fn();
    const project: ProjectTasks = { project_id: "app", project_name: "app", root, available: true, in_progress: 0, blocked: 0, done: 0, tasks: [task("T1", "todo")] };
    render(<Tasks workspace={{ root, name: "app", project }} selected="" onSelect={onSelect} onInit={() => {}} />);
    await act(() => vi.dynamicImportSettled());
    fireEvent.click(screen.getByRole("button", { name: "List" }));
    const open = within(screen.getByRole("table")).getByRole("button", { name: "Title of T1" });
    expect(open.tagName).toBe("BUTTON"); // Enter and Space are the browser's
    expect(open.className).not.toContain("outline-none");
    open.focus();
    expect(document.activeElement).toBe(open);
    fireEvent.click(open);
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(onSelect).toHaveBeenCalledWith("T1");
    expect(within(screen.getByRole("table")).getAllByRole("row")).toHaveLength(2);
  });
});
