import { useEffect, useReducer } from "react";
import { Events } from "@wailsio/runtime";
import "../bindings/events";
import type { ChatEvent } from "./models";
import type { AvailableCommand, PermissionOption } from "../bindings/github.com/Guria-Studio/orch/internal/acp/models";
import type { Capabilities } from "../bindings/github.com/Guria-Studio/orch/internal/chat/models";
import { emptyQueue, nextToSend, queueReducer, type QueueAction, type QueueState } from "./promptQueue";
import { draftExtra, type SendExtra } from "./composer";
import { t } from "./i18n";
import { stopReasonText } from "./chatView";
import { toastError } from "./toasts";
import { hostOf, type HostId } from "./hosts";
import { canAct, type CanAct, type ServersState } from "./servers";
import { hidesTool, type ShowDone, type Shown } from "./show";
import { applyStateUpdate, normalizeState, type Modes, type SessionOption, type SessionState, type Usage } from "./sessionOptions";

// What a conversation shows, built from the agent's ACP events.
export type ToolBody = { type: "text"; text: string } | { type: "diff"; path: string; oldText: string; newText: string };

// How a turn ended: when (ms) and the stop reason ("end_turn", "cancelled",
// another ACP stop reason, or "error").
export type TurnEnd = { at: number; reason: string };

export type Item =
  // at: when it was sent (ms); end: how its turn ended; images: data URLs, in
  // memory only; imagesLeftOut: how many it had before it was saved without them
  | { kind: "user"; text: string; at?: number; end?: TurnEnd; images?: string[]; imagesLeftOut?: number }
  | { kind: "agent"; text: string; at?: number } // at: when it began
  | { kind: "thought"; text: string }
  | { kind: "tool"; id: string; title: string; status: string; body: ToolBody[]; toolKind?: string; hidden?: boolean } // toolKind: the ACP kind (read, edit, search, ...); hidden: an orch_show call its component stands for (D6)
  | { kind: "show"; id: string; shown: Shown; done?: ShowDone } // an orch_show component; done: how a waiting one ended
  | { kind: "permission"; id: string; title: string; options: PermissionOption[]; choice?: string; done: boolean }
  | { kind: "plan"; entries: { content: string; status: string }[] }
  | { kind: "note" | "error"; text: string };

export type Conversation = {
  id: string; // the Go side's session key
  projectId: string;
  root: string; // the folder, qualified (remote://<server>/<path>) when it lives on a server
  server?: string; // the server it runs on; absent for a local one
  session?: string; // the server's own session id, what Attach takes again
  seq?: number; // the last server sequence applied to items; what a reattach resumes from
  agent: string;
  agentId?: string; // the id it was started with (claude-acp…), for its logo
  version: string;
  options: SessionOption[]; // the agent's config options as it last reported them
  modes?: Modes; // the modes it advertised (session/new), with the current one
  usage?: Usage; // the context window and cost of its last usage_update
  model?: string; // the model a _meta named
  title: string;
  items: Item[];
  busy: boolean;
  cost?: string;
  commands?: AvailableCommand[]; // the agent's latest slash commands; undefined until it sends some
  capabilities?: Capabilities; // what it accepts in a message (images…)
  queue?: QueueState; // follow-ups typed while a turn runs
  dormant?: boolean; // read from disk at launch: no agent runs for it until the next message (chatStore.ts)
  turnOver?: boolean; // a turn ended while it was still dormant (a reloaded page)
};

type Action =
  | { type: "add"; conversation: Conversation }
  | { type: "say"; id: string; text: string; images?: string[] }
  | { type: "queue"; id: string; action: QueueAction }
  | { type: "event"; ev: ChatEvent }
  | { type: "set"; id: string; patch: Partial<Conversation> }
  | { type: "note"; id: string; text: string }
  | { type: "cut"; id: string; note: string } // noteCut
  | { type: "refused"; id: string } // the message just said was not taken
  // A conversation the Go side still runs, taken back after a reload; added
  // is the one to show when the window has none.
  | { type: "rejoin"; id: string; patch: Partial<Conversation>; note?: string; added?: Conversation }
  | { type: "remove"; id: string };

type State = Record<string, Conversation>;

// The fields a show and a show_done event carry (internal/chat Event.Show,
// Event.Outcome), typed here so this file reads them whatever the generated
// bindings say.
type ShowFields = { show?: Shown; outcome?: string };

