// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Workspace } from "../api";
import { setLanguage } from "../i18n";
import { Home } from "./Home";

afterEach(() => {
  cleanup();
  setLanguage("en");
  vi.unstubAllGlobals();
});

const workspace: Workspace = {
  root: "/code/orch",
  name: "orch",
  project: { project_id: "orch", project_name: "orch", root: "/code/orch", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] },
};

describe("Home's attention list", () => {
  it("a died run opens its folder, not a task", async () => {
    const now = { run: null, working: [], needs_attention: { items: [{ task_id: "", title: "", reason: "run_died", since: "", detail: "" }], total: 1 } };
    vi.stubGlobal("fetch", async (url: string) => ({ ok: url.endsWith("/now"), json: async () => now }));
    const onOpenFolder = vi.fn();
    const onOpenTask = vi.fn();
    render(<Home workspaces={[workspace]} conversations={[]} chatOrder={[]} onInit={vi.fn()} onOpenFolder={onOpenFolder} onOpenTask={onOpenTask} onOpenChat={vi.fn()} />);
    fireEvent.click(await screen.findByRole("button", { name: /the run died/ }));
    expect(onOpenFolder).toHaveBeenCalledWith("/code/orch");
    expect(onOpenTask).not.toHaveBeenCalled();
  });

  it("says how many the server left out", async () => {
    const now = { run: null, working: [], needs_attention: { items: [{ task_id: "T-1", title: "One", reason: "blocked", since: "", detail: "" }], total: 8 } };
    vi.stubGlobal("fetch", async (url: string) => ({ ok: url.endsWith("/now"), json: async () => now }));
    render(<Home workspaces={[workspace]} conversations={[]} chatOrder={[]} onInit={vi.fn()} onOpenFolder={vi.fn()} onOpenTask={vi.fn()} onOpenChat={vi.fn()} />);
    expect(await screen.findByText("7 more not shown")).toBeTruthy();
  });
});

describe("Home with a paused model server", () => {
  it("lists it beside the task's own item, with the reason in words in the tooltip", async () => {
    const item = (reason: string, detail: string) => ({ task_id: "T-1", title: "One", reason, since: "", detail });
    const now = { run: null, working: [], needs_attention: { items: [item("server_down", "http://a:1 (key): pi/a"), item("blocked", "no token")], total: 2 } };
    vi.stubGlobal("fetch", async (url: string) => ({ ok: url.endsWith("/now"), json: async () => now }));
    const errors = vi.spyOn(console, "error");
    setLanguage("es");
    render(<Home workspaces={[workspace]} conversations={[]} chatOrder={[]} onInit={vi.fn()} onOpenFolder={vi.fn()} onOpenTask={vi.fn()} onOpenChat={vi.fn()} />);
    expect(await screen.findByTitle("http://a:1 (rechaza la clave): pi/a")).toHaveProperty("textContent", "servidor del modelo no disponible");
    expect(screen.getByText("bloqueada: no token")).toBeTruthy();
    expect(errors).not.toHaveBeenCalled(); // two rows of one task need two keys
    errors.mockRestore();
  });
});

describe("Home with a task that was handed over", () => {
  it("shows the route its agent has now, with the same words as the task page", async () => {
    const d = (task_id: string, handover?: object) => ({ task_id, title: task_id, provider: "claude", model: "pi/small", attempt: 1, max_attempts: 0, started_at: "", stalled: false, handover });
    const now = { run: null, working: [d("T-1", { from: "pi/small", to: "claude/sonnet", cause: "timeout", at: "", after_s: 60 }), d("T-2")] };
    vi.stubGlobal("fetch", async (url: string) => ({ ok: url.endsWith("/now"), json: async () => now }));
    render(<Home workspaces={[workspace]} conversations={[]} chatOrder={[]} onInit={vi.fn()} onOpenFolder={vi.fn()} onOpenTask={vi.fn()} onOpenChat={vi.fn()} />);
    expect(await screen.findByText("claude/sonnet")).toBeTruthy();
    expect(screen.getByRole("img", { name: "Handed over" }).getAttribute("title")).toBe("From pi/small: it ran out of time, after 1m");
    expect(screen.queryByText("pi/small")).toBeNull(); // T-2 is as before: no model
  });
});

