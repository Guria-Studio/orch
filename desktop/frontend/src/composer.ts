// The composer's pure parts: slash commands, @-mentions, images, and turning
// a draft into the prompt blocks the Go side sends (ChatService.SendBlocks).
import type { PromptBlock } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import { t } from "./i18n";

// ---- Fuzzy matching ---------------------------------------------------------

// How well query matches target, ignoring case: a prefix beats a substring
// beats letters in order (a subsequence); shorter targets and earlier matches
// win ties. null when it does not match. An empty query matches everything.
export function fuzzyScore(query: string, target: string): number | null {
  const q = query.toLowerCase();
  const t = target.toLowerCase();
  if (!q) return 0;
  if (t.startsWith(q)) return 3000 - t.length;
  const i = t.indexOf(q);
  if (i >= 0) return 2000 - i * 10 - t.length;
  let at = 0;
  let gaps = 0;
  for (const ch of q) {
    const j = t.indexOf(ch, at);
    if (j < 0) return null;
    gaps += j - at;
    at = j + 1;
  }
  return 1000 - gaps * 5 - t.length;
}

function rank<T>(list: T[], score: (x: T) => number | null): T[] {
  return list
    .map((x, i) => ({ x, i, s: score(x) }))
    .filter((r): r is { x: T; i: number; s: number } => r.s !== null)
    .sort((a, b) => b.s - a.s || a.i - b.i)
    .map((r) => r.x);
}

// ---- Slash commands ---------------------------------------------------------

export type Cmd = { name: string; description: string; input?: { hint: string } | null };

// The command name being typed: the text is a "/" at the very start and no
// space yet. null when the menu should not show.
export function slashQuery(text: string): string | null {
  const m = /^\/(\S*)$/.exec(text);
  return m ? m[1] : null;
}

// The agent's commands matching query, by name, best first.
export function rankCommands(cmds: Cmd[], query: string): Cmd[] {
  return rank(cmds, (c) => fuzzyScore(query, c.name));
}

// What the box holds once a command is picked: ACP agents take a command as a
// prompt whose text starts with "/name".
export const completeCommand = (name: string) => `/${name} `;

// ---- @-mentions -------------------------------------------------------------

// The mention being typed at caret: an "@" at the start of the text or after
// whitespace (never inside an email address), up to the caret, no space in it.
export function mentionAt(text: string, caret: number): { start: number; query: string } | null {
  for (let i = caret - 1; i >= 0; i--) {
    const ch = text[i];
    if (/\s/.test(ch)) return null;
    if (ch === "@") return i === 0 || /\s/.test(text[i - 1]) ? { start: i, query: text.slice(i + 1, caret) } : null;
  }
  return null;
}

export type PathHit = { path: string; name: string; dir: boolean };

// The files and folders matching query, best first: by name, then (lower) by
// path, shorter paths first among equals.
export function rankPaths(hits: PathHit[], query: string, limit = 20): PathHit[] {
  return rank(hits, (h) => {
    const byName = fuzzyScore(query, h.name);
    if (byName !== null) return byName * 10 - h.path.length;
    const byPath = fuzzyScore(query, h.path);
    return byPath === null ? null : (byPath - 1500) * 10 - h.path.length;
  }).slice(0, limit);
}

// The text with what was typed from start to caret replaced by the mention's
// token, "@path", and a space after it unless one follows; the caret after.
export function insertMention(text: string, start: number, caret: number, path: string): { text: string; caret: number } {
  const after = text.slice(caret);
  const token = `@${path}`;
  const sep = /^\s/.test(after) ? "" : " ";
  return { text: text.slice(0, start) + token + sep + after, caret: start + token.length + sep.length };
}

const boundary = (ch: string | undefined) => ch === undefined || /[\s,.;:!?)\]}"'`]/.test(ch);

// Where the tracked mentions sit in text: an "@" at the start or after
// whitespace, then a tracked path (the longest that fits), then the end, a
// space or punctuation.
export function mentionRanges(text: string, mentions: string[]): { start: number; end: number; path: string }[] {
  const paths = [...new Set(mentions)].filter(Boolean).sort((a, b) => b.length - a.length);
  const out: { start: number; end: number; path: string }[] = [];
  for (let i = 0; i < text.length; i++) {
    if (text[i] !== "@" || (i > 0 && !/\s/.test(text[i - 1]))) continue;
    const path = paths.find((p) => text.startsWith(p, i + 1) && boundary(text[i + 1 + p.length]));
    if (!path) continue;
    out.push({ start: i, end: i + 1 + path.length, path });
    i += path.length;
  }
  return out;
}

