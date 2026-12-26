// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

// A click on a system notice, and the rail's row of a run that died, in the
// assembled window. Every bound service is a stub, as in App.missingFolder.test.tsx.

const h = vi.hoisted(() => {
  const answers: Record<string, () => unknown> = {};
  const service = (name: string) =>
    new Proxy({}, { get: (_, method) => (typeof method !== "string" || method === "then" ? undefined : async () => answers[`${name}.${method}`]?.() ?? null) });
  const module = new Proxy({}, { has: () => true, get: (_, k) => (typeof k === "string" && k !== "then" ? service(k) : undefined) });
  return { answers, module, listeners: new Map<string, (ev: { data: unknown }) => void>() };
});
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.module);
vi.mock("@wailsio/runtime", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: (name: string, fn: (ev: { data: unknown }) => void) => (h.listeners.set(name, fn), () => {}), Off: () => {}, Emit: () => Promise.resolve() },
  Call: { ByName: () => Promise.resolve(null) },
  Browser: { OpenURL: () => Promise.resolve() },
  Clipboard: { SetText: () => Promise.resolve(), Text: () => Promise.resolve("") },
}));

import App from "./App";

const died = { items: [{ task_id: "", title: "", reason: "run_died", since: "2026-12-25T10:00:00Z", detail: "" }], total: 1 };
const project = (id: string, more = {}) => ({ project_id: id, project_name: id.toUpperCase(), root: `/w/${id}`, available: true, in_progress: 0, blocked: 0, done: 0, ...more });
const task = { id: "T1", phase: 1, title: "Parser", description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "2026-12-20T10:00:00Z" };

beforeEach(() => {
  localStorage.clear();
  Object.assign(h.answers, {
    "Servers.List": () => [],
    "Servers.Folders": () => [],
    "Servers.Tabs": () => [],
    "Drafts.List": () => ({ drafts: [], movedTo: "" }),
    "Projects.Prefs": () => ({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] }),
    "Projects.Status": () => ({ paths: ["/w/a", "/w/b"] }),
    "Files.Capabilities": () => ({ reveal: false, trash: false, apps: [] }),
    "Files.List": () => [],
    "Files.Worktrees": () => ({ worktrees: [], truncated: false }),
    "Git.TaskSource": () => ({ kind: "none", errorCode: "git.task_no_source" }),
    "ChatService.Saved": () => [],
    "ChatService.Live": () => [],
    "ChatService.ConnectedAgents": () => [],
  });
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      if (url === "/api/portfolio") return new Response(JSON.stringify({ projects: [project("a"), project("b", { needs_attention: died })], unavailable: [] }));
      if (/^\/p\/[ab]\/api\/tasks$/.test(url)) return new Response(JSON.stringify({ tasks: [task] }));
      return new Response("{}", { status: 503 });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// The window's strip: a task's page has tabs of its own below it.
const tabs = () => [...(document.querySelector('[role="tablist"]')?.querySelectorAll('[role="tab"]') ?? [])].map((x) => x.textContent);
const click = (target: object) => act(async () => h.listeners.get("open-target")?.({ data: target }));

it("a click on a notice opens its task", async () => {
  render(<App />);
  await screen.findByLabelText("1 needs you");
  await click({ server: "", project: "b", task: "T1" });
  expect(tabs()).toEqual(["T1 Parser"]);
});

it("a click on a notice of a run opens the project's tasks", async () => {
  render(<App />);
  await screen.findByLabelText("1 needs you");
  await click({ server: "", project: "b", task: "" });
  expect(tabs()).toEqual(["Tasks · B"]);
});

it("the rail's row of a run that died opens the project's tasks", async () => {
  render(<App />);
  fireEvent.click(await screen.findByLabelText("1 needs you"));
  await act(async () => fireEvent.click(screen.getByText("Run died")));
  expect(tabs()).toEqual(["Tasks · B"]);
});
