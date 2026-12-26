import { describe, expect, it, vi } from "vitest";

vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../bindings/events", () => ({}));

const { apply, withState } = await import("./chat");
type Conversation = Parameters<typeof apply>[0];

const base: Conversation = { id: "1", projectId: "p", root: "/p", agent: "fake", version: "1", options: [], title: "", items: [], busy: true };
const update = (u: object) => ({ kind: "update", update: { sessionId: "s1", update: u } });

describe("apply", () => {
  it("joins streamed chunks into one message, a thought apart", () => {
    let c = apply(base, update({ sessionUpdate: "agent_message_chunk", content: { type: "text", text: "Hel" } }), 1000);
    c = apply(c, update({ sessionUpdate: "agent_message_chunk", content: { type: "text", text: "lo" } }), 2000);
    c = apply(c, update({ sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "hmm" } }), 3000);
    // the message keeps the time of its first chunk
    expect(c.items).toEqual([
      { kind: "agent", text: "Hello", at: 1000 },
      { kind: "thought", text: "hmm" },
    ]);
  });

  it("updates a tool call in place, keeping its diff", () => {
    let c = apply(base, update({ sessionUpdate: "tool_call", toolCallId: "t1", title: "Edit a.go", status: "pending",
      content: [{ type: "diff", path: "a.go", oldText: "x", newText: "y" }] }));
    c = apply(c, update({ sessionUpdate: "tool_call_update", toolCallId: "t1", status: "completed" }));
    expect(c.items).toEqual([
      { kind: "tool", id: "t1", title: "Edit a.go", status: "completed", body: [{ type: "diff", path: "a.go", oldText: "x", newText: "y" }] },
    ]);
  });

  it("closes a permission card with the choice, and a turn's end frees the composer", () => {
    let c = apply(base, { kind: "permission", permission: { id: "9", toolCall: { title: "Run tests" }, options: [{ optionId: "yes", name: "Allow", kind: "allow_once" }] } });
    c = apply(c, { kind: "permission_done", permission: { id: "9", toolCall: null, options: null }, choice: "yes" });
    c = apply(c, { kind: "turn_end", stopReason: "end_turn" });
    expect(c.items[0]).toMatchObject({ kind: "permission", title: "Run tests", done: true, choice: "yes" });
    expect(c.busy).toBe(false);
    expect(c.items).toHaveLength(1);
  });

  it("marks the card still waiting when a new agent reuses an answered card's id", () => {
    const perm = { id: "1", toolCall: { title: "Edit" }, options: [] };
    const done = (choice: string) => ({ kind: "permission_done", permission: { id: "1", toolCall: null, options: null }, choice });
    let c = apply(base, { kind: "permission", permission: perm });
    c = apply(c, done("yes"));
    c = apply(c, { kind: "permission", permission: perm });
    c = apply(c, done("no"));
    expect(c.items).toMatchObject([{ done: true, choice: "yes" }, { done: true, choice: "no" }]);
  });

  it("shows a turn that failed or stopped early", () => {
    expect(apply(base, { kind: "turn_end", error: "agent crashed" }).items).toEqual([{ kind: "error", text: "agent crashed" }]);
    expect(apply(base, { kind: "turn_end", stopReason: "cancelled" }).items).toEqual([{ kind: "note", text: "Turn ended: cancelled" }]);
  });
  it("says the agent exited when it ended on its own, and marks no turn", () => {
    const c = apply({ ...base, items: [{ kind: "user", text: "hi", at: 1, end: { at: 2, reason: "end_turn" } }] }, { kind: "ended", error: "signal: killed" });
    expect(c.busy).toBe(false);
    expect(c.items[0]).toMatchObject({ end: { reason: "end_turn" } });
    expect(c.items[1]).toEqual({
      kind: "error",
      text: "The agent exited (signal: killed). This chat can no longer send messages; start a new one to continue.",
    });
  });
  it("keeps a tool call's ACP kind, and takes a later one", () => {
    let c = apply(base, update({ sessionUpdate: "tool_call", toolCallId: "t1", title: "Read a.go", kind: "read", status: "pending" }));
    expect(c.items[0]).toMatchObject({ kind: "tool", toolKind: "read" });
    c = apply(c, update({ sessionUpdate: "tool_call_update", toolCallId: "t1", status: "completed" }));
    expect(c.items[0]).toMatchObject({ toolKind: "read", status: "completed" });
    c = apply(c, update({ sessionUpdate: "tool_call_update", toolCallId: "t1", kind: "search" }));
    expect(c.items[0]).toMatchObject({ toolKind: "search" });
  });

  it("keeps the agent's latest command list, replaced by each update, without touching the thread", () => {
    let c = apply(base, update({ sessionUpdate: "available_commands_update", availableCommands: [{ name: "web", description: "Search", input: { hint: "query" } }] }));
    expect(c.commands).toEqual([{ name: "web", description: "Search", input: { hint: "query" } }]);
    expect(c.items).toEqual([]);
    c = apply(c, update({ sessionUpdate: "available_commands_update", availableCommands: [] }));
    expect(c.commands).toEqual([]);
    c = apply(c, update({ sessionUpdate: "available_commands_update" }));
    expect(c.commands).toEqual([]);
  });

  it("records how and when a turn ended on the user message that began it", () => {
    let c: Conversation = { ...base, items: [{ kind: "user" as const, text: "a", at: 1 }, { kind: "agent" as const, text: "x", at: 2 }, { kind: "user" as const, text: "b", at: 10 }] };
    c = apply(c, { kind: "turn_end", stopReason: "end_turn" }, 25);
    expect(c.items[2]).toMatchObject({ kind: "user", text: "b", at: 10, end: { at: 25, reason: "end_turn" } });
    expect(c.items[0]).not.toHaveProperty("end");
    expect(apply(c, { kind: "turn_end", error: "boom" }, 30).items[2]).toMatchObject({ end: { at: 30, reason: "error" } });
    expect(apply(c, { kind: "turn_end", stopReason: "cancelled" }, 30).items[2]).toMatchObject({ end: { reason: "cancelled" } });
  });
});

