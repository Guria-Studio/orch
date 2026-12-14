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

  it("shows a turn that failed or stopped early", () => {
    expect(apply(base, { kind: "turn_end", error: "agent crashed" }).items).toEqual([{ kind: "error", text: "agent crashed" }]);
    expect(apply(base, { kind: "turn_end", stopReason: "cancelled" }).items).toEqual([{ kind: "note", text: "Turn ended: cancelled" }]);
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
