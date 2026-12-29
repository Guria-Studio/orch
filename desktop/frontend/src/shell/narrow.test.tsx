// @vitest-environment jsdom
import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Workspace } from "../api";
import { Home, HomeServers } from "./Home";
import { TaskList } from "./Main";
import { AgentMenu, AgentPicker } from "./AgentPicker";
// @ts-ignore: no Node types in this project
import { readFileSync } from "node:fs";
import { placeBeside } from "../agentPicker";
import { FitRow } from "./statusbar/FitRow";
import { StatusBar } from "./StatusBar";

// What a narrow window (900 px, both panels open) rests on: jsdom lays nothing
// out, so these hold the rules the layout depends on. A state is never inside
// a box that shortens, and what does shorten says the whole of itself on hover.

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const shortens = (e: Element, within: Element | null) => {
  for (let x: Element | null = e; x && x !== within; x = x.parentElement) if (x.classList.contains("truncate")) return true;
  return false;
};

const name = "projeto-com-um-nome-muito-comprido";
const workspace: Workspace = { root: "/code/x", name, project: { project_id: "x", project_name: name, root: "/code/x", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] } };
const chat = { id: "c1", title: "Ajustar a tela de login para mostrar o erro abaixo do campo", busy: false };

describe("Home in a narrow window", () => {
  it("never shortens the engine's state, and names what it does shorten", async () => {
    const now = { run: { status: "live" }, working: [{ task_id: "T-1", title: "Criar a tela de login com recuperação de senha", provider: "claude", model: "sonnet", attempt: 1, max_attempts: 0, started_at: "", stalled: false }] };
    vi.stubGlobal("fetch", async (url: string) => ({ ok: url.endsWith("/now"), json: async () => now }));
    render(<Home workspaces={[workspace]} conversations={[chat] as never} chatOrder={["c1"]} onInit={vi.fn()} onOpenFolder={vi.fn()} onOpenTask={vi.fn()} onOpenChat={vi.fn()} />);
    const running = await screen.findByText("running");
    const row = running.closest("li")!;
    expect(shortens(running, row)).toBe(false);
    expect(row.className).toContain("flex-wrap");
    expect(screen.getByText("Criar a tela de login com recuperação de senha").title).toContain("recuperação de senha");
    expect(screen.getByText(chat.title).closest("button")!.title).toBe(chat.title);
  });

  // jsdom lays nothing out: what holds the alignment is the shape of a row.
  // The icon stands alone; what follows wraps inside the box beside it, so a
  // second line starts under the project's name.
  it("wraps a row's text under the project's name, with the reason and the title as one block", async () => {
    const now = {
      attention: [{ task_id: "T-3", title: "Enviar o e-mail de boas-vindas", reason: "Falta a chave do serviço", blocked_at: "" }],
      working: [{ task_id: "T-4", title: "Criar a tela", provider: "claude", model: "sonnet", attempt: 1, max_attempts: 0, started_at: "", stalled: false }],
    };
    vi.stubGlobal("fetch", async (url: string) => ({ ok: url.endsWith("/now"), json: async () => now }));
    render(<Home workspaces={[workspace]} conversations={[]} chatOrder={[]} onInit={vi.fn()} onOpenFolder={vi.fn()} onOpenTask={vi.fn()} onOpenChat={vi.fn()} />);
    for (const [task, first, last] of [["T-3", "blocked: Falta a chave do serviço", "Enviar o e-mail de boas-vindas"], ["T-4", "Criar a tela", "attempt 1"]]) {
      const row = (await screen.findByText(task)).closest("button")!;
      expect(row.className).not.toContain("flex-wrap");
      expect(row.children).toHaveLength(2);
      expect(row.firstElementChild!.tagName.toLowerCase()).toBe("svg");
      const text = row.lastElementChild!;
      // Project and task are as wide as the longest one, the same on every row.
      expect(row.closest("ul")!.className).toContain("grid-cols-[auto_fit-content(6rem)_fit-content(4rem)_minmax(0,1fr)]");
      for (const track of [row.closest("li")!, row, text]) expect(track.className).toContain("grid-cols-subgrid");
      for (const cell of [text.children[0], text.children[1]]) expect(cell.className).not.toMatch(/(^| )w-\d/);
      // Narrow, the block takes a line of its own, under the project's name.
      expect(screen.getByText(first, { exact: false }).parentElement!.className).toContain("@max-[340px]:col-span-3");
      const block = screen.getByText(first, { exact: false }).parentElement!;
      expect(block).toBe(screen.getByText(last, { exact: false }).parentElement);
      expect(block.parentElement).toBe(text);
      // Only a working row's block wraps again: nothing of its facts is lost.
      expect(block.className.includes("flex-wrap")).toBe(task === "T-4");
      expect(row.closest("ul")!.className).toContain("minmax(0,1fr)");
    }
  });

  it("never shortens a server's state", () => {
    render(<HomeServers servers={[{ id: "a", name: "servidor-de-testes-antigo", target: "demo@old.example.com", state: "offline", step: "" } as never]} onConnect={vi.fn()} onManage={vi.fn()} onAdd={vi.fn()} />);
    const row = screen.getByRole("listitem");
    expect(shortens(within(row).getByText("Offline"), row)).toBe(false);
    expect(row.className).toContain("flex-wrap");
    expect(within(row).getByText("servidor-de-testes-antigo").title).toContain("servidor-de-testes-antigo");
  });
});