describe("apply: the session's state", () => {
  const model = { id: "model", name: "Model", category: "model", type: "select", currentValue: "opus", options: [{ value: "opus", name: "Opus" }] };
  const effort = { id: "effort", name: "Effort", category: "thought_level", type: "select", currentValue: "high", options: [{ value: "high", name: "High" }] };
  const mode = { id: "mode", name: "Mode", category: "mode", type: "select", currentValue: "default", options: [{ value: "default", name: "Default" }, { value: "plan", name: "Plan" }] };

  it("replaces the options with a config_option_update's (an effort absent at open appears)", () => {
    const c = apply({ ...base, options: [{ ...model, options: [{ value: "opus", name: "Opus" }] }] }, update({ sessionUpdate: "config_option_update", configOptions: [model, effort] }));
    expect(c.options.map((o) => o.category)).toEqual(["model", "thought_level"]);
    expect(c.options[1].options).toEqual([{ value: "high", name: "High" }]);
    expect(c.items).toEqual([]);
  });

  it("moves the current mode on a current_mode_update", () => {
    let c = apply(base, update({ sessionUpdate: "config_option_update", configOptions: [mode] }));
    c = { ...c, modes: { currentModeId: "default", availableModes: [{ id: "default", name: "Default" }, { id: "plan", name: "Plan" }] } };
    c = apply(c, update({ sessionUpdate: "current_mode_update", currentModeId: "plan" }));
    expect(c.options[0].currentValue).toBe("plan");
    expect(c.modes?.currentModeId).toBe("plan");
  });

  it("keeps a usage_update's window, cost and _meta model", () => {
    const c = apply(base, update({ sessionUpdate: "usage_update", used: 10, size: 100, cost: { amount: 0.5, currency: "USD" }, _meta: { "_claude/model": "Opus" } }));
    expect(c.usage).toEqual({ used: 10, size: 100, cost: { amount: 0.5, currency: "USD" } });
    expect(c.cost).toBe("0.5000 USD");
    expect(c.model).toBe("Opus");
  });

  it("rebuilds from a state event (a set_config_option's answer)", () => {
    const c = apply({ ...base, options: [] }, { kind: "state", state: { options: [model, effort], modes: { currentModeId: "plan", availableModes: [] } } } as any);
    expect(c.options.map((o) => o.category)).toEqual(["model", "thought_level"]);
    expect(c.modes?.currentModeId).toBe("plan");
    expect(c.busy).toBe(true);
  });

  it("takes ChatService.State's answer whole", () => {
    const c = withState(base, { options: [model], modes: { currentModeId: "plan", availableModes: [{ id: "plan", name: "Plan" }] }, usage: { used: 1, size: 2 }, model: "x" });
    expect(c.options[0].options).toEqual([{ value: "opus", name: "Opus" }]);
    expect(c.modes?.currentModeId).toBe("plan");
    expect(c.usage).toEqual({ used: 1, size: 2 });
    expect(c.model).toBe("x");
  });
});

describe("chat host", () => {
  it("a chat opened on a remote root reports that server as its host", async () => {
    const { chatHost } = await import("./chat");
    expect(chatHost({ root: "remote://devbox/srv/app" })).toBe("devbox");
    expect(chatHost({ root: "/p" })).toBe("local");
  });
});

