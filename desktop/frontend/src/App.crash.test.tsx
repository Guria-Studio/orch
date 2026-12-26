// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";
import type { DraftList } from "./models";

// A render error in the assembled window (F25.3.T2): it stays in its pane, or
// in its terminal's box. Every bound service is a stub, as in
// App.split.test.tsx; broken says which view throws.

const h = vi.hoisted(() => {
  const answers: Record<string, (...args: unknown[]) => unknown> = {};
  const service = (name: string) =>
    new Proxy(
      {},
      {
        get: (_, method) => {
          if (typeof method !== "string" || method === "then") return undefined;
          return async (...args: unknown[]) => answers[`${name}.${method}`]?.(...args) ?? null;
        },
      },
    );
  const module = (prefix: string) =>
    new Proxy({}, { has: () => true, get: (_, k) => (typeof k === "string" && k !== "then" ? service(prefix + k) : undefined) });
  const broken = { tasks: false, file: false, terminal: false, middle: false, chunk: false };
  return { answers, module, broken };
});

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.module(""));
vi.mock("@wailsio/runtime", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => {}, Off: () => {}, Emit: () => Promise.resolve() },
  Call: { ByName: () => Promise.resolve(null) },
  Browser: { OpenURL: () => Promise.resolve() },
  Clipboard: { SetText: () => Promise.resolve(), Text: () => Promise.resolve("") },
}));
vi.mock("./shell/Tasks", () => ({
  Tasks: () => {
    if (h.broken.tasks) throw new Error("tasks view blew up");
    return <p>the tasks view</p>;
  },
}));
vi.mock("./shell/Files", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  FileView: () => {
    if (h.broken.file) throw new Error("file view blew up");
    return <p>the file view</p>;
  },
}));
vi.mock("./shell/Terminal", () => ({
  prefetchTerminal: () => {},
  TerminalView: () => {
    if (h.broken.terminal) throw new Error("terminal blew up");
    return <p>the terminal</p>;
  },
}));
// A lazy view whose load fails while broken.chunk is set: reading the export
// rejects the load, as a chunk that did not arrive does.
vi.mock("./shell/Settings", () => ({
  get SettingsPage() {
    if (h.broken.chunk) throw new Error("chunk failed to load");
    return () => <p>the settings page</p>;
  },
}));
// What viewFor itself calls, so it throws as it would over a malformed tab:
// outside any view, for the tasks tab only.
vi.mock("./home", async (importOriginal) => {
  const real = await importOriginal<typeof import("./home")>();
  return {
    ...real,
    middleView: (o: Parameters<typeof real.middleView>[0]) => {
      if (h.broken.middle && o.tab === "tasks") throw new TypeError("malformed tab");
      return real.middleView(o);
    },
  };
});

const project = { project_id: "a", project_name: "Alpha", root: "/w/a", available: true, in_progress: 0, blocked: 0, done: 0 };

import App from "./App";
import { draftOf, dropDraft, keepDraft } from "./editor";

beforeEach(() => {
  Object.assign(h.broken, { tasks: false, file: false, terminal: false, middle: false, chunk: false });
  localStorage.clear();
  Object.assign(h.answers, {
    "Drafts.List": (): DraftList => ({ drafts: [], movedTo: "" }),
    "Servers.List": () => [],
    "Servers.Folders": () => [],
    "Servers.Tabs": () => [],
    "Projects.Prefs": () => ({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] }),
    "Files.Capabilities": () => ({ reveal: false, trash: false, apps: [] }),
    "ChatService.Saved": () => [],
    "ChatService.ConnectedAgents": () => [],
  });
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
      if (url === "/api/portfolio") return json({ projects: [project], unavailable: [] });
      if (url.endsWith("/api/tasks")) return json({ tasks: [] });
      return new Response("{}", { status: 404 });
    }),
  );
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.spyOn(console, "warn").mockImplementation(() => {});
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