describe("the agent picker of a new conversation", () => {
  it("is never wider than the pane it opens in", () => {
    const { container } = render(<AgentPicker root="" defaultSpec="" onClose={vi.fn()} onChat={vi.fn()} />);
    expect((container.firstElementChild as HTMLElement).className).toContain("max-w-[calc(100%-1rem)]");
  });
});

describe("the status bar", () => {
  it("gives no room, nor a gap, to an update notice with nothing to say", () => {
    const Nothing = () => null;
    const { container } = render(<FitRow items={{ update: <Nothing />, projects: <span>2 projects</span> }} />);
    const empty = [...container.querySelectorAll("[data-fit-row] > span")].find((e) => e.childNodes.length === 0)!;
    expect(empty.className).toContain("empty:hidden");
  });
});

describe("the models submenu of the agent picker", () => {
  const view = { width: 900, height: 560 };
  const size = { width: 256, height: 400 };

  it("opens beside the menu, on the side asked for when it fits there", () => {
    expect(placeBeside({ left: 345, right: 555, top: 100 }, size, view, "right")).toMatchObject({ left: 563, top: 100 });
    expect(placeBeside({ left: 600, right: 810, top: 100 }, size, view, "right")).toMatchObject({ left: 336 });
  });

  it("stays whole inside the window", () => {
    expect(placeBeside({ left: 345, right: 555, top: 400 }, size, view, "right")).toMatchObject({ top: 152, maxHeight: 544 });
    // Room on neither side: over the menu, still inside.
    expect(placeBeside({ left: 100, right: 420, top: 10 }, size, { width: 500, height: 300 }, "right")).toEqual({ left: 236, top: 8, maxHeight: 284 });
  });
});

describe("Home's servers in a narrow window", () => {
  const server = { id: "a", name: "build.example.com", target: "demo@build.example.com", state: "connected", step: "" };
  const mount = () => render(<HomeServers servers={[server as never]} onConnect={vi.fn()} onManage={vi.fn()} onAdd={vi.fn()} />);

  it("keeps each action of the title whole", () => {
    mount();
    for (const name of ["Add server", "Manage"]) expect(screen.getByRole("button", { name }).className).toContain("whitespace-nowrap");
    const actions = screen.getByRole("button", { name: "Add server" }).parentElement!;
    expect(actions.contains(screen.getByRole("button", { name: "Manage" }))).toBe(true);
    expect(actions.parentElement!.className).toContain("flex-wrap");
  });

  it("puts a state that moves to a second line under the name, not under the dot", () => {
    mount();
    const lines = screen.getByText("Connected").parentElement!;
    expect(lines).toBe(screen.getByText("build.example.com").parentElement);
    expect(lines.className).toContain("flex-wrap");
    expect(lines.querySelector("[aria-hidden]")).toBeNull(); // the dot is beside the two lines
  });
});