describe("remote chat: reattach and offline", () => {
  const remote: Conversation = { ...base, id: "devbox:s-1", root: "remote://devbox/srv/app", server: "devbox", session: "s-1" };
  const ev = (seq: number, event: object) => ({ session: remote.id, event, seq }) as any;
  const perm = { kind: "permission", permission: { id: "p1", options: [], toolCall: { title: "Run rm" } } };
  const chunk = (text: string) => update({ sessionUpdate: "agent_message_chunk", content: { type: "text", text } });

  it("a replay after reconnect applies each event once and shows the pending permission", async () => {
    const { applyEvent, pendingPermission } = await import("./chat");
    let c = applyEvent(remote, ev(1, chunk("hello ")));
    c = applyEvent(c, ev(2, chunk("world")));
    // The link drops; the reattach replays from before the last delivered event.
    c = applyEvent(c, ev(2, chunk("world")));
    c = applyEvent(c, ev(3, perm));
    c = applyEvent(c, ev(3, perm));
    expect(c.seq).toBe(3);
    expect(c.items.filter((it) => it.kind === "agent")).toEqual([expect.objectContaining({ text: "hello world" })]);
    expect(c.items.filter((it) => it.kind === "permission")).toHaveLength(1);
    expect(pendingPermission(c)).toMatchObject({ id: "p1", done: false });
  });

  it("an answered permission is no longer pending, and a local event has no sequence to drop", async () => {
    const { applyEvent, pendingPermission } = await import("./chat");
    let c = applyEvent(remote, ev(1, perm));
    c = applyEvent(c, ev(2, { kind: "permission_done", permission: { id: "p1" }, choice: "allow" }));
    expect(pendingPermission(c)).toBeUndefined();
    const once = applyEvent(base, { session: "1", event: perm } as any);
    expect(applyEvent(once, { session: "1", event: perm } as any).items).toHaveLength(2);
  });

  it("forReplay empties the thread and the sequence so a full replay is not doubled", async () => {
    const { forReplay } = await import("./chat");
    const c = forReplay({ ...remote, seq: 4, dormant: true, busy: true, items: [{ kind: "note", text: "x" }] });
    expect(c).toMatchObject({ items: [], busy: false, dormant: false });
    expect(c.seq).toBeUndefined();
  });

  it("sending while the server is offline is refused with remote.offline", async () => {
    const { canSend } = await import("./chat");
    const servers = (state: string) => ({ servers: [{ id: "devbox", name: "Devbox", target: "u@devbox", state, lastContact: "t" }] }) as any;
    expect(canSend(remote, servers("connected"))).toEqual({ ok: true });
    expect(canSend(remote, servers("reconnecting"))).toMatchObject({ ok: false, code: "remote.offline", params: { server: "Devbox", state: "reconnecting" } });
    expect(canSend(remote, servers("offline"))).toMatchObject({ ok: false, code: "remote.offline" });
    expect(canSend(base, { servers: [] })).toEqual({ ok: true });
  });
});

describe("show events", () => {
  const shown = { id: "s1", component: "options", v: 1, at: "2026-12-17T10:00:00Z", source: "agent", wait: true, data: { question: "Q?", choices: [{ id: "1", label: "A" }, { id: "2", label: "B" }] } };
  const call = (title: string) => update({ sessionUpdate: "tool_call", toolCallId: "t1", title, status: "pending" });

  it("draws a show where it arrives and hides the orch_show tool row of the turn", () => {
    let c = apply({ ...base, items: [{ kind: "user", text: "q" }] }, call("mcp__orch__orch_show"));
    c = apply(c, { kind: "show", show: shown } as any);
    expect(c.items[1]).toMatchObject({ kind: "tool", hidden: true });
    expect(c.items[2]).toEqual({ kind: "show", id: "s1", shown });
    // a later update of the call keeps it hidden
    c = apply(c, update({ sessionUpdate: "tool_call_update", toolCallId: "t1", status: "completed" }));
    expect(c.items[1]).toMatchObject({ hidden: true, status: "completed" });
  });

  it("leaves every tool visible when none names orch_show", () => {
    let c = apply({ ...base, items: [{ kind: "user", text: "q" }] }, call("Read show.go"));
    c = apply(c, { kind: "show", show: shown } as any);
    expect(c.items[1]).not.toHaveProperty("hidden");
  });

  it("show_done sets the outcome and the choice", () => {
    let c = apply(base, { kind: "show", show: shown } as any);
    c = apply(c, { kind: "show_done", show: shown, choice: "2", outcome: "chosen" } as any);
    expect(c.items[0]).toMatchObject({ kind: "show", done: { outcome: "chosen", choice: "2" } });
    c = apply(c, { kind: "show_done", show: { ...shown, id: "zz" }, outcome: "cancelled" } as any);
    expect(c.items).toHaveLength(1);
  });
});