const textOf = (c: any): string => (c?.type === "text" ? c.text ?? "" : "");

function toolBody(content: any[] | undefined): ToolBody[] {
  const out: ToolBody[] = [];
  for (const c of content ?? []) {
    if (c?.type === "diff") out.push({ type: "diff", path: c.path ?? "", oldText: c.oldText ?? "", newText: c.newText ?? "" });
    else if (c?.type === "content" && textOf(c.content)) out.push({ type: "text", text: textOf(c.content) });
  }
  return out;
}

// Where a conversation runs: "local" or the server of its folder's root.
export const chatHost = (c: Pick<Conversation, "root">): HostId => hostOf(c.root);

export const stateOf = (c: Conversation): SessionState => ({ options: c.options, ...(c.modes ? { modes: c.modes } : {}), ...(c.usage ? { usage: c.usage } : {}), ...(c.model ? { model: c.model } : {}) });

// c with the session state ChatService.State (or Open) answered, whole.
export function withState(c: Conversation, raw: unknown): Conversation {
  const st = normalizeState(raw);
  return { ...c, options: st.options, modes: st.modes, usage: st.usage, model: st.model };
}

// The commands of an answer about a session, as a patch: an empty list there
// means none arrived yet, so it changes nothing. Only the agent's own update
// (apply) says it has none.
export const heard = (commands?: AvailableCommand[] | null): { commands?: AvailableCommand[] } => (commands?.length ? { commands } : {});

// The last request id (a permission's, or a show's that waits) still without
// an answer, -1 for none. Ids are a counter of each agent process, which the
// thread outlives: an older one, or a show that never waits, can have the same.
function waiting(items: Item[], kind: "permission" | "show", id?: string): number {
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if ((it.kind === "permission" || (it.kind === "show" && it.shown.wait)) && it.kind === kind && it.id === id && !it.done) return i;
  }
  return -1;
}

