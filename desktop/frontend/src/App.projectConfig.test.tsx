// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

// Settings > Judge asks for a project's settings: the window shows that folder's
// right panel there, beside Settings. Every bound service is a stub, as in App.missingFolder.test.tsx.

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

vi.mock("./shell/Settings", () => ({ SettingsPage: (p: { onOpenProjectConfig: (root: string, key: string) => void }) => <button onClick={() => p.onOpenProjectConfig("/w/b", "verify.enabled")}>ask for b</button> }));
vi.mock("./shell/RightSidebar", () => ({ RightSidebar: (p: { root: string; showConfig?: { n: number; key: string } }) => <p>panel {p.root} {p.showConfig?.key} {p.showConfig?.n}</p> }));

import App from "./App";

const project = (id: string) => ({ project_id: id, project_name: id.toUpperCase(), root: `/w/${id}`, available: true, in_progress: 0, blocked: 0, done: 0 });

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
    vi.fn(async (url: string) => (url === "/api/portfolio" ? new Response(JSON.stringify({ projects: [project("a"), project("b")], unavailable: [] })) : new Response("{}", { status: 503 }))),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("shows the asked folder's project settings beside Settings", async () => {
  render(<App />);
  await screen.findByText(/^panel \/w\/a/);
  await act(async () => void fireEvent.keyDown(window, { key: ",", metaKey: true }));
  await act(async () => fireEvent.click(await screen.findByRole("button", { name: "ask for b" })));
  expect(screen.getByText("panel /w/b verify.enabled 1")).toBeTruthy();
  expect(screen.getByRole("button", { name: "ask for b" })).toBeTruthy();
});