describe("a conversation taken back after a reload", () => {
  const rejoined = async (end?: { at: number; reason: string }) => {
    const { reduce } = await import("./chat");
    const had: Conversation = { ...base, busy: false, dormant: true, items: [{ kind: "user", text: "q", ...(end ? { end } : {}) }] };
    return reduce({ [had.id]: had }, { type: "rejoin", id: had.id, patch: { dormant: false, busy: false }, note: "cut" })[had.id].items.slice(1);
  };

  // The page was not listening (the crash screen) when the turn ended.
  it("notes an idle one whose last question has no end", async () => {
    expect(await rejoined()).toEqual([{ kind: "note", text: "cut" }]);
  });

  it("notes nothing where the question was answered or stopped", async () => {
    expect(await rejoined({ at: 1, reason: "end_turn" })).toEqual([]);
    expect(await rejoined({ at: 1, reason: "cancelled" })).toEqual([]);
  });
});

describe("noteCut, for an answer that was cut", () => {
  const cut = async (items: Conversation["items"], sure?: boolean) => (await import("./chat")).noteCut({ ...base, items }, "cut", sure).items.slice(items.length);
  const note = { kind: "note" as const, text: "cut" };

  it("notes a last question with no end, once", async () => {
    expect(await cut([{ kind: "user", text: "q" }, { kind: "agent", text: "a" }])).toEqual([note]);
    expect(await cut([{ kind: "user", text: "q" }, note, { kind: "agent", text: "a" }])).toEqual([]);
    expect(await cut([{ kind: "user", text: "q" }, note, { kind: "user", text: "q2" }])).toEqual([note]);
  });

  it("notes nothing where nothing is missing, unless the caller knows", async () => {
    const ended = [{ kind: "user" as const, text: "q", end: { at: 1, reason: "end_turn" } }];
    expect(await cut([])).toEqual([]);
    expect(await cut(ended)).toEqual([]);
    expect(await cut(ended, true)).toEqual([note]);
  });
});

describe("requests on a server", () => {
  const far: Conversation = { ...base, server: "devbox" };
  const permission = { kind: "permission", permission: { id: "1", toolCall: { title: "Run rm" }, options: [] } };
  const card = (wait: boolean) => ({ kind: "show", show: { id: "1", component: wait ? "options" : "estimate", wait, data: {} } });
  const fold = async (items: Conversation["items"], ...evs: [number, object][]) => {
    const { applyEvent } = await import("./chat");
    return evs.reduce((c, [seq, event]) => applyEvent(c, { session: far.id, seq, event } as any), { ...far, items } as Conversation).items;
  };

  // The server sends what still waits at every attach, beside its log (no sequence).
  it("shows one that still waits once, however often it is sent", async () => {
    expect((await fold([], [4, permission], [0, permission])).map((it) => it.kind)).toEqual(["permission"]);
    expect((await fold([], [0, permission], [0, permission])).map((it) => it.kind)).toEqual(["permission"]);
    expect((await fold([], [4, card(true)], [0, card(true)])).map((it) => it.kind)).toEqual(["show"]);
  });

  // Ids are a counter of each agent process, and the thread outlives one.
  it("shows a new session's, though an older one has its id, and settles that one", async () => {
    const estimate = { kind: "show" as const, id: "1", shown: card(false).show as any };
    expect(await fold([estimate], [1, card(true)], [2, { ...card(true), kind: "show_done", outcome: "chosen", choice: "a" }])).toEqual([
      estimate,
      { kind: "show", id: "1", shown: card(true).show, done: { outcome: "chosen", choice: "a" } },
    ]);
    expect((await fold([estimate], [0, card(true)])).length).toBe(2); // sent again to a page that never had it
    const old = await fold([], [1, permission], [2, card(true)]);
    const now = await fold(old, [1, permission], [2, card(true)], [3, { ...permission, kind: "permission_done", choice: "ok" }], [4, { ...card(true), kind: "show_done", outcome: "chosen" }]);
    expect(now.map((it) => "done" in it && !!it.done)).toEqual([false, false, true, true]);
  });
});

it("a message that was not taken has an end, so no answer to it is missed later", async () => {
  const { reduce, noteCut } = await import("./chat");
  let state = reduce({ [base.id]: base }, { type: "say", id: base.id, text: "q" });
  state = reduce(state, { type: "refused", id: base.id });
  expect(state[base.id]).toMatchObject({ busy: false, items: [{ kind: "user", text: "q", end: { reason: "error" } }] });
  expect(noteCut(state[base.id], "cut").items).toHaveLength(1);
});
