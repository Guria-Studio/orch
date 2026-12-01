import { useEffect, useReducer } from "react";
import { Events } from "@wailsio/runtime";
import "../bindings/events";
import type { ChatEvent } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import type { ConfigOption, PermissionOption } from "../bindings/github.com/Guria-Studio/orch/internal/acp/models";

// What a conversation shows, built from the agent's ACP events.
export type ToolBody = { type: "text"; text: string } | { type: "diff"; path: string; oldText: string; newText: string };

export type Item =
  | { kind: "user"; text: string }
  | { kind: "agent"; text: string }
  | { kind: "thought"; text: string }
  | { kind: "tool"; id: string; title: string; status: string; body: ToolBody[] }
  | { kind: "permission"; id: string; title: string; options: PermissionOption[]; choice?: string; done: boolean }
  | { kind: "plan"; entries: { content: string; status: string }[] }
  | { kind: "note" | "error"; text: string };

export type Conversation = {
  id: string; // the Go side's session key
  projectId: string;
  root: string;
  agent: string;
  version: string;
  options: ConfigOption[];
  title: string;
  items: Item[];
  busy: boolean;
  cost?: string;
};

type Action =
  | { type: "add"; conversation: Conversation }
  | { type: "say"; id: string; text: string }
  | { type: "event"; ev: ChatEvent }
  | { type: "set"; id: string; patch: Partial<Conversation> }
  | { type: "remove"; id: string };

type State = Record<string, Conversation>;

const textOf = (c: any): string => (c?.type === "text" ? c.text ?? "" : "");

function toolBody(content: any[] | undefined): ToolBody[] {
  const out: ToolBody[] = [];
  for (const c of content ?? []) {
    if (c?.type === "diff") out.push({ type: "diff", path: c.path ?? "", oldText: c.oldText ?? "", newText: c.newText ?? "" });
    else if (c?.type === "content" && textOf(c.content)) out.push({ type: "text", text: textOf(c.content) });
  }
  return out;
}

// apply folds one event into the conversation's items.
export function apply(c: Conversation, ev: ChatEvent["event"]): Conversation {
  const items = [...c.items];
  const last = items[items.length - 1];
  switch (ev.kind) {
    case "update": {
      const u = (ev.update as any)?.update ?? {};
      switch (u.sessionUpdate) {
        case "agent_message_chunk":
        case "agent_thought_chunk": {
          const kind = u.sessionUpdate === "agent_message_chunk" ? "agent" : "thought";
          if (last?.kind === kind) items[items.length - 1] = { ...last, text: last.text + textOf(u.content) };
          else items.push({ kind, text: textOf(u.content) });
          break;
        }
        case "tool_call":
        case "tool_call_update": {
          const i = items.findIndex((it) => it.kind === "tool" && it.id === u.toolCallId);
          if (i < 0) {
            items.push({ kind: "tool", id: u.toolCallId, title: u.title ?? "Tool", status: u.status ?? "pending", body: toolBody(u.content) });
          } else {
            const t = items[i] as Extract<Item, { kind: "tool" }>;
            const body = toolBody(u.content);
            items[i] = { ...t, title: u.title ?? t.title, status: u.status ?? t.status, body: body.length ? body : t.body };
          }
          break;
        }
        case "plan":
          if (last?.kind === "plan") items[items.length - 1] = { kind: "plan", entries: u.entries ?? [] };
          else items.push({ kind: "plan", entries: u.entries ?? [] });
          break;
        case "usage_update":
          if (u.cost) return { ...c, cost: `${Number(u.cost.amount).toFixed(4)} ${u.cost.currency}` };
          return c;
        default:
          return c;
      }
      return { ...c, items };
    }
    case "permission": {
      const p = ev.permission;
      if (!p) return c;
      items.push({ kind: "permission", id: p.id, title: (p.toolCall as any)?.title ?? "The agent asks for permission", options: p.options ?? [], done: false });
      return { ...c, items };
    }
    case "permission_done": {
      const i = items.findIndex((it) => it.kind === "permission" && it.id === ev.permission?.id);
      if (i >= 0) items[i] = { ...(items[i] as Extract<Item, { kind: "permission" }>), done: true, choice: ev.choice };
      return { ...c, items };
    }
    case "turn_end":
      if (ev.error) items.push({ kind: "error", text: ev.error });
      else if (ev.stopReason && ev.stopReason !== "end_turn") items.push({ kind: "note", text: `Turn ended: ${ev.stopReason}` });
      return { ...c, items, busy: false };
  }
  return c;
}

function reduce(state: State, a: Action): State {
  switch (a.type) {
    case "add":
      return { ...state, [a.conversation.id]: a.conversation };
    case "say": {
      const c = state[a.id];
      if (!c) return state;
      return { ...state, [a.id]: { ...c, busy: true, title: c.title || a.text.slice(0, 60), items: [...c.items, { kind: "user", text: a.text }] } };
    }
    case "event": {
      const c = state[a.ev.session];
      return c ? { ...state, [c.id]: apply(c, a.ev.event) } : state;
    }
    case "set": {
      const c = state[a.id];
      return c ? { ...state, [a.id]: { ...c, ...a.patch } } : state;
    }
    case "remove": {
      const { [a.id]: _gone, ...rest } = state;
      return rest;
    }
  }
}

// The window's conversations, fed by the Go side's "chat" events.
export function useConversations() {
  const [state, dispatch] = useReducer(reduce, {});
  useEffect(() => Events.On("chat", (e) => dispatch({ type: "event", ev: e.data })), []);
  return { conversations: state, dispatch };
}
