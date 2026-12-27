// @vitest-environment jsdom
import { act, cleanup, createEvent, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// Dropping a tab on a pane's edge in the assembled window (the drop layer,
// F20.2): the pane splits toward the edge and the tab moves to the new pane,
// terminals included, which keep their view and their shell. The middle is
// 1200 × 1000 px (jsdom has no layout; the stub gives every element that size).
// Every bound service is a stub that records its calls, xterm.js is stubbed as
// in App.split.test.tsx.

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
const BOX = { w: 1200, h: 1000 };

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
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
    left: 0, top: 0, right: BOX.w, bottom: BOX.h, width: BOX.w, height: BOX.h, x: 0, y: 0, toJSON: () => ({}),
  });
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
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  h.calls.length = 0;
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

const callsOf = (service: string, method: string) => h.calls.filter((c) => c.service === service && c.method === method);
const key = (k: string, mods: Partial<KeyboardEventInit> = {}) => act(() => void fireEvent.keyDown(window, { key: k, ...mods }));
const terminalBox = () => document.querySelector<HTMLElement>('[data-testid^="terminal-box-"]');
const panes = () => Array.from(document.querySelectorAll<HTMLElement>("main > div > section"));
const pct = (s: string) => parseFloat(s);
/** The pane whose top-left corner is at (left %, top %). */
const paneAt = (left: number, top: number) => {
  const p = panes().find((s) => pct(s.style.left) === left && pct(s.style.top) === top);
  if (!p) throw new Error(`no pane at ${left}%, ${top}%: ${panes().map((s) => `${s.style.left},${s.style.top}`).join(" | ")}`);
  return p;
};
const tabsOf = (pane: HTMLElement) => within(pane).getAllByRole("tab");

/** Drags the i-th tab of a pane and drops it 10 px inside the edge of the target pane. */
function dragTo(from: HTMLElement, index: number, target: HTMLElement, edge: "left" | "right" | "top" | "bottom") {
  const data = new Map<string, string>();
  const dataTransfer = { types: [] as string[], dropEffect: "", effectAllowed: "", setData: (t: string, v: string) => (data.set(t, v), dataTransfer.types.push(t)), getData: (t: string) => data.get(t) ?? "" };
  fireEvent.dragStart(tabsOf(from)[index], { dataTransfer });
  const x0 = (pct(target.style.left) / 100) * BOX.w;
  const y0 = (pct(target.style.top) / 100) * BOX.h;
  const w = (pct(target.style.width) / 100) * BOX.w;
  const h = (pct(target.style.height) / 100) * BOX.h;
  const at = { left: [x0 + 10, y0 + h / 2], right: [x0 + w - 10, y0 + h / 2], top: [x0 + w / 2, y0 + 60], bottom: [x0 + w / 2, y0 + h - 10] }[edge];
  const layer = screen.getByTestId("pane-drop-layer");
  for (const type of ["dragOver", "drop"] as const) {
    const ev = createEvent[type](layer, { dataTransfer });
    Object.defineProperty(ev, "clientX", { value: at[0] });
    Object.defineProperty(ev, "clientY", { value: at[1] });
    fireEvent(layer, ev);
  }
}

async function open(browsers: number, terminal: boolean) {
  render(<App />);
  await screen.findAllByTitle("/w/a");
  if (terminal) {
    await key("t", { metaKey: true });
    await act(async () => void (await import("./shell/TerminalPane"))); // the terminal's lazy chunk
    await waitFor(() => expect(callsOf("Terminals", "Open")).toHaveLength(1));
  }
  for (let i = 0; i < browsers; i++) await key("L", { metaKey: true, shiftKey: true });
}

describe("dropping a tab on a pane's edge", () => {
  it("a terminal dropped on the bottom edge leaves the pane above and a new focused pane below, with the same terminal element", async () => {
    await open(1, true);
    const box = terminalBox();
    expect(box).toBeTruthy();
    const only = panes()[0];
    expect(screen.queryByTestId("pane-drop-layer")).toBeNull();

    const terminalIndex = tabsOf(only).findIndex((t) => /Terminal/.test(t.title));
    dragTo(only, terminalIndex, only, "bottom");

    expect(panes()).toHaveLength(2);
    const top = paneAt(0, 0);
    const bottom = paneAt(0, 50);
    expect(tabsOf(top).map((t) => t.title)).toEqual(["New tab"]);
    expect(tabsOf(bottom).map((t) => t.title)).toEqual(["Terminal · Alpha"]);
    expect(bottom.getAttribute("data-focused")).toBe("true");
    expect(top.getAttribute("data-focused")).toBe("false");
    // The layer is gone, and the shell is the one it was: one view, one box, opened once.
    expect(screen.queryByTestId("pane-drop-layer")).toBeNull();
    expect(terminalBox()).toBe(box);
    expect(terminalBox()?.style.top).toBe("50%");
    expect(terminalBox()?.style.height).toBe("50%");
    expect(callsOf("Terminals", "Open")).toHaveLength(1);
    expect(callsOf("Terminals", "Close")).toHaveLength(0);
  });

  it("three drops build a 2 × 2 grid and a fourth splits the bottom-right pane down", async () => {
    await open(5, false);
    // Five tabs in one pane. A lone tab cannot split its own pane, so each drop takes one from the left pane.
    dragTo(panes()[0], 4, paneAt(0, 0), "right"); // [t1 t2 t3 t4] | [t5]
    expect(panes()).toHaveLength(2);
    dragTo(paneAt(0, 0), 3, paneAt(0, 0), "bottom"); // the left column: [t1 t2 t3] over [t4]
    expect(panes()).toHaveLength(3);
    dragTo(paneAt(0, 0), 2, paneAt(50, 0), "bottom"); // the right column: [t5] over [t3]
    expect(panes()).toHaveLength(4);
    expect(panes().map((p) => `${p.style.left} ${p.style.top} ${p.style.width} ${p.style.height}`).sort()).toEqual([
      "0% 0% 50% 50%",
      "0% 50% 50% 50%",
      "50% 0% 50% 50%",
      "50% 50% 50% 50%",
    ]);

    // The fifth: a tab onto the bottom-right pane's lower edge splits it down. Its parent is
    // a column already, so the new pane joins it as a sibling and the column's three are equal (D15).
    const bottomRight = paneAt(50, 50);
    dragTo(paneAt(0, 0), 1, bottomRight, "bottom");
    expect(panes()).toHaveLength(5);
    const column = panes().filter((p) => pct(p.style.left) === 50);
    expect(column.map((p) => Math.round(pct(p.style.top)))).toEqual([0, 33, 67]);
    expect(column.map((p) => Math.round(pct(p.style.height)))).toEqual([33, 33, 33]);
    expect(column[2]).not.toBe(bottomRight);
    expect(tabsOf(column[2])).toHaveLength(1);
    expect(column[2].getAttribute("data-focused")).toBe("true");
  });
});
