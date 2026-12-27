// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

// Settings > Judge asks for a project's settings: the window shows that folder's
// right panel there, beside Settings, once. Every bound service is a stub, as in App.missingFolder.test.tsx.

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
vi.mock("./shell/ProjectPanels", async (real) => ({ ...(await real<typeof import("./shell/ProjectPanels")>()), ProjectSettings: (p: { project: { root: string }; focus?: { key: string } }) => <p>config of {p.project.root} {p.focus?.key}</p> }));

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
    vi.fn(async (url: string) => {
      if (url === "/api/portfolio") return new Response(JSON.stringify({ projects: [project("a"), project("b")], unavailable: [] }));
      if (/^\/p\/[ab]\/api\/tasks$/.test(url)) return new Response(JSON.stringify({ tasks: [] }));
      return new Response("{}", { status: 503 });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const press = (init: KeyboardEventInit) => act(async () => void fireEvent.keyDown(window, init));
// ⌥⌘B: the right panel closed or open again.
const togglePanel = () => press({ key: "b", code: "KeyB", altKey: true, metaKey: true });
const ask = async () => {
  render(<App />);
  await screen.findByRole("button", { name: "Project settings" });
  await press({ key: ",", metaKey: true });
  await act(async () => fireEvent.click(await screen.findByRole("button", { name: "ask for b" })));
};

it("shows the asked folder's project settings beside Settings", async () => {
  await ask();
  expect(screen.getByText("config of /w/b verify.enabled")).toBeTruthy();
  expect(screen.getByRole("button", { name: "ask for b" })).toBeTruthy();
});

it("does not go back there when the panel is closed and opened again", async () => {
  await ask();
  await togglePanel();
  expect(screen.queryByRole("button", { name: "Project settings" })).toBeNull();
  await togglePanel();
  expect(screen.getByRole("button", { name: "Project settings" })).toBeTruthy();
  expect(screen.queryByText(/^config of/)).toBeNull();
});
