// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// A tab whose folder is no longer added to orch (#980), in the assembled
// window: it says so and adds it again with one click, instead of asking the
// Go side about a folder it refuses. Every bound service is a stub that
// records its calls (as in App.remoteChat.test.tsx); the editor and xterm.js
// are stubbed too.

const SID = "ab12cd34";
const FAR = `remote://${SID}/srv/far`;

const h = vi.hoisted(() => {
  const calls: { service: string; method: string; args: unknown[] }[] = [];
  const answers: Record<string, (...args: unknown[]) => unknown> = {};
  const service = (name: string) =>
    new Proxy(
      {},
      {
        get: (_, method) => {
          if (typeof method !== "string" || method === "then") return undefined;
          return async (...args: unknown[]) => {
            calls.push({ service: name, method, args });
            return answers[`${name}.${method}`]?.(...args) ?? null;
          };
        },
      },
    );
  const module = (prefix: string) =>
    new Proxy({}, { has: () => true, get: (_, k) => (typeof k === "string" && k !== "then" ? service(prefix + k) : undefined) });
  const listeners = new Map<string, (ev: { data: unknown }) => void>();
  const emit = (name: string, data: unknown) => listeners.get(name)?.({ data });
  return { calls, answers, module, listeners, emit };
});

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.module(""));
vi.mock("@wailsio/runtime", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: (name: string, fn: (ev: { data: unknown }) => void) => (h.listeners.set(name, fn), () => {}), Off: () => {}, Emit: () => Promise.resolve() },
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
// Monaco's editor as a textarea that keeps its draft as FileEditor does.
vi.mock("./shell/FileEditor", async () => {
  const { keepDraft, openingText } = await import("./editor");
  return {
    default: ({ root, path, file }: { root: string; path: string; file: { text: string; version: string } }) => {
      const key = `file:${root}:${path}`;
      return <textarea aria-label="editor" defaultValue={openingText(key, file.text)} onChange={(e) => keepDraft(key, { root, path, text: e.target.value, base: file.version })} />;
    },
  };
});

import App from "./App";
import { dirtyKeys, draftOf, dropDraft } from "./editor";
import { toasts } from "./toasts";

const TITLE = "This folder is no longer added to orch";
const NOT_FOUND = "This folder was not found";
const server = (state = "connected") => ({ id: SID, name: "devbox", target: "me@devbox", state, step: "", progress: 0, lastContact: "", os: "linux", arch: "amd64", home: "/home/me" });
const chat = (folder: string, more = {}) => ({ id: "c1", folder, agent: "claude", agentName: "Claude", sessionId: "s", title: "Earlier", createdAt: "2026-12-20T10:00:00Z", items: [{ kind: "user", text: "earlier question", at: 1 }], ...more });

const project = { project_id: "a", project_name: "Alpha", root: "/w/a", available: true, in_progress: 0, blocked: 0, done: 0 };
const task = { id: "T1", phase: 1, title: "Parser", description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "2026-12-20T10:00:00Z" };

// What the Go side knows: the folders in desktop.json, here and on the server.
let local: string[] = [];
let remote: string[] = [];
let away: string[] = []; // saved, but not there: its drive is not connected
let served: string[] = []; // what the portfolio opened
let portfolioFails = false;
let asProject = false; // /w/a is an orch project, with one task