// The run that ended is told by the system's notice too (desktop/notices.go):
// Home must not say under it that nothing needs the person.
describe("Home with nothing on the list, after a run that ended", () => {
  const nothing = { items: [], total: 0 };
  const run = (end_reason?: string) => ({ run_id: "r1", started_at: "", updated_at: "", mode: "", status: "ended", ...(end_reason ? { end_reason } : {}) });
  const answer = (end_reason?: string, done = 1) => ({ run: run(end_reason), working: [], summary: { done, total: 2 }, needs_attention: nothing });
  const project = { ...workspace.project!, needs_attention: nothing };
  const none = "Nothing needs you right now.";
  const unfinished = /No task is waiting for you, but the run stopped before it finished\. It is up to you to start it again\./;

  // now is /api/now's answer by the project's base; one with none failed.
  function show(now: Record<string, unknown>, workspaces: Workspace[] = [{ ...workspace, project }]) {
    const read = vi.fn(async (url: string) => {
      const body = url.endsWith("/api/now") ? now[url.replace("/api/now", "")] : undefined;
      return { ok: body !== undefined, json: async () => body };
    });
    vi.stubGlobal("fetch", read);
    render(<Home workspaces={workspaces} conversations={[]} chatOrder={[]} onInit={vi.fn()} onOpenFolder={vi.fn()} onOpenTask={vi.fn()} onOpenChat={vi.fn()} />);
  }
  const answered = () => screen.findByText(/not running/);

  it.each(["stuck", "failed"])("does not say that nothing needs you when it ended %s", async (end) => {
    show({ "/p/orch": answer(end) });
    expect(await screen.findByText(unfinished)).toBeTruthy();
    expect(screen.queryByText(none)).toBeNull();
  });

  // undefined: an older server, which does not say how a run ended.
  it.each(["finished", "stopped", undefined])("says so when it ended %s", async (end) => {
    show({ "/p/orch": answer(end) });
    await answered();
    expect(screen.getByText(none)).toBeTruthy();
    expect(screen.queryByText(unfinished)).toBeNull();
  });

  it("says so when what the run left was done since", async () => {
    show({ "/p/orch": answer("stuck", 2) });
    await answered();
    expect(screen.getByText(none)).toBeTruthy();
  });

  it("names the project, one on a server too, and only those", async () => {
    const far = { ...project, project_id: "far", project_name: "Far", root: "remote://s1/srv/far", server: "s1" };
    show({ "/p/orch": answer("finished"), "/r/s1/p/far": answer("stuck") }, [
      { ...workspace, project },
      { root: far.root, name: "Far", project: far },
    ]);
    expect((await screen.findByText(unfinished)).textContent).toMatch(/^Far/);
  });

  it("goes by the portfolio's run, as the notice does, when /api/now does not answer", async () => {
    const tasks = [{ id: "T-1", status: "done" }, { id: "T-2", status: "todo" }] as never;
    show({}, [{ ...workspace, project: { ...project, run: run("failed"), tasks } }]);
    await screen.findByText(/status unknown/);
    expect(screen.getByText(unfinished)).toBeTruthy();
  });

  it.each([
    ["es", /Ninguna tarea te espera, pero la ejecución se detuvo antes de terminar\. Te toca volver a iniciarla\./],
    ["pt", /Nenhuma tarefa espera por você, mas a execução parou antes de terminar\. Cabe a você iniciá-la de novo\./],
  ] as const)("says it in %s", async (lang, words) => {
    setLanguage(lang);
    show({ "/p/orch": answer("failed") });
    expect(await screen.findByText(words)).toBeTruthy();
  });
});