const key = (k: string, mods: Partial<KeyboardEventInit> = {}) => act(() => void fireEvent.keyDown(window, { key: k, ...mods }));
// Direct selectors: a role query over the whole window takes seconds in jsdom.
const tabs = (strip: string) => document.querySelectorAll<HTMLElement>(`[role="tablist"][aria-label="${strip}"] [role="tab"]`);
const pane = (name: string) => document.querySelector(`section[aria-label="${name}"]`)!;
const tasksKey = () => key("t", { metaKey: true, shiftKey: true });
const splitKey = () => key("\\", { metaKey: true, code: "Backslash" });
const reloadPane = () => fireEvent.click(screen.getByText("Reload this pane"));

// The crash blocks on screen: a toast is an alert too.
const crashes = () => [...document.querySelectorAll('[role="alert"]')].filter((a) => a.textContent?.includes("This pane could not be shown"));
const crash = () => {
  expect(crashes()).toHaveLength(1);
  return crashes()[0];
};

async function start() {
  await act(async () => void render(<App />));
  await screen.findAllByTitle("/w/a");
}

// Two panes: the tasks (which throw) on the right, a browser tab on the left.
async function twoPanes() {
  await start();
  await key("L", { metaKey: true, shiftKey: true });
  h.broken.tasks = true;
  await tasksKey();
  await splitKey();
}

describe("a render error in a pane", () => {
  it("leaves the other pane, the sidebar and the tab strips, and Reload this pane shows the view", async () => {
    await twoPanes();
    const alert = crash();
    expect(pane("Right pane").contains(alert)).toBe(true);
    expect(alert.textContent).toContain("This pane could not be shown");
    expect(alert.textContent).toContain("tasks view blew up");
    expect(alert.textContent).toContain("The unsaved text of your files is kept.");
    expect(tabs("Left pane")).toHaveLength(1);
    expect(tabs("Right pane")).toHaveLength(1);
    expect(screen.getAllByTitle("/w/a").length).toBeGreaterThan(0); // the sidebar

    h.broken.tasks = false;
    reloadPane();
    expect(pane("Right pane").textContent).toContain("the tasks view");
    expect(crashes()).toHaveLength(0);
  });

  it("of a chunk that did not load: Reload this pane loads it again", async () => {
    await start();
    h.broken.chunk = true;
    await key(",", { metaKey: true });
    await waitFor(() => expect(crash().textContent).toContain("chunk failed to load"));

    h.broken.chunk = false;
    await act(async () => void reloadPane());
    await waitFor(() => expect(document.body.textContent).toContain("the settings page"));
    expect(crashes()).toHaveLength(0);
  });

  it("goes when the pane shows another tab", async () => {
    await start();
    await key("L", { metaKey: true, shiftKey: true });
    h.broken.tasks = true;
    await tasksKey();
    expect(crashes()).toHaveLength(1);

    fireEvent.click(tabs("Tabs")[0]);
    expect(crashes()).toHaveLength(0);
  });

  it("thrown by the pane's own drawing of a tab stays in the pane", async () => {
    await start();
    h.broken.middle = true;
    await tasksKey();
    expect(crash().textContent).toContain("malformed tab");
    expect(tabs("Tabs")).toHaveLength(1);
    expect(screen.getAllByTitle("/w/a").length).toBeGreaterThan(0);
  });

  it("in a terminal leaves the panes standing", async () => {
    await start();
    h.broken.terminal = true;
    await key("t", { metaKey: true });
    const box = document.querySelector<HTMLElement>('[data-testid^="terminal-box-"]')!;
    expect(crash().textContent).toContain("terminal blew up");
    expect(box.contains(crash())).toBe(true);
    expect(tabs("Tabs")).toHaveLength(1);
  });

  it("keeps the pane's unsaved text", async () => {
    const draftKey = "file:/w/a:main.go";
    const draft = { root: "/w/a", path: "main.go", text: "package edited\n", base: "v1" };
    keepDraft(draftKey, draft);
    onTestFinished(() => dropDraft(draftKey));
    h.broken.file = true;
    await start(); // its tab opens again (draftStore.restore)
    await waitFor(() => expect(crash().textContent).toContain("file view blew up"));
    expect(draftOf(draftKey)).toBe(draft);

    h.broken.file = false;
    reloadPane();
    expect(screen.getByText("the file view")).toBeTruthy();
    expect(draftOf(draftKey)).toBe(draft);
  });
});
