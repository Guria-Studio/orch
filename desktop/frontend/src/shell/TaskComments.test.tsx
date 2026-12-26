// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
import { setLanguage } from "../i18n";
import { TaskChanges } from "./TaskChanges";

// Comments on lines of a task's diff: written from the keyboard, kept while
// the panel changes under them, and sent together.

const project: ProjectTasks = { project_id: "app", project_name: "app", root: "/app", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] };
let n = 0;
const newTask = (over: Partial<Task> = {}) => ({ id: `C${++n}`, title: "t", status: "blocked", last_updated: "1", merged_locally: false, dependencies: [], ...over }) as unknown as Task;
let patch = "";
let reply = { status: 200, body: {} as object };

function serve() {
  patch = "@@ -1,2 +1,3 @@\n keep\n-old\n+new\n+more\n";
  reply = { status: 200, body: { message: "1 comment(s) sent; a run was starting the task" } };
  vi.stubGlobal("fetch", vi.fn((url: string) => {
    const path = url.split("?")[0];
    const [status, body] = path.endsWith("/comments")
      ? [reply.status, reply.body]
      : path.endsWith("/diff")
        ? [200, { task_id: "C", base: "main", branch: "b", files: [{ path: "a.ts", additions: 2, deletions: 1, patch }] }]
        : [200, { events: [] }];
    const text = JSON.stringify(body);
    return Promise.resolve({ ok: status < 300, status, text: () => Promise.resolve(text), json: () => Promise.resolve(body) });
  }));
}

const said = vi.hoisted(() => vi.fn());
vi.mock("../toasts", () => ({ toast: said, toastError: said }));

afterEach(() => {
  cleanup();
  said.mockClear();
  vi.unstubAllGlobals();
  setLanguage("en");
});

const changes = (task: Task, onChanged = () => {}) => <TaskChanges project={project} task={task} onChanged={onChanged} />;
async function openFile(task: Task) {
  const view = render(changes(task));
  fireEvent.click(await screen.findByRole("button", { name: /a\.ts/ }));
  return view;
}
const row = (label: string) => screen.getByRole("button", { name: `Comment on this line (${label})` });
const box = () => screen.getByRole("textbox", { name: "What should change?" }) as HTMLTextAreaElement;
const write = (label: string, text: string) => {
  fireEvent.click(row(label));
  fireEvent.change(box(), { target: { value: text } });
  fireEvent.keyDown(box(), { key: "Enter", metaKey: true });
};

