// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { LiveChat, SavedConversation } from "./models";

// The page loaded again while the app kept running (F25.3.T1): the local
// conversations the Go side still holds are taken back, not started again.
// Every bound service is a stub, as in App.remoteChat.test.tsx.

const ID = "00000000000000aa";

const h = vi.hoisted(() => {
  const calls: { service: string; method: string; args: unknown[] }[] = [];
  const answers: Record<string, (...args: unknown[]) => unknown> = {};
  const listeners = new Set<(e: { data: unknown }) => void>();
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
  return { calls, answers, listeners, module };
});

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.module(""));
vi.mock("@wailsio/runtime", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: {
    On: (name: string, f: (e: { data: unknown }) => void) => {
      if (name !== "chat") return () => {};
      h.listeners.add(f);
      return () => void h.listeners.delete(f);
    },
    Off: () => {},
    Emit: () => Promise.resolve(),
  },
  Call: { ByName: () => Promise.resolve(null) },
  Browser: { OpenURL: () => Promise.resolve() },
  Clipboard: { SetText: () => Promise.resolve(), Text: () => Promise.resolve("") },
}));

import App from "./App";
import "./shell/show/bodies"; // the cards' lazy chunk: loaded here, not inside a test's limit

const saved: SavedConversation = { id: ID, folder: "/w/a", agent: "claude", agentName: "Claude 1", sessionId: "s1", title: "Earlier", createdAt: "2026-12-20T10:00:00Z", updatedAt: "2026-12-20T10:00:00Z", items: [{ kind: "user", text: "earlier question", at: 1, end: { at: 2, reason: "end_turn" } }] as unknown as SavedConversation["items"] };
const live = (running: boolean, id = ID) =>
  ({ folder: "/w/a", agentId: "claude", running, chat: { id, agent: "Claude", version: "1", options: [], capabilities: {}, commands: [], resumed: true } }) as unknown as LiveChat;
const NOTE = /^The window was closed or reloaded during this turn/;
// The same conversation, saved with its turn still open.
const unanswered = { ...saved, items: [{ kind: "user", text: "earlier question", at: 1 }] as unknown as SavedConversation["items"] };

beforeEach(() => {
  localStorage.clear();
  Object.assign(h.answers, {
    "Servers.List": () => [],
    "Servers.Folders": () => [],
    "Servers.Tabs": () => [],
    "Projects.Prefs": () => ({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] }),
    "Projects.Status": () => ({ paths: ["/w/a"] }),
    "Projects.SavedEntry": (path: unknown) => path,
    "Files.Capabilities": () => ({ reveal: false, trash: false, apps: [] }),
    "Files.Worktrees": () => ({ worktrees: [], truncated: false }),
    "ChatService.Saved": () => [saved],
    "ChatService.ConnectedAgents": () => [{ id: "claude", name: "Claude", cli: "claude", via: "PATH", launch: "npx" }],
    "ChatService.Resume": () => live(false).chat,
  });
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) =>
      url === "/api/portfolio"
        ? new Response(JSON.stringify({ projects: [], unavailable: [{ root: "/w/a", reason: "no tasks.json" }] }))
        : new Response("{}", { status: 503 }),
    ),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  h.calls.length = 0;
  h.listeners.clear();
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

const argsOf = (name: string) => h.calls.filter((c) => `${c.service}.${c.method}` === name).map((c) => c.args);
const start = () => act(async () => void render(<App />));
const show = async (title: string) => fireEvent.click((await screen.findAllByText(title))[0]);
const composer = () =>
  waitFor(() => {
    const el = document.querySelector<HTMLTextAreaElement>("textarea:not([disabled])");
    if (!el) throw new Error("no composer yet");
    return el;
  });
const say = async (text: string) => {
  const box = await composer();
  fireEvent.change(box, { target: { value: text } });
  await act(async () => fireEvent.keyDown(box, { key: "Enter" }));
};
const working = () => screen.queryByRole("button", { name: "Stop" });

