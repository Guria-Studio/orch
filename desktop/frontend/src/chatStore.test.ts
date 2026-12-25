import { describe, expect, it } from "vitest";
import type { Conversation, Item } from "./chat";
import { fromSaved, livePatch, remoteIdentity, resumePlan, savedItems, saveMark } from "./chatStore";
import { hostOf } from "./hosts";
import type { LiveChat } from "./models";

const base: Conversation = { id: "00000000000000aa", projectId: "/p", root: "/p", agent: "fake 1.0", agentId: "fake", version: "1.0", options: [], title: "hi", items: [], busy: false };
const saved = (items: unknown) => ({ id: base.id, folder: "/p", agent: "fake", agentName: "fake 1.0", sessionId: "s1", title: "hi", createdAt: "", updatedAt: "", items });

describe("savedItems", () => {
  it("leaves the images' data out and keeps how many there were", () => {
    const items: Item[] = [
      { kind: "user", text: "look", at: 1, images: ["data:image/png;base64,AAAA", "data:image/png;base64,BBBB"] },
      { kind: "agent", text: "I see", at: 2 },
      { kind: "user", text: "plain" },
    ];
    const out = savedItems(items);
    expect(out).toEqual([{ kind: "user", text: "look", at: 1, imagesLeftOut: 2 }, items[1], items[2]]);
    expect(JSON.stringify(out)).not.toContain("base64");
    expect(items[0]).toHaveProperty("images"); // the thread on screen keeps them
  });
});

describe("saveMark", () => {
  it("changes when a message is sent and when its turn ends, not while the answer streams", () => {
    expect(saveMark(base)).toBeNull(); // nothing said yet
    const sent: Conversation = { ...base, busy: true, items: [{ kind: "user", text: "hi" }] };
    const streaming: Conversation = { ...sent, items: [...sent.items, { kind: "agent", text: "he" }] };
    const more: Conversation = { ...sent, items: [...sent.items, { kind: "agent", text: "hello" }, { kind: "thought", text: "…" }] };
    const ended: Conversation = { ...more, busy: false };
    expect(saveMark(sent)).not.toBeNull();
    expect(saveMark(streaming)).toBe(saveMark(sent));
    expect(saveMark(more)).toBe(saveMark(sent));
    expect(saveMark(ended)).not.toBe(saveMark(sent));
    const next: Conversation = { ...ended, busy: true, items: [...ended.items, { kind: "user", text: "and?" }] };
    expect(saveMark(next)).not.toBe(saveMark(sent));
  });

  it("never saves a conversation that was only read from disk", () => {
    expect(saveMark({ ...base, dormant: true, items: [{ kind: "user", text: "hi" }] })).toBeNull();
  });
});

describe("fromSaved", () => {
  it("shows the transcript under its folder, with no agent running", () => {
    const items: Item[] = [{ kind: "user", text: "hi", at: 1, end: { at: 2, reason: "end_turn" } }, { kind: "agent", text: "hello", at: 1 }];
    const c = fromSaved(saved(items));
    expect(c).toMatchObject({ id: base.id, projectId: "/p", root: "/p", agent: "fake 1.0", agentId: "fake", title: "hi", busy: false, dormant: true, options: [] });
    expect(c.items).toEqual(items);
    // what was saved reads back as it was written
    expect(fromSaved(saved(JSON.parse(JSON.stringify(savedItems(items))))).items).toEqual(items);
  });

  it("closes a permission card left open and drops what the thread cannot draw", () => {
    const c = fromSaved(saved([{ kind: "permission", id: "1", title: "Edit", options: [], done: false }, null, "x", { kind: "unknown" }, { kind: "note", text: "n" }]));
    expect(c.items).toEqual([{ kind: "permission", id: "1", title: "Edit", options: [], done: true }, { kind: "note", text: "n" }]);
    expect(fromSaved(saved(null)).items).toEqual([]);
    expect(fromSaved(saved({ not: "a list" })).items).toEqual([]);
  });
});