// The mentions whose token is still in text: deleting a token drops it.
export const pruneMentions = (text: string, mentions: string[]) => mentions.filter((m) => mentionRanges(text, [m]).length > 0);

// ---- Images -----------------------------------------------------------------

export const IMAGE_TYPES = ["image/png", "image/jpeg", "image/gif", "image/webp"];
export const MAX_IMAGE_BYTES = 5 * 1024 * 1024; // the Go side's cap too
export const MAX_IMAGES = 4;

// Why this image cannot be added to a message that already has count, or
// undefined when it can.
export function imageProblem(file: { type: string; size: number; name?: string }, count: number): string | undefined {
  if (count >= MAX_IMAGES) return t("chat.images.count");
  if (!IMAGE_TYPES.includes(file.type)) return t("chat.images.type");
  if (file.size > MAX_IMAGE_BYTES) return t("chat.images.size", { name: file.name || t("chat.images.the_image") });
  return undefined;
}

export function splitDataURL(url: string): { mimeType: string; data: string } | null {
  const m = /^data:([^;,]+);base64,(.*)$/s.exec(url);
  return m ? { mimeType: m[1], data: m[2] } : null;
}

// ---- Dragging a path from the file tree -------------------------------------

// The tree's rows put this on a drag; the composer turns it into a mention.
// Finder drops never carry it (Wails reports those as paths, apart).
export const PATH_DRAG_TYPE = "application/x-orch-path";
export type PathDrag = { root: string; path: string; dir: boolean };
type Transfer = { setData(type: string, value: string): void; getData(type: string): string; types: readonly string[] };

export function setPathDrag(dt: Transfer, d: PathDrag) {
  dt.setData(PATH_DRAG_TYPE, JSON.stringify(d));
  dt.setData("text/plain", `@${d.path}`);
}

export function readPathDrag(dt: Transfer): PathDrag | null {
  if (!dt.types.includes(PATH_DRAG_TYPE)) return null;
  try {
    const d = JSON.parse(dt.getData(PATH_DRAG_TYPE));
    return typeof d?.root === "string" && typeof d?.path === "string" && d.path ? { root: d.root, path: d.path, dir: !!d.dir } : null;
  } catch {
    return null;
  }
}

// abs relative to root when it is inside it (no "..", not root itself), else
// null. The Go side checks again; this only picks what to ask it for.
export function relInRoot(root: string, abs: string): string | null {
  const base = root.replace(/\/+$/, "") + "/";
  if (!abs.startsWith(base)) return null;
  const rel = abs.slice(base.length);
  if (!rel || rel.split("/").some((s) => s === ".." || s === ".")) return null;
  return rel;
}

// ---- Blocks -----------------------------------------------------------------

// What a message carries beyond its text: its blocks for ChatService.SendBlocks
// and its images as data URLs for the thread. undefined for plain text (no
// mention left in it, no image), which goes by ChatService.Send as before.
export type SendExtra = { blocks: PromptBlock[]; images: string[] };
export function draftExtra(text: string, mentions: string[], images: { mimeType: string; data: string }[]): SendExtra | undefined {
  if (!images.length && !mentionRanges(text, mentions).length) return undefined;
  return { blocks: toBlocks(text, mentions, images), images: images.map((i) => `data:${i.mimeType};base64,${i.data}`) };
}

// The prompt's blocks: the text, each mention a resource link where it was
// written (one link per path: a later token stays text), then the images.
export function toBlocks(text: string, mentions: string[], images: { mimeType: string; data: string }[]): PromptBlock[] {
  const out: PromptBlock[] = [];
  const seen = new Set<string>();
  let at = 0;
  for (const r of mentionRanges(text, mentions)) {
    if (seen.has(r.path)) continue;
    seen.add(r.path);
    if (r.start > at) out.push({ kind: "text", text: text.slice(at, r.start) });
    out.push({ kind: "resource_link", path: r.path });
    at = r.end;
  }
  if (at < text.length) out.push({ kind: "text", text: text.slice(at) });
  for (const img of images) out.push({ kind: "image", mimeType: img.mimeType, data: img.data });
  return out;
}