describe("after the page was reloaded", () => {
  it("sends to a saved conversation that is still live, without resuming it", async () => {
    h.answers["ChatService.Live"] = () => [live(false)];
    await start();
    await show("Earlier");
    await say("and now?");
    await waitFor(() => expect(argsOf("ChatService.Send")).toEqual([[ID, "and now?"]]));
    expect(argsOf("ChatService.Resume")).toEqual([]);
    expect(argsOf("ChatService.Live")).toHaveLength(1);
    expect(screen.queryByText(NOTE)).toBeNull();
  });

  it("shows a running turn as busy, with a note", async () => {
    h.answers["ChatService.Live"] = () => [live(true)];
    await start();
    await show("Earlier");
    expect(await screen.findByText(NOTE)).toBeTruthy();
    expect(working()).toBeTruthy();
    expect(screen.getByText("earlier question")).toBeTruthy();
  });

  it("says so when the turn ended while no page was listening", async () => {
    h.answers["ChatService.Saved"] = () => [unanswered];
    h.answers["ChatService.Live"] = () => [live(false)];
    await start();
    await show("Earlier");
    expect(await screen.findByText(NOTE)).toBeTruthy();
    expect(working()).toBeNull();
  });

  it("asks for the conversation's state, so the context ring shows", async () => {
    h.answers["ChatService.Live"] = () => [live(false)];
    h.answers["ChatService.State"] = () => ({ options: [], usage: { used: 700, size: 200000 } });
    await start();
    await show("Earlier");
    expect(await screen.findByRole("img", { name: /^Context: 700 of 200,000 tokens/ })).toBeTruthy();
    expect(argsOf("ChatService.State")).toEqual([[ID]]);
  });

  it("shows a conversation that was never saved under its folder, and sends to it", async () => {
    h.answers["ChatService.Saved"] = () => [];
    h.answers["ChatService.Live"] = () => [live(false, "00000000000000bb")];
    await start();
    await show("New conversation");
    await say("first");
    await waitFor(() => expect(argsOf("ChatService.Send")).toEqual([["00000000000000bb", "first"]]));
    expect(argsOf("ChatService.Resume")).toEqual([]);
  });

  it("is not left busy when the turn ended before Live answered", async () => {
    let answer = (_: LiveChat[]) => {};
    h.answers["ChatService.Live"] = () => new Promise<LiveChat[]>((r) => (answer = r));
    await start();
    await show("Earlier");
    await act(async () => h.listeners.forEach((f) => f({ data: { session: ID, event: { kind: "turn_end", stopReason: "end_turn" } } })));
    await act(async () => answer([live(true)]));
    expect(screen.getByText(NOTE)).toBeTruthy();
    expect(working()).toBeNull();
  });

  it("leaves alone a conversation woken before Live answered", async () => {
    let answer = (_: LiveChat[]) => {};
    h.answers["ChatService.Live"] = () => new Promise<LiveChat[]>((r) => (answer = r));
    await start();
    await show("Earlier");
    await say("and now?");
    await waitFor(() => expect(argsOf("ChatService.Send")).toHaveLength(1));
    await act(async () => answer([live(false)]));
    expect(working()).toBeTruthy(); // the turn just sent
  });

  it.each([
    ["fails", () => Promise.reject(new Error("no"))],
    ["answers null", () => null],
  ])("changes nothing when Live %s", async (_, answer) => {
    h.answers["ChatService.Live"] = answer;
    await start();
    await show("Earlier");
    await say("and now?");
    await waitFor(() => expect(argsOf("ChatService.Send")).toHaveLength(1));
    expect(argsOf("ChatService.Resume")).toEqual([[ID]]);
  });
});

describe("the commands of a resumed conversation", () => {
  it("keeps the list that arrived while Resume was answering", async () => {
    Element.prototype.scrollIntoView = () => {};
    h.answers["ChatService.Live"] = () => [];
    h.answers["ChatService.Resume"] = () => {
      const update = { sessionUpdate: "available_commands_update", availableCommands: [{ name: "web", description: "Search" }] };
      queueMicrotask(() => h.listeners.forEach((f) => f({ data: { session: ID, event: { kind: "update", update: { update } } } })));
      return new Promise((r) => setTimeout(() => r(live(false).chat), 0));
    };
    await start();
    await show("Earlier");
    await say("and now?");
    await waitFor(() => expect(argsOf("ChatService.Send")).toHaveLength(1));
    fireEvent.change(await composer(), { target: { value: "then /w" } });
    expect(screen.getByRole("option").textContent).toContain("/web");
  });
});