describe("the folded notices' item", () => {
  it("is outside the row that moves things into More", async () => {
    const { toasts } = await import("../toasts");
    toasts.push({ kind: "error", text: "one" });
    toasts.setOpen(true);
    toasts.setOpen(false);
    render(<StatusBar projects={[]} root="" localTerminals={0} actions={{} as never} />);
    expect(screen.getByRole("button", { name: "1 notice" }).closest("[data-fit-row]")).toBeNull();
    toasts.clear();
  });
});

describe("text cut with room to spare", () => {
  const agent = { id: "claude", name: "Claude Code", via: "claude-agent-acp", terminal: true, chatError: "" };
  const p = { agents: [agent], rows: [agent], active: 0, setActive: vi.fn(), agent, open: false, setOpen: vi.fn(), model: "", effort: "", prompt: "", setPrompt: vi.fn(), lastKnown: null };

  it("keeps an agent's name whole before its adapter and its badge", () => {
    Element.prototype.scrollIntoView = vi.fn(); // jsdom has none
    render(<AgentMenu p={p as never} defaultSpec="claude" root="/code/x" chatLabel="Use this agent" onChat={vi.fn()} onTerminal={vi.fn()} onManage={vi.fn()} />);
    const name = screen.getByText("Claude Code");
    expect(name.className).toContain("shrink-0");
    for (const other of [screen.getByText("ACP · claude-agent-acp"), screen.getByText("default")]) expect(other.className).toContain("min-w-0 truncate");
    const use = screen.getByRole("button", { name: "Use this agent" });
    expect(use.className).toContain("whitespace-nowrap");
    expect(use.parentElement!.className).toContain("flex-wrap");
  });

  it("lets saved chats share a row, and wraps them only below a readable width", async () => {
    vi.stubGlobal("fetch", async () => ({ ok: false, json: async () => ({}) }));
    render(<Home workspaces={[]} conversations={[chat] as never} chatOrder={["c1"]} onInit={vi.fn()} onOpenFolder={vi.fn()} onOpenTask={vi.fn()} onOpenChat={vi.fn()} />);
    const chip = screen.getByText(chat.title).closest("button")!;
    for (const c of ["min-w-0", "max-w-max", "flex-[1_1_9rem]"]) expect(chip.className).toContain(c);
  });

  // The tasks tab needs a whole project to draw: its classes are read.
  it("lets the tasks tab's counters, filter take another line", () => {
    const source: string = readFileSync("src/shell/Tasks.tsx", "utf8");
    expect(source).toContain("@max-[420px]:order-last @max-[420px]:basis-full");
    expect(source).toContain('className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 px-5 py-2.5"');
  });
});

describe("the agents page in a narrow pane", () => {
  const long = "projeto-com-um-nome-muito-comprido";
  const projects = [{ project_id: "p", project_name: long, tasks: [{ id: "T-1", title: "Criar a tela de login", status: "in-progress", model: "claude/sonnet", last_updated: new Date().toISOString() }] }];

  // jsdom lays nothing out: what keeps the row inside its pane is its shape.
  it("shares the rows' columns and puts the rest under the title", () => {
    render(<TaskList projects={projects as never} running onSelect={vi.fn()} />);
    const title = screen.getByText("Criar a tela de login");
    const row = title.closest("button")!;
    expect(row.closest("ul")!.className).toContain("grid-cols-[auto_fit-content(5rem)_minmax(0,1fr)_auto]");
    for (const track of [row.closest("li")!, row]) expect(track.className).toContain("grid-cols-subgrid");
    const rest = screen.getByText(long).parentElement!;
    for (const c of ["@max-[340px]:col-start-3", "@max-[340px]:flex-wrap"]) expect(rest.className).toContain(c);
    for (const text of ["T-1", "Criar a tela de login", long]) expect(screen.getByText(text).title).toBe(text);
    expect(screen.getByText("claude/sonnet").closest("[title]")!.getAttribute("title")).toBe("claude/sonnet");
  });
});