describe("comments on lines of a diff", () => {
  it("opens, saves and cancels from the keyboard, and the focus goes back to the line", async () => {
    serve();
    await openFile(newTask());
    expect(screen.getByText("No comments yet")).toBeTruthy();
    const first = row("1");
    expect(first.tabIndex).toBe(0);
    expect(row("−2").tabIndex).toBe(-1);
    first.focus();
    fireEvent.keyDown(first, { key: "ArrowDown" });
    expect(document.activeElement).toBe(row("−2"));
    fireEvent.click(row("−2"));
    expect(document.activeElement).toBe(box());
    fireEvent.change(box(), { target: { value: "why?" } });
    fireEvent.keyDown(box(), { key: "Enter", ctrlKey: true });
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(document.activeElement).toBe(row("−2"));
    expect(screen.getByRole("button", { name: "Send 1 comment" })).toBeTruthy();
    fireEvent.click(row("3"));
    fireEvent.keyDown(box(), { key: "Escape" });
    expect(document.activeElement).toBe(row("3"));
    write("3", "and here");
    expect(screen.getByRole("button", { name: "Send 2 comments" })).toBeTruthy();
    expect(screen.getByText("2 of 30 comments, up to 1,000 characters each")).toBeTruthy();
  });

  it.each([
    ["es", "Enviar 1 comentario", "Enviar 2 comentarios"],
    ["pt", "Enviar 1 comentário", "Enviar 2 comentários"],
  ] as const)("counts in %s", async (lang, one, two) => {
    serve();
    await openFile(newTask());
    write("1", "a");
    setLanguage(lang);
    expect(await screen.findByRole("button", { name: one })).toBeTruthy();
    act(() => setLanguage("en"));
    write("3", "b");
    act(() => setLanguage(lang));
    expect(await screen.findByRole("button", { name: two })).toBeTruthy();
  });

  it("shows the length of what is being written and takes no more than 1,000", async () => {
    serve();
    await openFile(newTask());
    fireEvent.click(row("1"));
    fireEvent.change(box(), { target: { value: "x".repeat(1200) } });
    expect(box().value).toHaveLength(1000);
    expect(screen.getByText("1000 / 1000")).toBeTruthy();
  });

  it("keeps drafts and an open box through another task and another tab", async () => {
    serve();
    const task = newTask();
    const view = await openFile(task);
    write("1", "saved one");
    fireEvent.click(row("3"));
    fireEvent.change(box(), { target: { value: "half written" } });
    view.rerender(changes(newTask()));
    await vi.waitFor(() => expect(screen.getByText("No comments yet")).toBeTruthy());
    view.unmount();
    await openFile(task);
    expect(screen.getByText("saved one")).toBeTruthy();
    expect(box().value).toBe("half written");
  });

  it("keeps a draft whose line changed, and says so", async () => {
    serve();
    const task = newTask();
    const view = await openFile(task);
    write("3", "about new");
    fireEvent.click(row("1"));
    fireEvent.change(box(), { target: { value: "about keep" } });
    patch = "@@ -1,2 +1,2 @@\n kept differently\n+other\n";
    view.rerender(changes({ ...task, last_updated: "2" }));
    await vi.waitFor(() => expect(screen.getAllByText("This line changed or left the diff. The comment is kept.")).toHaveLength(2));
    expect(screen.getByText("about new")).toBeTruthy();
    expect(box().value).toBe("about keep");
  });

  it("shows the server's message once sent", async () => {
    serve();
    const onChanged = vi.fn();
    const task = newTask();
    const view = await openFile(task);
    view.rerender(changes(task, onChanged));
    write("1", "a");
    fireEvent.click(screen.getByRole("button", { name: "Send 1 comment" }));
    await vi.waitFor(() => expect(said).toHaveBeenCalledWith("success", "1 comment(s) sent; a run was starting the task"));
    expect(onChanged).toHaveBeenCalled();
    expect(screen.getByText("No comments yet")).toBeTruthy();
  });

  it.each([
    [400, "comment 1 holds a token", "The comments were not sent: comment 1 holds a token"],
    [404, "not found", "This server's orch is too old for comments"],
  ])("keeps the drafts after a %i and says why", async (status, detail, shown) => {
    serve();
    await openFile(newTask());
    write("1", "keep me");
    reply = { status, body: { detail } };
    fireEvent.click(screen.getByRole("button", { name: "Send 1 comment" }));
    expect((await screen.findByRole("alert")).textContent).toBe(shown);
    expect(screen.getByText("keep me")).toBeTruthy();
  });

  it.each([
    [{}, "The next attempt goes on over the task's branch and its open PR. If the branch is gone or the PR is closed, it starts from the base."],
    [{ status: "done" }, "Sending reopens the task. If its work is not merged, the next attempt goes on over its branch and open PR; if it is, or the branch is gone or the PR closed, it starts from the base. After a merge, run the package's closing task again."],
    [{ status: "done", merged_locally: true }, "This task is merged. Sending reopens it and the next attempt starts from the base; run the package's closing task again afterwards."],
  ] as const)("says before sending where the next attempt starts (%o)", async (over, words) => {
    serve();
    await openFile(newTask(over as Partial<Task>));
    write("1", "a");
    expect(screen.getByText(words)).toBeTruthy();
  });

  it("does not send while the task runs", async () => {
    serve();
    await openFile(newTask({ status: "in-progress" }));
    write("1", "a");
    expect((screen.getByRole("button", { name: "Send 1 comment" }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText("Sending is off while the task runs.")).toBeTruthy();
  });
});
