import type { SavedConversation } from "./models";
import type { Conversation, Item } from "./chat";
import { hostOf } from "./hosts";

// The server and session a conversation on `root` carries. A remote chat's id
// is "<server>:<session>" (ChatService); a local one has neither.
export function remoteIdentity(root: string, id: string): { server?: string; session?: string } {
  const server = hostOf(root);
  if (server === "local") return {};
  const prefix = `${server}:`;
  return { server, session: id.startsWith(prefix) ? id.slice(prefix.length) : id };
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

const KINDS = ["user", "agent", "thought", "tool", "permission", "plan", "note", "error"];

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
    items: items.map((it) => (it.kind === "permission" && !it.done ? { ...it, done: true } : it)),
    busy: false,
    dormant: true,
  };
}