// apply folds one event into the conversation's items.
export function apply(c: Conversation, ev: ChatEvent["event"], now = Date.now()): Conversation {
  const items = [...c.items];
  const last = items[items.length - 1];
  switch (ev.kind) {
    case "update": {
      const u = (ev.update as any)?.update ?? {};
      // The options, mode, usage and model the update changes.
      const st = applyStateUpdate(stateOf(c), u);
      if (st) c = { ...c, options: st.options, modes: st.modes, usage: st.usage, model: st.model };
      switch (u.sessionUpdate) {
        case "agent_message_chunk":
        case "agent_thought_chunk": {
          const kind = u.sessionUpdate === "agent_message_chunk" ? "agent" : "thought";
          if (last?.kind === kind) items[items.length - 1] = { ...last, text: last.text + textOf(u.content) };
          else items.push(kind === "agent" ? { kind, text: textOf(u.content), at: now } : { kind, text: textOf(u.content) });
          break;
        }
        case "tool_call":
        case "tool_call_update": {
          const i = items.findIndex((it) => it.kind === "tool" && it.id === u.toolCallId);
          if (i < 0) {
            items.push({ kind: "tool", id: u.toolCallId, title: u.title ?? t("chat.thread.tool"), status: u.status ?? "pending", body: toolBody(u.content), ...(u.kind ? { toolKind: u.kind } : {}) });
          } else {
            const t = items[i] as Extract<Item, { kind: "tool" }>;
            const body = toolBody(u.content);
            items[i] = { ...t, title: u.title ?? t.title, status: u.status ?? t.status, body: body.length ? body : t.body, ...(u.kind ? { toolKind: u.kind } : {}) };
          }
          break;
        }
        case "plan":
          if (last?.kind === "plan") items[items.length - 1] = { kind: "plan", entries: u.entries ?? [] };
          else items.push({ kind: "plan", entries: u.entries ?? [] });
          break;
        case "available_commands_update":
          return { ...c, commands: Array.isArray(u.availableCommands) ? u.availableCommands : [] };
        case "usage_update":
          if (u.cost) return { ...c, cost: `${Number(u.cost.amount).toFixed(4)} ${u.cost.currency}` };
          return c;
        case "config_option_update":
        case "current_mode_update":
          return c;
        default:
          return c;
      }
      return { ...c, items };
    }
    case "permission": {
      const p = ev.permission;
      if (!p) return c;
      items.push({ kind: "permission", id: p.id, title: (p.toolCall as any)?.title ?? t("chat.thread.asks_permission"), options: p.options ?? [], done: false });
      return { ...c, items };
    }
    case "permission_done": {
      const i = waiting(items, "permission", ev.permission?.id);
      if (i >= 0) items[i] = { ...(items[i] as Extract<Item, { kind: "permission" }>), done: true, choice: ev.choice };
      return { ...c, items };
    }
    case "show": {
      // A component orch mcp resolved, drawn where it arrives (D6). The tool
      // row of this turn that names orch_show stands for the same call, so
      // it is hidden; an agent whose title does not match keeps its row.
      const shown = (ev as ShowFields).show;
      if (!shown || typeof shown.id !== "string") return c;
      for (let i = items.length - 1; i >= 0; i--) {
        const it = items[i];
        if (it.kind === "user") break;
        if (it.kind === "tool" && !it.hidden && hidesTool(it.title)) {
          items[i] = { ...it, hidden: true };
          break;
        }
      }
      items.push({ kind: "show", id: shown.id, shown });
      return { ...c, items };
    }
    case "show_done": {
      const e = ev as ShowFields & { choice?: string };
      const i = waiting(items, "show", e.show?.id);
      if (i < 0) return c;
      items[i] = { ...(items[i] as Extract<Item, { kind: "show" }>), done: { outcome: e.outcome || "cancelled", ...(e.choice ? { choice: e.choice } : {}) } };
      return { ...c, items };
    }
    case "state":
      // The session's state after a change the window asked for.
      return withState(c, ev.state);
    case "ended":
      // The agent's process ended on its own (it crashed or quit; #819): the
      // conversation's last event, after the running turn's end. Nothing
      // runs any more, so no turn is marked.
      items.push({ kind: "error", text: t("chat.thread.agent_ended", { reason: ev.error || "?" }) });
      return { ...c, items, busy: false };
    case "turn_end": {
      // The user message that began the turn remembers how and when it ended.
      for (let i = items.length - 1; i >= 0; i--) {
        const it = items[i];
        if (it.kind === "user") {
          items[i] = { ...it, end: { at: now, reason: ev.error ? "error" : ev.stopReason || "end_turn" } };
          break;
        }
      }
      if (ev.error) items.push({ kind: "error", text: ev.error });
      else if (ev.stopReason && ev.stopReason !== "end_turn") items.push({ kind: "note", text: t("chat.thread.turn_ended", { reason: stopReasonText(ev.stopReason) }) });
      return { ...c, items, busy: false };
    }
  }
  return c;
}

// applyEvent folds one "chat" event into c, once. A remote conversation's
// events carry the server's sequence: one at or below the last applied is a
// replay of what c already shows (a reattach overlaps what was delivered), and
// is dropped. A local event has no sequence, nor has what a server sends beside
// its log at every attach: the state, and the requests that still wait, which
// are dropped where c shows them already. (ev.gap, the events the server
// could not deliver, is not surfaced yet: it needs a message in en/es/pt.)
export function applyEvent(c: Conversation, ev: ChatEvent, now = Date.now()): Conversation {
  const seq = ev.seq ?? 0;
  if (seq <= 0) {
    const { kind, permission } = ev.event;
    const id = kind === "permission" ? permission?.id : (ev.event as ShowFields).show?.id;
    if (c.server && (kind === "permission" || kind === "show") && waiting(c.items, kind, id) >= 0) return c;
    return apply(c, ev.event, now);
  }
  if (seq <= (c.seq ?? 0)) return c;
  return { ...apply(c, ev.event, now), seq };
}

// c with note after what it shows, where part of its last question's answer
// may be missing: that turn has no end here, or sure (the caller knows). Once
// a question.
export function noteCut(c: Conversation, note: string, sure = false): Conversation {
  let cut = sure;
  for (let i = c.items.length - 1; i >= 0; i--) {
    const it = c.items[i];
    if (it.kind === "note" && it.text === note) return c;
    if (it.kind !== "user") continue;
    cut ||= !it.end;
    break;
  }
  return cut ? { ...c, items: [...c.items, { kind: "note", text: note }] } : c;
}

// c ready for a full replay: an empty thread, no sequence, the turn state the
// replay will rebuild.
export function forReplay(c: Conversation): Conversation {
  const { seq: _seq, ...rest } = c;
  return { ...rest, items: [], busy: false, dormant: false };
}