beforeEach(() => {
  local = ["/w/a", "/w/b"];
  remote = [];
  away = [];
  served = local;
  portfolioFails = false;
  asProject = false;
  localStorage.clear();
  const known = (root: unknown) => {
    if (![...served, ...remote.map((p) => `remote://${SID}${p}`)].includes(String(root))) throw new Error(`${String(root)} is not one of the folders added to orch`);
  };
  Object.assign(h.answers, {
    "Servers.List": () => [server()],
    "Servers.Folders": () => remote.map((path) => ({ server: SID, path })),
    "Servers.Tabs": () => [],
    "Servers.AddFolder": (_id: unknown, path: unknown) => void remote.push(String(path)),
    "Projects.Prefs": () => ({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] }),
    "Projects.Status": () => ({ paths: local, error: local.length && !served.length ? "matched no directories" : undefined }),
    "Projects.SavedEntry": (path: unknown) => local.find((p) => p === path) ?? "",
    "Projects.Add": (path: unknown) => {
      if (away.includes(String(path))) throw new Error(`no folder matches ${String(path)}`);
      if (!local.includes(String(path))) local = [...local, String(path)];
      served = local.filter((p) => !away.includes(p));
    },
    "Projects.Remove": (path: unknown) => {
      local = local.filter((p) => p !== path);
      served = served.filter((p) => p !== path);
    },
    "Files.Capabilities": () => ({ reveal: false, trash: false, apps: [] }),
    "Files.List": (root: unknown) => (known(root), [{ name: "main.go", path: "main.go", dir: false }]),
    "Files.Read": (root: unknown) => (known(root), { text: "package main\n", version: "v1", size: 13, binary: false, truncated: false }),
    "Files.Worktrees": () => ({ worktrees: [], truncated: false }),
    "Git.TaskSource": () => ({ kind: "none", errorCode: "git.task_no_source" }),
    "ChatService.Saved": () => [],
    "ChatService.ConnectedAgents": () => [{ id: "claude", name: "Claude", cli: "claude", via: "PATH", launch: "npx" }],
    "ChatService.Resume": (id: unknown) => ({ id, agent: "Claude", version: "1", options: [], capabilities: {}, commands: [], resumed: true }),
  });
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const list = (roots: string[]) => new Response(JSON.stringify({ projects: [], unavailable: roots.map((root) => ({ root, reason: "no tasks.json" })) }));
      if (url === "/p/a/api/tasks") return new Response(JSON.stringify({ tasks: [task] }));
      if (url === "/api/portfolio" && asProject && served.includes("/w/a")) return new Response(JSON.stringify({ projects: [project], unavailable: [{ root: "/w/b", reason: "no tasks.json" }] }));
      if (url === "/api/portfolio" && served.length && !portfolioFails) return list(served);
      if (url === `/r/${SID}/api/portfolio`) return list(remote.map((p) => `remote://${SID}${p}`));
      return new Response("{}", { status: 503 });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  toasts.clear();
  for (const k of dirtyKeys()) dropDraft(k);
  h.calls.length = 0;
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

// The state is a lazy chunk: the test waits for it, not for findBy's second.
const stateLoaded = () => act(async () => void (await import("./shell/MissingFolder")));
const missing = () => screen.queryByRole("region", { name: TITLE }) ?? notFound();
const notFound = () => screen.queryByRole("region", { name: NOT_FOUND });
const button = (name: string | RegExp) => screen.getByRole("button", { name });
const click = (el: Element) => act(async () => void fireEvent.click(el));
const argsOf = (name: string) => h.calls.filter((c) => `${c.service}.${c.method}` === name).map((c) => c.args);
// The calls about a folder, less the footer's one quiet read of its branch.
const callsAbout = (root: string) => h.calls.filter((c) => c.args[0] === root && c.method !== "Checkout" && c.method !== "SavedEntry").map((c) => `${c.service}.${c.method}`);
const composer = () => document.querySelector<HTMLTextAreaElement>("textarea:not([aria-label=editor])")!;

// The window with the saved conversation open, from Home's list.
async function openSavedChat(saved: object) {
  h.answers["ChatService.Saved"] = () => [saved];
  render(<App />);
  await stateLoaded();
  await click((await screen.findAllByText("Earlier"))[0]);
  expect(screen.getByText("earlier question")).toBeTruthy();
}

// main.go of /w/a open in a tab, from the tree.
async function openFile() {
  render(<App />);
  await stateLoaded();
  await act(async () => void (await import("./shell/FileEditor")));
  await click(await screen.findByText("main.go"));
  return screen.findByRole<HTMLTextAreaElement>("textbox", { name: "editor" });
}

// Removes a folder where a person does: Settings > Folders.
async function removeFolder(path: string) {
  fireEvent.keyDown(window, { key: ",", metaKey: true });
  await act(async () => void (await import("./shell/Settings")));
  await click(button("Folders"));
  await click(await screen.findByRole("button", { name: `Remove ${path}` }));
  await waitFor(() => expect(local).not.toContain(path));
}

describe("a conversation saved in a folder no longer added", () => {
  it("says so, asks nothing about the folder, and goes on once it is added again", async () => {
    await openSavedChat(chat("/w/gone"));
    expect(missing()).toBeTruthy();
    // It would have to start its agent there: no message can go.
    fireEvent.change(composer(), { target: { value: "and now?" } });
    fireEvent.keyDown(composer(), { key: "Enter" });
    expect(callsAbout("/w/gone")).toEqual([]);
    expect(argsOf("ChatService.Resume")).toEqual([]);

    await click(button("Add it again"));
    expect(argsOf("Projects.Add")).toEqual([["/w/gone"]]);
    await waitFor(() => expect(missing()).toBeNull());
    expect(composer().value).toBe("and now?"); // what was typed stayed
    await act(async () => void fireEvent.keyDown(composer(), { key: "Enter" }));
    await waitFor(() => expect(argsOf("ChatService.Send")).toEqual([["c1", "and now?"]]));
  });

  it("one already running goes on without the folder: its agent is there", async () => {
    await openSavedChat(chat("/w/a"));
    const say = async (text: string) => {
      fireEvent.change(composer(), { target: { value: text } });
      await act(async () => void fireEvent.keyDown(composer(), { key: "Enter" }));
    };
    await say("first");
    await waitFor(() => expect(argsOf("ChatService.Send")).toEqual([["c1", "first"]]));
    await act(async () => h.emit("chat", { session: "c1", event: { kind: "turn_end", stopReason: "end_turn" } }));
    await removeFolder("/w/a");
    await click(screen.getByRole("tab", { name: /Earlier/ }));
    await waitFor(() => expect(missing()).toBeTruthy());
    await say("second");
    await waitFor(() => expect(argsOf("ChatService.Send")).toHaveLength(2));
    expect(argsOf("ChatService.Send")[1]).toEqual(["c1", "second"]);
    expect(argsOf("ChatService.Resume")).toHaveLength(1);
  });

  it("on a server: added again there", async () => {
    await openSavedChat(chat(FAR, { id: `${SID}:s1`, server: SID, session: "s1" }));
    expect(missing()).toBeTruthy();
    await click(button("Add it again"));
    expect(argsOf("Servers.AddFolder")).toEqual([[SID, "/srv/far"]]);
    await waitFor(() => expect(missing()).toBeNull());
  });

  it("on a server that is gone too: points to Settings > Servers, ready to add one", async () => {
    h.answers["Servers.List"] = () => [];
    await openSavedChat(chat(FAR, { id: `${SID}:s1`, server: SID, session: "s1" }));
    await click(button("Go to Servers"));
    await act(async () => void (await import("./shell/Settings")));
    expect(await screen.findByRole("dialog")).toBeTruthy();
    expect(argsOf("Servers.AddFolder")).toEqual([]);
  });

  it("is not one on a server that is only offline", async () => {
    remote = ["/srv/far"];
    h.answers["Servers.List"] = () => [server("offline")];
    await openSavedChat(chat(FAR, { id: `${SID}:s1`, server: SID, session: "s1" }));
    expect(missing()).toBeNull();
  });

  it("is not one while the list of folders cannot be read", async () => {
    portfolioFails = true;
    remote = ["/srv/far"]; // with no folder at all the window shows its landing
    await openSavedChat(chat("/w/a"));
    expect(missing()).toBeNull();
  });
});

describe("a folder removed while a file of it is open", () => {
  it("keeps the tab and its unsaved text, and brings the editor back with it", async () => {
    fireEvent.change(await openFile(), { target: { value: "package edited\n" } });
    await removeFolder("/w/a");
    const tab = screen.getByRole("tab", { name: /main\.go/ });
    h.calls.length = 0;
    await click(tab);
    expect(missing()).toBeTruthy();
    expect(screen.getByText("package edited")).toBeTruthy(); // readable meanwhile
    expect(draftOf("file:/w/a:main.go")?.text).toBe("package edited\n");
    expect(callsAbout("/w/a")).toEqual([]); // the panel, the status bar and the editor ask nothing
    expect(screen.queryByRole("alert")).toBeNull();

    await click(button("Add it again"));
    const editor = await screen.findByRole<HTMLTextAreaElement>("textbox", { name: "editor" });
    expect(editor.value).toBe("package edited\n");
    expect(missing()).toBeNull();
  });

  it("still asks before closing the tab drops that text", async () => {
    fireEvent.change(await openFile(), { target: { value: "package edited\n" } });
    await removeFolder("/w/a");
    await click(screen.getByRole("tab", { name: /main\.go/ }));
    fireEvent.keyDown(window, { key: "w", metaKey: true });
    expect(await screen.findByRole("alertdialog")).toBeTruthy();
    expect(draftOf("file:/w/a:main.go")).toBeTruthy();
  });

  it("shows it too when it was the last folder", async () => {
    local = served = ["/w/a"];
    await openFile();
    await removeFolder("/w/a");
    await click(screen.getByRole("tab", { name: /main\.go/ }));
    expect(missing()).toBeTruthy();
  });
});

// The app started with the folder's drive not connected (#980): it is saved,
// and nothing serves it.
describe("a folder still in the list that was not found", () => {
  it.each([
    ["beside a served one", ["/w/b", "/w/a"]],
    ["the only one", ["/w/a"]],
  ])("%s: says so, and works once it is back and tried again", async (_, saved) => {
    local = saved;
    away = ["/w/a"];
    served = saved.filter((p) => p !== "/w/a");
    remote = ["/srv/far"]; // with no folder at all the window shows its landing
    await openSavedChat(chat("/w/a"));
    await waitFor(() => expect(notFound()).toBeTruthy());
    expect(screen.queryByRole("region", { name: TITLE })).toBeNull();
    expect(callsAbout("/w/a")).toEqual([]);

    await click(button("Try again")); // the drive is still not there
    expect(screen.getByRole("alert").textContent).toContain("no folder matches /w/a");
    expect(notFound()).toBeTruthy();

    away = [];
    await click(button("Try again"));
    await waitFor(() => expect(missing()).toBeNull());
    expect(local).toEqual(saved); // listed once
  });
});

// Its tab names the project, which is no longer listed: the folder is the one it was in.
it("a task's page says so too when its project's folder is removed", async () => {
  asProject = true;
  render(<App />);
  await stateLoaded();
  await click(button("Tasks"));
  await click((await screen.findAllByText("Parser"))[0]);
  await removeFolder("/w/a");
  await click(screen.getByRole("tab", { name: /T1 Parser|T1/ }));
  expect(missing()).toBeTruthy();
  await click(button("Add it again"));
  expect(argsOf("Projects.Add")).toEqual([["/w/a"]]);
  await waitFor(() => expect(missing()).toBeNull());
  expect(screen.getByRole("tab", { name: "T1 Parser" })).toBeTruthy();
});

it("a message being written keeps its text when its folder is removed", async () => {
  render(<App />);
  await stateLoaded();
  await screen.findByText("main.go");
  fireEvent.keyDown(window, { key: "n", metaKey: true });
  await waitFor(() => expect(composer()).toBeTruthy());
  fireEvent.change(composer(), { target: { value: "a long prompt" } });
  // Settings beside it, so the conversation stays on screen.
  fireEvent.click(button(/split/i));
  await removeFolder("/w/a");
  await waitFor(() => expect(missing()).toBeTruthy());
  expect(composer().value).toBe("a long prompt");
  const select = screen.getByRole<HTMLSelectElement>("combobox", { name: /folder/i });
  expect(select.value).toBe("/w/a"); // not the first of the others
});

it("a saved server terminal still attaches: it goes by its session", async () => {
  h.answers["Servers.Tabs"] = () => [{ server: SID, kind: "terminal", session: "t1", title: "far", root: FAR }];
  render(<App />);
  await stateLoaded();
  await act(async () => void (await import("./shell/TerminalPane"))); // the terminal's lazy chunk
  await waitFor(() => expect(argsOf("Terminals.Attach").map((a) => a[0])).toEqual([`${SID}:t1`]));
  expect(missing()).toBeNull();
});

// Settings holds what has nothing to do with a project (updates, error
// reports): with none added it opens all the same.
it("Settings opens with no project at all, on General, and every section draws", async () => {
  local = served = [];
  h.answers["Updates.Status"] = () => ({ current: "v0.42.0" });
  render(<App />);
  await waitFor(() => expect(argsOf("Projects.Status").length).toBeGreaterThan(0));
  fireEvent.keyDown(window, { key: ",", metaKey: true });
  await act(async () => void (await import("./shell/Settings")));
  expect(await screen.findByRole("switch", { name: "Download updates automatically" })).toBeTruthy();
  const nav = screen.getByRole("heading", { name: "Settings" }).closest("nav")!;
  for (const section of [...nav.querySelectorAll("button")]) {
    await click(section);
    expect(section.getAttribute("aria-current"), section.title).toBe("page");
  }
});
