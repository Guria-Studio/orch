import { describe, expect, it, vi } from "vitest";

vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../bindings/events", () => ({}));

const { apply } = await import("./chat");
type Conversation = Parameters<typeof apply>[0];

const base: Conversation = { id: "1", projectId: "p", root: "/p", agent: "fake", version: "1", options: [], title: "", items: [], busy: true };
const update = (u: object) => ({ kind: "update", update: { sessionId: "s1", update: u } });

describe("apply", () => {
  it("joins streamed chunks into one message, a thought apart", () => {
    let c = apply(base, update({ sessionUpdate: "agent_message_chunk", content: { type: "text", text: "Hel" } }));
    c = apply(c, update({ sessionUpdate: "agent_message_chunk", content: { type: "text", text: "lo" } }));
    c = apply(c, update({ sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "hmm" } }));
    expect(c.items).toEqual([
      { kind: "agent", text: "Hello" },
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
});