describe("a conversation on a server", () => {
  const SID = "ab12cd34";
  const ROOT = `remote://${SID}/srv/far`;
  const FAR = `${SID}:s-1`;
  const server = { id: SID, name: "devbox", target: "me@devbox", state: "connected", step: "", progress: 0, lastContact: "", os: "linux", arch: "amd64", home: "/home/me" };
  const user = (end?: object) => ({ kind: "user", text: "earlier question", at: 1, ...(end ? { end } : {}) });
  const far = (...items: object[]) => [{ ...saved, id: FAR, folder: ROOT, server: SID, session: "s-1", items }];
  const farLive = (running: boolean) => [{ ...live(running, FAR), folder: ROOT }];
  const chat = (seq: number, event: unknown) => act(async () => h.listeners.forEach((f) => f({ data: { session: FAR, seq, event } })));
  const permission = { kind: "permission", permission: { id: "p1", toolCall: { title: "Run rm" }, options: [{ optionId: "ok", name: "Allow", kind: "allow_once" }] } };
  const text = (s: string) => ({ kind: "update", update: { update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: s } } } });
  const notes = () => screen.queryAllByText(NOTE).length;
  const refusal = (code: string) => Promise.reject(Object.assign(new Error(code), { cause: { code, params: {} } }));

  beforeEach(() => {
    Object.assign(h.answers, {
      "Servers.List": () => [server],
      "Servers.Folders": () => [{ server: SID, path: "/srv/far" }],
      "Servers.Sessions": () => [{ ID: "s-1", Kind: "chat", Title: "", Dir: "/srv/far", Started: "" }],
      "ChatService.Saved": () => far(user()),
    });
  });

  it("still attached is taken back as a local one: Stop, the note and the card it waits on", async () => {
    h.answers["ChatService.Live"] = () => farLive(true);
    await start();
    await show("Earlier");
    expect(await screen.findByText(NOTE)).toBeTruthy();
    expect(working()).toBeTruthy();
    expect(argsOf("ChatService.Attach")).toEqual([[FAR, 0]]);
    await chat(0, permission); // what attaching again brings
    fireEvent.click(await screen.findByRole("button", { name: "Allow" }));
    await waitFor(() => expect(argsOf("ChatService.Answer")).toEqual([[FAR, "p1", "ok"]]));
    await chat(4, text("FOUR"));
    await chat(5, { kind: "turn_end", stopReason: "end_turn" });
    expect(screen.getByText("FOUR")).toBeTruthy();
    expect(working()).toBeNull();
    await say("and now?");
    await waitFor(() => expect(argsOf("ChatService.Send")).toEqual([[FAR, "and now?"]]));
    expect(argsOf("ChatService.Attach")).toHaveLength(1);
    expect(notes()).toBe(1);
  });

  it("stays live while its link is down, and is woken when its session is gone", async () => {
    h.answers["ChatService.Live"] = () => farLive(true);
    h.answers["ChatService.Attach"] = () => refusal("remote.offline");
    await start();
    await show("Earlier");
    await screen.findByText(NOTE);
    expect(working()).toBeTruthy();
    cleanup();

    h.answers["ChatService.Attach"] = () => refusal("wire.invalid_params");
    await start();
    await show("Earlier");
    await screen.findByText(NOTE);
    await waitFor(() => expect(working()).toBeNull());
    h.answers["ChatService.Attach"] = () => null;
    await say("and now?");
    await waitFor(() => expect(argsOf("ChatService.Send")).toHaveLength(1));
    expect(argsOf("ChatService.Attach")).toHaveLength(3); // at each of the two loads, then to wake it
    expect(notes()).toBe(1);
  });

  it("starts a new session's sequence anew, so its answer shows", async () => {
    let gone = () => {};
    h.answers["ChatService.Live"] = () => farLive(true);
    h.answers["ChatService.Attach"] = (id) => (id === FAR ? new Promise((_, no) => (gone = () => no(new Error("gone")))) : null);
    h.answers["Servers.Sessions"] = () => [];
    h.answers["ChatService.Resume"] = () => ({ ...live(false).chat, id: `${SID}:s-2`, resumed: false });
    await start();
    await show("Earlier");
    await chat(40, text("FORTY"));
    await act(async () => gone());
    await say("and now?");
    await waitFor(() => expect(argsOf("ChatService.Send")).toEqual([[`${SID}:s-2`, "and now?"]]));
    for (const [seq, event] of [[1, text("ANSWER")], [2, { kind: "turn_end", stopReason: "end_turn" }]] as const)
      await act(async () => h.listeners.forEach((f) => f({ data: { session: `${SID}:s-2`, seq, event } })));
    expect(screen.getByText("ANSWER")).toBeTruthy();
    expect(working()).toBeNull();
  });

  describe("at a new start", () => {
    beforeEach(() => {
      h.answers["ChatService.Live"] = () => [];
    });

    it("asks its server nothing until the next message", async () => {
      h.answers["Servers.List"] = () => [{ ...server, state: "offline" }];
      await start();
      await show("Earlier");
      await screen.findByText("earlier question");
      for (const call of ["ChatService.Attach", "ChatService.State", "ChatService.Resume", "Servers.Sessions", "Servers.Connect"]) expect(argsOf(call)).toEqual([]);
      expect(notes()).toBe(0);
    });

    it.each([
      ["still runs", () => [{ ID: "s-1", Kind: "chat", Title: "", Dir: "/srv/far", Started: "" }], FAR],
      ["is gone", () => [], `${SID}:s-2`],
    ])("whose session %s notes a question whose turn never ended", async (_, sessions, to) => {
      h.answers["Servers.Sessions"] = sessions;
      h.answers["ChatService.Resume"] = () => ({ ...live(false).chat, id: `${SID}:s-2`, resumed: false });
      await start();
      await show("Earlier");
      await say("and now?");
      await waitFor(() => expect(argsOf("ChatService.Send")).toEqual([[to, "and now?"]]));
      expect(notes()).toBe(1);
    });

    // The transcript moves to the new session, whose agent counts its ids from 1 again.
    it("shows the Options of a new session after a card of the old one", async () => {
      h.answers["Servers.Sessions"] = () => [];
      h.answers["ChatService.Resume"] = () => ({ ...live(false).chat, id: `${SID}:s-2`, resumed: false });
      h.answers["ChatService.Saved"] = () => far(user({ at: 2, reason: "end_turn" }), { kind: "show", id: "1", shown: { id: "1", component: "estimate", v: 1, data: {} } });
      await start();
      await show("Earlier");
      await say("and now?");
      await waitFor(() => expect(argsOf("ChatService.Send")).toHaveLength(1));
      const choices = [{ id: "a", label: "Plan A" }, { id: "b", label: "Plan B" }];
      const event = { kind: "show", show: { id: "1", component: "options", v: 1, wait: true, data: { question: "Which plan?", choices } } };
      await act(async () => h.listeners.forEach((f) => f({ data: { session: `${SID}:s-2`, seq: 1, event } })));
      expect(await screen.findByText("Plan A")).toBeTruthy();
    });

    it.each([
      ["refused", new Error("refused"), 0],
      ["did not answer for", Object.assign(new Error("slow"), { cause: { code: "remote.timeout", params: {} } }), 1],
    ])("after a message the server %s", async (_, error, noted) => {
      h.answers["ChatService.Saved"] = () => far(user({ at: 2, reason: "end_turn" }));
      h.answers["ChatService.Send"] = () => Promise.reject(error);
      await start();
      await show("Earlier");
      await say("and now?");
      await waitFor(() => expect(JSON.stringify(argsOf("ChatService.Save").slice(-1))).toContain("and now?"));
      await act(async () => {});
      const items = argsOf("ChatService.Save").slice(-1)[0][2] as object[];
      cleanup();
      h.answers["ChatService.Saved"] = () => far(...items);
      h.answers["ChatService.Send"] = () => null;
      await start();
      await show("Earlier");
      await say("again");
      await waitFor(() => expect(argsOf("ChatService.Send")).toHaveLength(2));
      expect(notes()).toBe(noted);
    });

    it("notes nothing where the last turn ended", async () => {
      h.answers["ChatService.Saved"] = () => far(user({ at: 2, reason: "end_turn" }));
      await start();
      await show("Earlier");
      await say("and now?");
      await waitFor(() => expect(argsOf("ChatService.Send")).toHaveLength(1));
      expect(notes()).toBe(0);
    });
  });
});
