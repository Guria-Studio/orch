// @vitest-environment jsdom
import { act, cleanup, createEvent, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The app's shortcuts while a modal is open: they do nothing behind it. The
// quit question is Root's, the file conflict one has a React root of its own.
// Every bound service is a stub, as in App.crash.test.tsx.

const h = vi.hoisted(() => {
  const answers: Record<string, (...args: unknown[]) => unknown> = {};
  const handlers: Record<string, Set<(e: { data: unknown }) => void>> = {};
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
  return { answers, handlers, module };
});

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.module(""));
vi.mock("@wailsio/runtime", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, f: (e: { data: unknown }) => void) => {
      (h.handlers[name] ??= new Set()).add(f);
      return () => void h.handlers[name].delete(f);
    },
    Off: () => {},
    Emit: () => Promise.resolve(),
  },
  Call: { ByName: () => Promise.resolve(null) },
  Browser: { OpenURL: () => Promise.resolve() },
  Clipboard: { SetText: () => Promise.resolve(), Text: () => Promise.resolve("") },
}));
vi.mock("./shell/Terminal", () => ({ prefetchTerminal: () => {}, TerminalView: () => <p>the terminal</p> }));

const project = { project_id: "a", project_name: "Alpha", root: "/w/a", available: true, in_progress: 0, blocked: 0, done: 0 };

import { trustPrompt } from "./agentTrust";
import { quitStore } from "./quit";
import { Root } from "./Root";
import { askConflicts } from "./shell/files/ConflictDialog";
import { RunTrustPrompt } from "./shell/RunTrustPrompt";

beforeEach(() => {
  localStorage.clear();
  Object.assign(h.answers, {
    "Drafts.List": () => ({ drafts: [], movedTo: "" }),
    "Servers.List": () => [],
    "Servers.Folders": () => [],
    "Servers.Tabs": () => [],
    "Projects.Prefs": () => ({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] }),
    "Files.Capabilities": () => ({ reveal: false, trash: false, apps: [] }),
    "Files.Paths": () => ({ paths: [], truncated: false }),
    "Search.Paths": () => ({ paths: [], truncated: false }),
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
  act(() => quitStore.answer(false)); // the store outlives the window
  cleanup();
  vi.unstubAllGlobals();
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

// Pressed where the focus is, as a real key is. Says whether the page took it:
// a ⌘W it leaves reaches the File menu's Close, which hides the window.
async function press(key: string, mods: Partial<KeyboardEventInit> = { metaKey: true }): Promise<boolean> {
  const on = document.activeElement ?? document.body;
  const e = createEvent.keyDown(on, { key, ...mods });
  await act(async () => void fireEvent(on, e));
  return e.defaultPrevented;
}
const tabs = () => document.querySelectorAll('[role="tablist"][aria-label="Tabs"] [role="tab"]').length;

let round = 0; // the store ignores one that is not newer
async function askToQuit() {
  await act(async () => h.handlers["quit-asked"].forEach((f) => f({ data: { round: ++round, files: [], chats: [{ agent: "claude", folder: "/w/a" }] } })));
  return screen.findByRole("alertdialog", { name: "Quit orch?" });
}

async function start() {
  await act(async () => void render(<Root />));
  await screen.findAllByTitle("/w/a");
}
async function startWithTerminal() {
  await start();
  await press("t");
  expect(tabs()).toBe(1);
}

describe("the app's shortcuts behind a modal", () => {
  it("⌘W leaves the terminal under the quit question, and closes it once that is answered", async () => {
    await startWithTerminal();
    await askToQuit();
    expect(await press("w")).toBe(true);
    expect(tabs()).toBe(1);
    expect(screen.getByText("the terminal")).toBeTruthy();

    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Cancel" })));
    expect(await press("w")).toBe(true);
    expect(tabs()).toBe(0);
  });

  it("⌘W with no tab does not reach the menu's Close, which would hide the question", async () => {
    await start();
    expect(await press("w")).toBe(false); // with no question it hides the window
    await askToQuit();
    expect(await press("w")).toBe(true);
  });

  it("no other one opens, moves or focuses anything", async () => {
    await startWithTerminal();
    const dialog = await askToQuit();
    const before = document.body.innerHTML; // compared as one value: a diff of it takes seconds
    for (const k of ["p", "t", "n", "o", "b", "k", ",", "\\"]) await press(k);
    for (const k of ["F", "A", "L", "T", "["]) await press(k, { metaKey: true, shiftKey: true });
    await press("b", { metaKey: true, altKey: true });
    await press("`", { ctrlKey: true });
    await act(async () => void (await new Promise((r) => setTimeout(r, 20)))); // ⌘K focuses from a timer
    expect(document.body.innerHTML === before).toBe(true);
    expect(dialog.contains(document.activeElement)).toBe(true);
  });

  it("⌘W leaves the tab under the file conflict dialog", async () => {
    await startWithTerminal();
    let answer!: ReturnType<typeof askConflicts>;
    await act(async () => void (answer = askConflicts([{ item: "a.txt", existing: "docs/a.txt", itemDir: false, existingDir: false }], false)));
    const skip = await screen.findByRole("button", { name: "Skip" });
    expect(await press("w")).toBe(true);
    expect(tabs()).toBe(1);
    await act(async () => fireEvent.click(skip));
    expect(await answer).toEqual({ "a.txt": "skip" });
  });

  it("⌘W leaves the tab under the agent-trust question", async () => {
    await startWithTerminal();
    let answer!: Promise<boolean>;
    await act(async () => void (answer = trustPrompt.ask({ folder: "/w/a", agent: "x", command: "x --acp", files: [], shadows: "" })));
    const taken = await press("w");
    const left = tabs();
    await act(async () => trustPrompt.answer(false)); // before the checks: the store outlives the window
    expect(await answer).toBe(false);
    expect([taken, left]).toEqual([true, 1]);
  });

  it("⌘W leaves the tab under the question about a run's commands", async () => {
    await startWithTerminal();
    render(<RunTrustPrompt question={{ folder: "/w/a", hash: "h", commands: [{ key: "verify.test", command: "make test" }] }} where="on this Mac" onAnswer={() => {}} />);
    expect(await press("w")).toBe(true);
    expect(tabs()).toBe(1);
  });
});
