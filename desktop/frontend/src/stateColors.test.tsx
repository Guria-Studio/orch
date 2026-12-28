// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { STATE } from "./stateColors";
import { AgentGlyphs } from "./shell/AgentGlyphs";
import { AgentsPanel } from "./shell/AgentsPanel";
import { StatusDot } from "./shell/bits";
import { Home } from "./shell/Home";
// @ts-ignore: no Node types in this project
import { readFileSync } from "node:fs";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const has = (e: Element, classes: string) => classes.split(" ").every((c) => e.getAttribute("class")!.split(/\s+/).includes(c));

describe("one colour per state", () => {
  it("is yellow for running, green for done, red for blocked and the board's sky for CI", () => {
    expect([STATE["in-progress"].dot, STATE.done.dot, STATE.blocked.dot, STATE.ci.dot]).toEqual(["bg-yellow-500", "bg-emerald-500", "bg-red-500", "bg-sky-500"]);
  });

  it("colours a task's dot, a sidebar agent's ring and the rail list's mark", () => {
    const { container } = render(<StatusDot status="in-progress" />);
    expect(has(container.querySelector(".rounded-full")!, STATE["in-progress"].dot)).toBe(true);
    cleanup();
    const glyph = render(<AgentGlyphs agents={[{ key: "a", kind: "chat", label: "x", brand: "claude", working: true } as never]} />);
    expect(has(glyph.container.querySelector("[data-ring]")!, STATE["in-progress"].spin)).toBe(true);
    cleanup();
    const panel = render(<AgentsPanel counters={{ working: 2, waiting: 0 }} onOpen={vi.fn()} />);
    expect(has(panel.container.querySelector("svg")!, STATE["in-progress"].text)).toBe(true);
  });

  it("colours Home's running project and working task", async () => {
    const now = { run: { status: "live" }, working: [{ task_id: "T-1", title: "Criar a tela", provider: "claude", model: "sonnet", attempt: 1, max_attempts: 0, started_at: "", stalled: false }] };
    vi.stubGlobal("fetch", async (url: string) => ({ ok: url.endsWith("/now"), json: async () => now }));
    const workspace = { root: "/code/x", name: "x", project: { project_id: "x", project_name: "x", root: "/code/x", available: true, in_progress: 1, blocked: 0, done: 0, tasks: [] } };
    render(<Home workspaces={[workspace as never]} conversations={[]} chatOrder={[]} onInit={vi.fn()} onOpenFolder={vi.fn()} onOpenTask={vi.fn()} onOpenChat={vi.fn()} />);
    expect(has((await screen.findByText("running")).querySelector("[aria-hidden]")!, STATE["in-progress"].text)).toBe(true);
    const row = screen.getByText("T-1").closest("button")!;
    expect(has(row.querySelector("svg")!, STATE["in-progress"].text)).toBe(true);
  });

  // The screens whose states need a whole app around them to draw: each takes
  // its colour from the one table, and writes none of its own.
  const screens: [string, string[]][] = [
    ["shell/RunPanel.tsx", ['STATE["in-progress"].text']],
    ["shell/TaskPage.tsx", ['STATE["in-progress"].dot', "STATE.blocked.box", "STATE.blocked.text", "STATE.ci.text"]],
    ["shell/TaskActivity.tsx", ['STATE["in-progress"].dot', 'STATE["in-progress"].text']],
    ["shell/StatusBar.tsx", ['STATE["in-progress"].dot']],
    ["shell/TabBar.tsx", ['STATE["in-progress"].dot']],
    ["shell/CheckoutChats.tsx", ['STATE["in-progress"].dot']],
    ["shell/Home.tsx", ['STATE["in-progress"].dot']],
    ["shell/Tasks.tsx", ["STATE[task.status]", "STATE.ci.border"]],
    ["shell/graph/TaskGraph.tsx", ["STATE[task.status]"]],
    ["shell/Delivery.tsx", ["STATE_COLOR.ci.text"]],
  ];
  it.each(screens)("is what %s uses", (file, uses) => {
    const source: string = readFileSync(`src/${file}`, "utf8");
    for (const use of uses) expect(source).toContain(use);
    expect(source).not.toMatch(/(bg|border|text)-yellow-\d+(\/\d+)? animate-pulse|animate-pulse [^"`]*(yellow|emerald)/);
  });

  it("writes no running colour outside the table", () => {
    for (const [file] of screens) expect(readFileSync(`src/${file}`, "utf8")).not.toContain("rounded-full bg-emerald-500");
  });
});
