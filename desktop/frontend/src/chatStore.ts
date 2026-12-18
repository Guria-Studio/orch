import type { SavedConversation } from "./models";
import type { Conversation, Item } from "./chat";
import { canAct, type ServersState } from "./servers";
import { hostOf } from "./hosts";

// The server and session a conversation on `root` carries. A remote chat's id
// is "<server>:<session>" (ChatService); a local one has neither.
export function remoteIdentity(root: string, id: string): { server?: string; session?: string } {
  const server = hostOf(root);
  if (server === "local") return {};
  const prefix = `${server}:`;
  return { server, session: id.startsWith(prefix) ? id.slice(prefix.length) : id };
}

// What resuming a saved conversation does (D21, FR-46, FR-47, FR-50):
//  - local: open an agent as before;
//  - attach: its server is connected and still lists its session, so reattach
//    from the last sequence (a saved file has none: from 0, into an empty thread);
//  - open: connected but the session is gone, so open a new one on the same
//    server and folder;
//  - offline: the server is not connected, so say so (the coded remote.offline).
export type ResumePlan =
  | { action: "local" }
  | { action: "attach"; id: string; from: number; reset: boolean }
  | { action: "open"; server: string; root: string }
  | { action: "offline"; code: "remote.offline"; params: { server: string; state: string; since: string } };

// Where a reattach of c starts. A conversation that has applied events resumes
// after the last one; one read from disk (items but no sequence) takes the
// whole backlog again and so starts from an empty thread (chat.ts forReplay),
// or each message would show twice. One with nothing yet starts from 0.
export function reattachPlan(c: Pick<Conversation, "seq" | "items">): { from: number; reset: boolean } {
  if (c.seq !== undefined) return { from: c.seq, reset: false };
  return { from: 0, reset: c.items.length > 0 };
}

// `live` is the session ids the server lists now (Servers.Sessions); it is
// only consulted when the server is connected. Pure.
export function resumePlan(c: Conversation, s: ServersState, live: readonly string[]): ResumePlan {
  if (!c.server) return { action: "local" };
  const can = canAct(c.root, s);
  if (!can.ok) return { action: "offline", code: can.code, params: can.params };
  if (c.session && live.includes(c.session)) {
    const { from, reset } = reattachPlan(c);
    return { action: "attach", id: c.id, from, reset };
  }
  return { action: "open", server: c.server, root: c.root };
}

// What goes between a conversation in the window and its file on disk
// (ChatService.Save / Saved, desktop/chat_store.go).

// The transcript as it is saved: everything but the images' data. A pasted
// image is up to 5 MB of base64 and the file is rewritten at each save, so a
// message keeps only how many it had; the thread says they were not kept.
export function savedItems(items: Item[]): Item[] {
  return items.map((it) => {
    if (it.kind !== "user" || !it.images?.length) return it;
    const { images, ...rest } = it;
    return { ...rest, imagesLeftOut: images.length + (it.imagesLeftOut ?? 0) };
  });
}

// When to save c: a string that changes when a message is sent and when a
// turn ends, and stays the same while the answer streams. null is never: a
// conversation nothing was said in, or one just read from disk.
export function saveMark(c: Conversation): string | null {
  if (c.dormant) return null;
  const said = c.items.filter((it) => it.kind === "user").length;
  return said ? `${said}:${c.busy ? "running" : "idle"}` : null;
}

const KINDS = ["user", "agent", "thought", "tool", "permission", "plan", "note", "error", "show"];

// A saved conversation as the window shows it before its agent runs again:
// the transcript, readable, and nothing of a session (no options, no
// commands). Items that are not ones the thread draws are dropped, so a file
// edited by hand cannot break it.
export function fromSaved(sv: SavedConversation): Conversation {
  const raw: unknown = sv.items;
  const items = (Array.isArray(raw) ? raw : []).filter((it): it is Item => !!it && typeof it === "object" && KINDS.includes(it.kind));
  return {
    id: sv.id,
    projectId: sv.folder,
    root: sv.folder,
    // A conversation on a server keeps it and its session; an old file has
    // neither, so the qualified folder says which server.
    ...(sv.server || hostOf(sv.folder) !== "local"
      ? { server: sv.server || hostOf(sv.folder), session: sv.session || remoteIdentity(sv.folder, sv.id).session }
      : {}),
    agent: sv.agentName || sv.agent,
    agentId: sv.agent,
    version: "",
    options: [],
    title: sv.title,
    // A permission card nobody answered before the app closed can no longer
    // be answered: its request went with the agent.
    // Likewise an Options nobody answered: its call ended with the agent.
    items: items.map((it) =>
      it.kind === "permission" && !it.done ? { ...it, done: true } : it.kind === "show" && it.shown?.wait && !it.done ? { ...it, done: { outcome: "cancelled" } } : it,
    ),
    busy: false,
    dormant: true,
  };
}
