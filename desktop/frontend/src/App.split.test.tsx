// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The middle split in two (panes.ts) in the assembled window: both panes draw
// their tabs, and a terminal moved from one pane to the other keeps its view
// and its shell: Terminals.Open once, Terminals.Close never, the same box.
// Every bound service is a stub that records its calls (h.calls); xterm.js
// is stubbed as in shell/Terminal.test.tsx.

const h = vi.hoisted(() => {
  const calls: { service: string; method: string; args: unknown[] }[] = [];
  const answers: Record<string, (...args: unknown[]) => unknown> = {};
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
  return { calls, answers, module };
});

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.module(""));
vi.mock("@wailsio/runtime", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => {}, Off: () => {}, Emit: () => Promise.resolve() },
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

const project = { project_id: "a", project_name: "Alpha", root: "/w/a", available: true, in_progress: 0, blocked: 0, done: 0 };

beforeEach(() => {
  localStorage.clear();
  Object.assign(h.answers, {
    "Servers.List": () => [],
    "Servers.Folders": () => [],
    "Servers.Tabs": () => [],
    "Projects.Prefs": () => ({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] }),
    "Files.Capabilities": () => ({ reveal: false, trash: false, apps: [] }),
    "ChatService.Saved": () => [],
    "ChatService.ConnectedAgents": () => [],
    "Terminals.Open": () => "pty-1",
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
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

const callsOf = (service: string, method: string) => h.calls.filter((c) => c.service === service && c.method === method);
const key = (k: string, mods: Partial<KeyboardEventInit> = {}) => act(() => void fireEvent.keyDown(window, { key: k, ...mods }));
const splitKey = () => key("\\", { metaKey: true, code: "Backslash" });
const strip = (name: string) => screen.getByRole("tablist", { name });
const pane = (name: string) => screen.getByRole("region", { name });
const titles = (name: string) => within(strip(name)).getAllByRole("tab").map((t) => t.title);
const terminalBox = () => document.querySelector<HTMLElement>('[data-testid^="terminal-box-"]');
const menu = async (stripName: string, tab: RegExp, item: string) => {
  fireEvent.contextMenu(within(strip(stripName)).getByRole("tab", { name: tab }));
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
};

// A window with the folder Alpha, a terminal (⌘T) and a browser tab (⇧⌘L) open, the browser active.
async function twoTabs() {
  render(<App />);
  await screen.findAllByTitle("/w/a");
  await key("t", { metaKey: true });
  await act(async () => void (await import("./shell/TerminalPane"))); // the terminal's lazy chunk
  await waitFor(() => expect(callsOf("Terminals", "Open")).toHaveLength(1));
  await key("L", { metaKey: true, shiftKey: true });
  expect(within(strip("Tabs")).getAllByRole("tab")).toHaveLength(2);
}

describe("the split middle", () => {
  it("⌘\\ moves the active tab to a right pane; both panes draw their tabs; Close split on the right merges them", async () => {
    await twoTabs();
    await splitKey();
    expect(titles("Left pane")).toEqual(["Terminal · Alpha"]);
    expect(titles("Right pane")).toEqual(["New tab"]);
    // The panes and the terminal box are placed from the same rects.
    expect(pane("Left pane").style.left).toBe("0%");
    expect(pane("Left pane").style.width).toBe("50%");
    expect(pane("Right pane").style.left).toBe("50%");
    expect(terminalBox()?.style.left).toBe("0%");
    expect(terminalBox()?.style.width).toBe("50%");

    // The divider: a vertical separator at the boundary.
    const divider = screen.getByRole("separator", { name: "Resize the panes" });
    expect(divider.getAttribute("aria-orientation")).toBe("vertical");
    expect(divider.getAttribute("aria-valuenow")).toBe("50");

    // Every strip offers Close split; the right one's merges its tabs after the left's.
    expect(within(pane("Left pane")).getByRole("button", { name: "Close split" })).toBeTruthy();
    fireEvent.click(within(pane("Right pane")).getByRole("button", { name: "Close split" }));
    expect(screen.queryByRole("tablist", { name: "Right pane" })).toBeNull();
    expect(titles("Tabs")).toEqual(["Terminal · Alpha", "New tab"]);
    expect(screen.queryByRole("button", { name: "Close split" })).toBeNull();
    expect(screen.queryByRole("separator", { name: "Resize the panes" })).toBeNull();
  });

  it("with one tab, the split keeps it on the left and opens a New Tab page on the right", async () => {
    render(<App />);
    await screen.findAllByTitle("/w/a");
    await key("L", { metaKey: true, shiftKey: true });
    fireEvent.click(screen.getByRole("button", { name: /^Split right/ }));
    expect(within(strip("Left pane")).getAllByRole("tab")).toHaveLength(1);
    expect(within(strip("Right pane")).getAllByRole("tab").map((t) => t.title)).toEqual(["New tab"]);
  });

  it("a terminal moved with Move to next pane keeps its view and its shell, and dragged back folds the right pane", async () => {
    await twoTabs();
    const box = terminalBox();
    expect(box).toBeTruthy();

    // Move to next pane, from the tab's context menu: with one pane the middle splits.
    await menu("Tabs", /Terminal/, "Move to next pane");
    expect(titles("Right pane")).toEqual(["Terminal · Alpha"]);
    expect(within(strip("Left pane")).getAllByRole("tab")).toHaveLength(1);
    expect(terminalBox()).toBe(box);
    expect(terminalBox()?.style.left).toBe("50%");
    expect(terminalBox()?.className).not.toContain("invisible");

    // Dragged back onto the left strip: the right pane is left empty and folds.
    const data = new Map<string, string>();
    const dataTransfer = { types: [] as string[], setData: (t: string, v: string) => (data.set(t, v), dataTransfer.types.push(t)), getData: (t: string) => data.get(t) ?? "", effectAllowed: "" };
    fireEvent.dragStart(within(strip("Right pane")).getByRole("tab", { name: /Terminal/ }), { dataTransfer });
    fireEvent.dragOver(strip("Left pane"), { dataTransfer });
    fireEvent.drop(strip("Left pane"), { dataTransfer });
    expect(screen.queryByRole("tablist", { name: "Right pane" })).toBeNull();
    expect(within(strip("Tabs")).getAllByRole("tab")).toHaveLength(2);
    expect(terminalBox()).toBe(box);
    expect(terminalBox()?.style.left).toBe("0%");
    expect(terminalBox()?.style.width).toBe("100%");

    // One shell all along: opened once, never closed, the same view.
    expect(callsOf("Terminals", "Open")).toHaveLength(1);
    expect(callsOf("Terminals", "Close")).toHaveLength(0);

    // Closing its tab still ends it.
    fireEvent.click(screen.getByRole("button", { name: "Close Terminal · Alpha" }));
    await waitFor(() => expect(callsOf("Terminals", "Close").map((c) => c.args[0])).toEqual(["pty-1"]));
  });

  it("⌘\\ ⌘\\ gives three panes named Pane n of 3, two dividers; Close split on the third returns its tabs to the second", async () => {
    await twoTabs();
    await splitKey();
    await splitKey();
    expect(titles("Pane 1 of 3")).toEqual(["Terminal · Alpha"]);
    expect(titles("Pane 2 of 3")).toEqual(["New tab"]);
    expect(titles("Pane 3 of 3")).toEqual(["New tab"]);
    expect(pane("Pane 3 of 3")).toBeTruthy();
    expect(screen.getAllByRole("separator", { name: "Resize the panes" })).toHaveLength(2);

    fireEvent.click(within(pane("Pane 3 of 3")).getByRole("button", { name: "Close split" }));
    expect(titles("Left pane")).toEqual(["Terminal · Alpha"]);
    expect(titles("Right pane")).toEqual(["New tab", "New tab"]);
  });

  it("Split down on a tab gives a Top pane and a Bottom pane; a terminal below sits over the bottom half", async () => {
    await twoTabs();
    await menu("Tabs", /Terminal/, "Split down");
    expect(titles("Top pane")).toEqual(["New tab"]);
    expect(titles("Bottom pane")).toEqual(["Terminal · Alpha"]);
    expect(pane("Bottom pane").style.top).toBe("50%");
    expect(terminalBox()?.style.top).toBe("50%");
    expect(terminalBox()?.style.height).toBe("50%");
    expect(terminalBox()?.className).not.toContain("invisible");
    const divider = screen.getByRole("separator", { name: "Resize the panes" });
    expect(divider.getAttribute("aria-orientation")).toBe("horizontal");
  });
});
