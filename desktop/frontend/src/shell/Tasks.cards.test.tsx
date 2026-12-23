// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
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
    expect(fetchMock).toHaveBeenCalledWith("/p/app/api/task/T3/status", expect.objectContaining({ method: "POST", body: JSON.stringify({ status: "todo", note: "" }) }));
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
    fireEvent.click(screen.getByRole("button", { name: "Allow…" }));
    await lazyChunks();
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(calls[0])).toBeTruthy();
    await within(dialog).findByRole("button", { name: "Allow 3 rules" });
    expect(h.files.ClaudeAllowProposal).toHaveBeenCalledWith(calls);
    const boxes = within(dialog).getAllByRole("checkbox") as HTMLInputElement[];
    expect(boxes.map((b) => [b.name, b.checked])).toEqual([
      ["Bash(cat:*)", true],
      ["Bash(grep:*)", true],
      ["Bash(ls:*)", true],
    ]);
    expect(within(dialog).queryByText(/Bash\(\*\)/)).toBeNull();
    fireEvent.click(boxes[1]); // not grep
    fireEvent.click(within(dialog).getByRole("button", { name: "Allow 2 rules" }));
    await act(async () => {});
    expect(h.files.AllowClaude).toHaveBeenCalledWith(root, ["Bash(cat:*)", "Bash(ls:*)"]);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("another backend's refusals are marked, with no Allow…", async () => {
    await mount([task("T9", "done", { permission_denials: { backend: "agy", calls: ["run_command"], at: "" } })], "Kanban");
    expect(screen.getByText("Permissions denied")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Allow…" })).toBeNull();
  });
});

describe("the board", () => {
  it("leaves the empty columns out", async () => {
    await mount([task("A", "todo"), task("B", "done")], "Kanban");
    const column = screen.getByText("Title of A").closest("section");
    const headers = Array.from(column?.parentElement?.children ?? []).map((c) => c.querySelector("header")?.textContent ?? "");
    expect(headers.length).toBe(2);
    expect(headers[0]).toContain("To do");
    expect(headers[1]).toContain("Done");
  });

  it("says one blocked task in the singular", async () => {
    setLanguage("es");
    await mount([task("A", "blocked")], "Lista" as "List", { counts: { blocked: 1 } });
    expect(screen.getByText(/1 bloqueada$/)).toBeTruthy();
  });
});
