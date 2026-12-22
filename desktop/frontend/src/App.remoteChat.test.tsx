// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// A conversation in a folder on a server: its events (the agent's answer, the
// turn's end) reach the window only through ChatService.Attach, so the window
// attaches before it sends, whether it starts the conversation or wakes one
// saved from an earlier launch. Every bound service is a stub (as in
// App.remote.test.tsx): a call resolves to null unless the test answers it.

const SID = "ab12cd34";
const ROOT = `remote://${SID}/srv/far`;
const OLD = `${SID}:s-1`;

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

import App from "./App";

const server = { id: SID, name: "devbox", target: "me@devbox", state: "connected", step: "", progress: 0, lastContact: "", os: "linux", arch: "amd64", home: "/home/me" };
const farProject = { project_id: "far", project_name: "Far", root: ROOT, available: true, in_progress: 0, blocked: 0, done: 0 };
const opened = (id: string) => ({ id, agent: "Claude", version: "1", options: [], capabilities: {}, commands: [], resumed: false });
const savedChat = { id: OLD, folder: ROOT, agent: "claude", agentName: "Claude", sessionId: "", server: SID, session: "s-1", title: "Earlier", createdAt: "2026-12-20T10:00:00Z", items: [{ kind: "user", text: "earlier question", at: 1 }] };

beforeEach(() => {
  Object.assign(h.answers, {
    "Servers.List": () => [server],
    "Servers.Folders": () => [{ server: SID, path: "/srv/far" }],
    "Servers.Tabs": () => [],
    "Projects.Prefs": () => ({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] }),
    "Files.Capabilities": () => ({ reveal: false, trash: false, apps: [] }),
    "ChatService.Saved": () => [],
    "ChatService.ConnectedAgents": () => [{ id: "claude", name: "Claude", cli: "claude", via: "PATH", launch: "npx" }],
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
      if (url === "/api/portfolio") return json({ projects: [], unavailable: [] });
      if (url === `/r/${SID}/api/portfolio`) return json({ projects: [farProject], unavailable: [] });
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
const indexOf = (service: string, method: string) => h.calls.findIndex((c) => c.service === service && c.method === method);

// Types text in the composer on screen and sends it with Enter.
const say = async (text: string) => {
  const box = await waitFor(() => {
    const el = document.querySelector<HTMLTextAreaElement>("textarea:not([disabled])");
    if (!el) throw new Error("no composer yet");
    return el;
  });
  fireEvent.change(box, { target: { value: text } });
  await act(async () => fireEvent.keyDown(box, { key: "Enter" }));
};

describe("a conversation on a server", () => {
  it("started here, attaches to it before the first message, so its answer shows", async () => {
    h.answers["ChatService.Open"] = () => opened(`${SID}:s-9`);
    render(<App />);
    const group = await screen.findByRole("group", { name: "devbox" });
    await act(async () => fireEvent.click(await within(group).findByRole("button", { name: "Far" })));
    fireEvent.click(within(group).getAllByRole("button", { name: "New conversation here" })[0]);
    await screen.findByRole("button", { name: /Claude/ });
    await say("hello");
    await waitFor(() => expect(callsOf("ChatService", "Send")).toHaveLength(1));
    expect(callsOf("ChatService", "Attach").map((c) => c.args)).toEqual([[`${SID}:s-9`, 0]]);
    expect(indexOf("ChatService", "Attach")).toBeLessThan(indexOf("ChatService", "Send"));
  });

  describe("saved from an earlier launch", () => {
    const wakeWith = async (text: string) => {
      h.answers["ChatService.Saved"] = () => [savedChat];
      render(<App />);
      const group = await screen.findByRole("group", { name: "devbox" });
      await act(async () => fireEvent.click(await within(group).findByRole("button", { name: "Far" })));
      fireEvent.click(await screen.findByText("Earlier"));
      await say(text);
    };

    it("whose session still runs there, reattaches to it rather than starting a new agent", async () => {
      h.answers["Servers.Sessions"] = () => [{ ID: "s-1", Kind: "chat", Title: "", Dir: "/srv/far", Started: "" }];
      await wakeWith("and now?");
      await waitFor(() => expect(callsOf("ChatService", "Send")).toHaveLength(1));
      // From 0: the server sends what this window never showed (it keeps an
      // event until a window acks it).
      expect(callsOf("ChatService", "Attach").map((c) => c.args)).toEqual([[OLD, 0]]);
      expect(callsOf("ChatService", "Resume")).toHaveLength(0);
      expect(callsOf("ChatService", "Send")[0].args).toEqual([OLD, "and now?"]);
      expect(screen.getByText("earlier question")).toBeTruthy(); // the transcript stays
    });

    it("whose session is gone, opens a new one there, attaches to it and sends to it", async () => {
      h.answers["Servers.Sessions"] = () => [];
      h.answers["ChatService.Resume"] = () => opened(`${SID}:s-2`);
      await wakeWith("and now?");
      await waitFor(() => expect(callsOf("ChatService", "Send")).toHaveLength(1));
      expect(callsOf("ChatService", "Resume").map((c) => c.args)).toEqual([[OLD]]);
      expect(callsOf("ChatService", "Attach").map((c) => c.args)).toEqual([[`${SID}:s-2`, 0]]);
      expect(callsOf("ChatService", "Send")[0].args).toEqual([`${SID}:s-2`, "and now?"]);
      // The old one's saved file and remembered tab go: the new id carries the transcript.
      expect(callsOf("ChatService", "Close").map((c) => c.args)).toEqual([[OLD]]);
      expect(screen.getByText("earlier question")).toBeTruthy();
    });
  });
});