describe("remote conversation", () => {
  it("keeps its server and session and its folder's host", () => {
    const c = fromSaved({ ...saved([]), id: "0000000000000abc", folder: "remote://devbox/srv/app", server: "devbox", session: "s-9" });
    expect(c).toMatchObject({ root: "remote://devbox/srv/app", server: "devbox", session: "s-9" });
    expect(hostOf(c.root)).toBe("devbox");
  });
  it("an old file derives the server from the qualified folder; a local one has neither", () => {
    expect(fromSaved({ ...saved([]), folder: "remote://devbox/srv/app" })).toMatchObject({ server: "devbox" });
    const l = fromSaved(saved([]));
    expect(l.server).toBeUndefined();
    expect(l.session).toBeUndefined();
  });
  it("remoteIdentity splits <server>:<session> and leaves a local id alone", () => {
    expect(remoteIdentity("remote://devbox/a", "devbox:s-1")).toEqual({ server: "devbox", session: "s-1" });
    expect(remoteIdentity("/p", "00000000000000aa")).toEqual({});
  });
});

describe("resumePlan", () => {
  const conv: Conversation = { ...base, id: "devbox:s-1", root: "remote://devbox/srv/app", projectId: "remote://devbox/srv/app", server: "devbox", session: "s-1", dormant: true, items: [{ kind: "note", text: "x" }] };
  const servers = (state: string) => ({ servers: [{ id: "devbox", name: "Devbox", target: "u@devbox", state, lastContact: "" }] }) as any;

  it("attaches when the session is listed: from 0 over its transcript for a saved one, after the last sequence for a live one", () => {
    expect(resumePlan(conv, servers("connected"), ["s-1"])).toEqual({ action: "attach", id: "devbox:s-1", from: 0 });
    expect(resumePlan({ ...conv, seq: 7, dormant: false }, servers("connected"), ["s-1", "s-2"])).toEqual({ action: "attach", id: "devbox:s-1", from: 7 });
  });
  it("opens a new session on the same server when the session is gone", () => {
    expect(resumePlan(conv, servers("connected"), ["other"])).toEqual({ action: "open", server: "devbox", root: "remote://devbox/srv/app" });
  });
  it("says the server is offline when it is not connected, whatever the sessions", () => {
    expect(resumePlan(conv, servers("offline"), ["s-1"])).toMatchObject({ action: "offline", code: "remote.offline", params: { server: "Devbox", state: "offline" } });
    expect(resumePlan(conv, servers("reconnecting"), [])).toMatchObject({ action: "offline" });
  });
  it("a local conversation resumes as before", () => {
    expect(resumePlan(base, { servers: [] }, [])).toEqual({ action: "local" });
  });
});

describe("fromSaved and shows", () => {
  const shown = (wait: boolean) => ({ id: "s1", component: "options", v: 1, at: "2026-12-17T10:00:00Z", source: "agent", ...(wait ? { wait } : {}), data: { question: "Q?", choices: [] } });
  it("keeps a show item with its payload and at", () => {
    const item = { kind: "show", id: "s1", shown: shown(false) };
    expect(fromSaved(saved([item])).items).toEqual([item]);
  });
  it("brings a waiting show back ended", () => {
    expect(fromSaved(saved([{ kind: "show", id: "s1", shown: shown(true) }])).items[0]).toMatchObject({ done: { outcome: "cancelled" } });
    const answered = { kind: "show", id: "s1", shown: shown(true), done: { outcome: "chosen", choice: "1" } };
    expect(fromSaved(saved([answered])).items[0]).toEqual(answered);
  });
});

describe("livePatch", () => {
  const live = (running: boolean) =>
    ({
      folder: "/p",
      agentId: "fake",
      running,
      chat: { id: base.id, agent: "fake", version: "1.0", options: [], capabilities: { image: true }, commands: [{ name: "web", description: "" }], modes: { currentModeId: "plan", availableModes: [{ id: "plan", name: "Plan" }] }, model: "Model A", resumed: true },
    }) as unknown as LiveChat;

  it("wakes a conversation whose turn is running", () => {
    expect(livePatch(live(true))).toMatchObject({ dormant: false, busy: true, agent: "fake 1.0", version: "1.0", options: [], model: "Model A", modes: { currentModeId: "plan" }, capabilities: { image: true }, commands: [{ name: "web" }] });
  });

  it("wakes an idle one, not busy", () => {
    expect(livePatch(live(false))).toMatchObject({ dormant: false, busy: false });
  });
});