// The permission request c is waiting on, if any: the replay of a request the
// user never answered shows it again.
export function pendingPermission(c: Pick<Conversation, "items">): Extract<Item, { kind: "permission" }> | undefined {
  for (const it of c.items) if (it.kind === "permission" && !it.done) return it;
  return undefined;
}

// Whether c can send a message now: a remote conversation only while its
// server is connected (FR-47), otherwise the coded remote.offline refusal.
export function canSend(c: Pick<Conversation, "root">, s: ServersState): CanAct {
  return canAct(c.root, s);
}

export function reduce(state: State, a: Action): State {
  switch (a.type) {
    case "add":
      return { ...state, [a.conversation.id]: a.conversation };
    case "say": {
      const c = state[a.id];
      if (!c) return state;
      const said: Item = a.images?.length ? { kind: "user", text: a.text, at: Date.now(), images: a.images } : { kind: "user", text: a.text, at: Date.now() };
      return { ...state, [a.id]: { ...c, busy: true, title: c.title || a.text.slice(0, 60), items: [...c.items, said] } };
    }
    case "queue": {
      const c = state[a.id];
      return c ? { ...state, [a.id]: { ...c, queue: queueReducer(c.queue ?? emptyQueue, a.action) } } : state;
    }
    case "event": {
      const c = state[a.ev.session];
      if (!c) return state;
      const next = applyEvent(c, a.ev);
      const over = c.dormant && (a.ev.event.kind === "turn_end" || a.ev.event.kind === "ended");
      return { ...state, [c.id]: over ? { ...next, turnOver: true } : next };
    }
    case "set": {
      const c = state[a.id];
      return c ? { ...state, [a.id]: { ...c, ...a.patch } } : state;
    }
    case "note": {
      const c = state[a.id];
      return c ? { ...state, [a.id]: { ...c, items: [...c.items, { kind: "note", text: a.text }] } } : state;
    }
    case "cut": {
      const c = state[a.id];
      return c ? { ...state, [a.id]: noteCut(c, a.note) } : state;
    }
    case "refused": {
      const c = state[a.id];
      if (!c) return state;
      const i = c.items.length - 1;
      const it = c.items[i];
      const items: Item[] = it?.kind === "user" && !it.end ? [...c.items.slice(0, i), { ...it, end: { at: Date.now(), reason: "error" } }] : c.items;
      return { ...state, [a.id]: { ...c, busy: false, items } };
    }
    case "rejoin": {
      const had = state[a.id];
      // One woken or started meanwhile is newer than what Live answered.
      if (had && (!had.dormant || had.busy)) return state;
      const c = had ?? a.added;
      if (!c) return state;
      // The note only where something may be missing: a turn running, one that
      // ended meanwhile, or a message whose turn nobody saw end.
      const { items } = a.note ? noteCut(c, a.note, a.patch.busy || c.turnOver) : c;
      // A turn that ended while Live was on its way is over, whatever it says.
      return { ...state, [a.id]: { ...c, ...a.patch, busy: !!a.patch.busy && !c.turnOver, items } };
    }
    case "remove": {
      const { [a.id]: _gone, ...rest } = state;
      return rest;
    }
  }
}

// Sends each conversation's queued follow-ups, one as each turn ends, whether
// or not its tab is showing. A send that fails goes back first in the queue,
// which pauses; the reason is a toast.
export function useQueueRunner(conversations: State, dispatch: (a: Action) => void, send: (id: string, text: string, extra?: SendExtra) => Promise<void>) {
  useEffect(() => {
    for (const c of Object.values(conversations)) {
      const next = c.queue ? nextToSend(c.queue, c.busy) : null;
      if (!next) continue;
      dispatch({ type: "queue", id: c.id, action: { type: "dequeue" } });
      send(c.id, next.text, draftExtra(next.text, next.mentions, next.images)).catch((err) => {
        toastError(err);
        dispatch({ type: "queue", id: c.id, action: { type: "requeue", item: next } });
      });
    }
  }, [conversations]);
}

// The window's conversations, fed by the Go side's "chat" events.
export function useConversations() {
  const [state, dispatch] = useReducer(reduce, {});
  useEffect(() => Events.On("chat", (e) => dispatch({ type: "event", ev: e.data })), []);
  return { conversations: state, dispatch };
}
