// @vitest-environment jsdom
import { act, cleanup, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The panes' shape across launches (arch 007 C19, D18) in the assembled
// window: three panes holding a file, a task and a `devbox` terminal are saved,
// and a fresh render over the same storage shows the pane that waits for
// `devbox`, which the terminal fills once it connects and which closes when
// the server goes offline instead. Every bound service is a stub that records
// its calls; xterm.js is stubbed as in App.split.test.tsx.

const SID = "ab12cd34";

const h = vi.hoisted(() => {
  const calls: { service: string; method: string; args: unknown[] }[] = [];
  const answers: Record<string, (...args: unknown[]) => unknown> = {};
  const handlers: ((ev: { data: unknown }) => void)[] = [];
  const service = (name: string) =>
    new Proxy(
      {},
      {
        get: (_, method) => {
          if (typeof method !== "string" || method === "then") return undefined;
          return (...args: unknown[]) => {
            calls.push({ service: name, method, args });
            const answer = answers[`${name}.${method}`];
            return Promise.resolve(answer ? answer(...args) : null);
          };
        },
      },
    );
  const module = (prefix: string) =>
    new Proxy({}, { has: () => true, get: (_, k) => (typeof k === "string" && k !== "then" ? service(prefix + k) : undefined) });
  return { calls, answers, handlers, module };
});

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.module(""));
vi.mock("@wailsio/runtime", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  // The "server" events the test sends by hand (h.handlers).
  Events: { On: (name: string, fn: (ev: { data: unknown }) => void) => (name === "server" && h.handlers.push(fn), () => {}), Off: () => {}, Emit: () => Promise.resolve() },
  Call: { ByName: () => Promise.resolve(null) },
  Browser: { OpenURL: () => Promise.resolve() },
  Clipboard: { SetText: () => Promise.resolve(), Text: () => Promise.resolve("") },
}));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));
vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    options: Record<string, unknown> = {};
    modes = { bracketedPasteMode: false };
    loadAddon() {}
    onSelectionChange() {
      return { dispose() {} };
    }
    onWriteParsed() {
      return { dispose() {} };
    }
    attachCustomKeyEventHandler() {}
    open() {}
    write() {}
    focus() {}
    dispose() {}
    onData() {
      return { dispose: () => {} };
    }
    onResize() {
      return { dispose: () => {} };
    }
  },
}));
vi.mock("@xterm/addon-fit", () => ({ FitAddon: class { fit() {} } }));

import App from "./App";
import { saveShape } from "./paneLayoutStore";
import type { Layout, Node } from "./paneTree";
import type { Tab } from "./tabs";

const project = { project_id: "a", project_name: "Alpha", root: "/w/a", available: true, in_progress: 0, blocked: 0, done: 0 };
const server = { id: SID, name: "devbox", target: "me@devbox", state: "connecting", step: "", progress: 0, lastContact: "", os: "linux", arch: "amd64", home: "/home/me" };

const leaf = (id: string, tab: Tab, key: string): Node => ({ kind: "leaf", id, tabs: [tab], active: key });
const file: Tab = { kind: "file", root: "/w/a", path: "/w/a/main.go" };
const task: Tab = { kind: "task", project: "/p/a", task: "T1" };
const shell: Tab = { kind: "terminal", id: "old-tab", root: "", remote: `${SID}:s1`, title: "devbox" };

// What the last run left behind: a file, a task and the devbox terminal, side by side.
const threePanes: Layout = {
  focus: "p0",
  next: 4,
  root: {
    kind: "split",
    id: "s3",
    axis: "row",
    sizes: [1 / 3, 1 / 3, 1 / 3],
    children: [leaf("p0", file, `file:/w/a:/w/a/main.go`), leaf("p1", task, "task:/p/a:T1"), leaf("p2", shell, "terminal:old-tab")],
  },
};
const localOnly: Layout = { ...threePanes, root: { ...(threePanes.root as Extract<Node, { kind: "split" }>), children: (threePanes.root as Extract<Node, { kind: "split" }>).children.slice(0, 2) } };

const say = (state: string) => act(async () => h.handlers.forEach((fn) => fn({ data: { ...server, state } })));

beforeEach(() => {
  localStorage.clear();
  Object.assign(h.answers, {
    "Servers.List": () => [server],
    "Servers.Folders": () => [],
    "Servers.Tabs": () => [{ server: SID, kind: "terminal", session: "s1", title: "devbox", root: "" }],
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
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  h.calls.length = 0;
  h.handlers.length = 0;
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

const panes = () => screen.getAllByRole("tablist");

describe("relaunching with the saved shape", () => {
  it("shows one pane waiting for devbox, and the terminal in it once devbox connects", async () => {
    saveShape(threePanes, localStorage);
    render(<App />);
    expect(await screen.findByText("Waiting for devbox")).toBeTruthy();
    expect(panes()).toHaveLength(1);
    expect(screen.queryByRole("tab", { name: /main\.go/ })).toBeNull();

    await say("connected");
    const tab = await screen.findByRole("tab", { name: /devbox/ });
    expect(tab).toBeTruthy();
    expect(screen.queryByText("Waiting for devbox")).toBeNull();
    expect(panes()).toHaveLength(1);
  });

  it("closes the waiting pane when devbox turns offline instead", async () => {
    saveShape(threePanes, localStorage);
    render(<App />);
    expect(await screen.findByText("Waiting for devbox")).toBeTruthy();

    await say("offline");
    await waitFor(() => expect(screen.queryByText("Waiting for devbox")).toBeNull());
    expect(panes()).toHaveLength(1);
    expect(screen.queryByRole("tab", { name: /devbox/ })).toBeNull();
  });

  it("with no server terminal saved, starts with one empty pane", async () => {
    saveShape(localOnly, localStorage);
    render(<App />);
    await screen.findAllByTitle("/w/a");
    expect(screen.queryByText(/^Waiting for/)).toBeNull();
    expect(panes()).toHaveLength(1);
    expect(screen.queryAllByRole("tab")).toHaveLength(0);
  });
});
