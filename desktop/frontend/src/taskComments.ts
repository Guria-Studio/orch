import { useSyncExternalStore } from "react";
import type { GitLine } from "./models";
import { parsePatch, type TaskDiffFile } from "./taskDiff";
import { taskBase, errorText } from "./taskApi";
import type { ProjectRef } from "./api";

// Comments on lines of a task's diff, sent together back to its agent
// (POST …/task/{id}/comments). The drafts live here, outside the panel, one
// list per task, so a refresh, another tab or project, or a failed send loses
// none. ponytail: in memory, so closing the app drops them.

// The server's limits (internal/project/comments.go), in characters.
export const MAX_COMMENTS = 30;
export const MAX_TEXT = 1000;
export const MAX_CODE = 200;

export type Anchor = { path: string; line: number; side: "new" | "old"; code: string };
// text is what was saved; typing is set while the line's box is open.
export type Entry = Anchor & { id: string; text: string; typing?: string };
// old: the server's orch has no such route.
export type SendError = { old: boolean; detail: string };
export type Drafts = { entries: Entry[]; error: SendError | null; sending: boolean };

/** The first max characters, never half of one. */
export const cut = (s: string, max: number) => (s.length <= max ? s : Array.from(s).slice(0, max).join(""));

/** What a comment on a diff row points at: the old side only for a removed one. */
export function anchor(path: string, l: GitLine): Anchor | null {
  if (l.kind === "meta") return null;
  const old = l.kind === "del";
  return { path, side: old ? "old" : "new", line: old ? l.oldNo : l.newNo, code: cut(l.text.replace(/\r$/, ""), MAX_CODE) };
}

export const anchorId = (a: Anchor) => JSON.stringify([a.path, a.side, a.line, a.code]);
export const draftsKey = (project: ProjectRef, taskId: string) => taskBase(project, taskId);
export const savedCount = (entries: Entry[]) => entries.filter((e) => e.text).length;

/** The drafts whose line the diff no longer has, or has with other code. */
export function staleIds(files: TaskDiffFile[], entries: Entry[]): Set<string> {
  const paths = new Set(entries.map((e) => e.path));
  const shown = new Set(
    files
      .filter((f) => paths.has(f.path))
      .flatMap((f) => parsePatch(f.patch ?? "").flatMap((h) => h.lines.map((l) => anchor(f.path, l))))
      .flatMap((a) => (a ? [anchorId(a)] : [])),
  );
  return new Set(entries.filter((e) => !shown.has(e.id)).map((e) => e.id));
}

const NONE: Drafts = { entries: [], error: null, sending: false };
const store = new Map<string, Drafts>();
const listeners = new Set<() => void>();

export const getDrafts = (key: string) => store.get(key) ?? NONE;

function set(key: string, change: Partial<Drafts>) {
  store.set(key, { ...getDrafts(key), ...change });
  for (const l of listeners) l();
}
const edit = (key: string, id: string, change: (e: Entry) => Entry) =>
  // An entry with neither text nor an open box is gone.
  set(key, { entries: getDrafts(key).entries.map((e) => (e.id === id ? change(e) : e)).filter((e) => e.text || e.typing !== undefined) });

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => void listeners.delete(l);
};
export const useDrafts = (key: string) => useSyncExternalStore(subscribe, () => getDrafts(key));

export function openBox(key: string, a: Anchor) {
  const id = anchorId(a);
  const { entries } = getDrafts(key);
  if (entries.some((e) => e.id === id)) edit(key, id, (e) => ({ ...e, typing: e.typing ?? e.text }));
  else set(key, { entries: [...entries, { ...a, id, text: "", typing: "" }] });
}

// Kept without telling anyone: the box draws its own text, and a diff of
// thousands of lines is not drawn again on every key.
export function typeInBox(key: string, id: string, text: string) {
  const e = getDrafts(key).entries.find((e) => e.id === id);
  if (e) e.typing = text;
}

export const cancelBox = (key: string, id: string) => edit(key, id, ({ typing: _, ...e }) => e);
export const removeEntry = (key: string, id: string) => set(key, { entries: getDrafts(key).entries.filter((e) => e.id !== id) });

export function saveBox(key: string, id: string) {
  const { entries } = getDrafts(key);
  const e = entries.find((e) => e.id === id);
  const text = cut((e?.typing ?? "").trim(), MAX_TEXT);
  if (!e || !text || (!e.text && savedCount(entries) >= MAX_COMMENTS)) return;
  edit(key, id, ({ typing: _, ...e }) => ({ ...e, text }));
}

/** Sends the saved drafts and drops them. null when they were not sent: they stay, and the drafts say why. */
export async function sendComments(key: string, url: string): Promise<{ message?: string } | null> {
  const sent = getDrafts(key).entries.filter((e) => e.text);
  if (sent.length === 0 || getDrafts(key).sending) return null;
  set(key, { sending: true, error: null });
  try {
    const res = await fetch(`${url}/comments`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ comments: sent.map(({ path, line, side, code, text }) => ({ path, line, side, code, text })), client: "desktop" }),
    });
    const body = await res.text();
    let data: { message?: string; detail?: string } = {};
    try {
      data = JSON.parse(body) ?? {};
    } catch {
      data = { detail: body };
    }
    if (!res.ok) {
      const detail = (data.detail || String(res.status)).replace(/^the comments were not sent: /, "");
      // An orch with no such route answers its API's bare "not found".
      set(key, { sending: false, error: { old: res.status === 405 || (res.status === 404 && /^not found\s*$/i.test(detail)), detail } });
      return null;
    }
    // What was written or changed while it went stays.
    const gone = new Map(sent.map((e) => [e.id, e.text]));
    set(key, {
      sending: false,
      entries: getDrafts(key)
        .entries.map((e) => (gone.get(e.id) === e.text ? { ...e, text: "" } : e))
        .filter((e) => e.text || e.typing !== undefined),
    });
    return data;
  } catch (err) {
    set(key, { sending: false, error: { old: false, detail: errorText(err) } });
    return null;
  }
}
