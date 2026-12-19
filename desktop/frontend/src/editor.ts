import { remoteGuard, canAct, type Guard, type ServersState } from "./servers";

// The file editor's logic, apart from Monaco (which only the editor view
// loads): which language a file is, whether it can be edited, where a task's
// agent may be writing, the save/conflict state, and the unsaved text of each
// file tab.

// What monaco.languages.getLanguages() says about one language.
export type LanguageInfo = { id: string; extensions?: string[]; filenames?: string[] };

// The Monaco language of path: a whole file name a language claims first
// ("Dockerfile"), then the longest extension that fits, else plaintext.
// Matching ignores case, as Monaco's own does.
export function languageFor(path: string, languages: LanguageInfo[]): string {
  const name = (path.split("/").pop() ?? path).toLowerCase();
  for (const l of languages) {
    if (l.filenames?.some((f) => f.toLowerCase() === name)) return l.id;
  }
  let best = "";
  let id = "plaintext";
  for (const l of languages) {
    for (const ext of l.extensions ?? []) {
      const e = ext.toLowerCase();
      if (e.length > best.length && name.endsWith(e)) {
        best = e;
        id = l.id;
      }
    }
  }
  return id;
}

// Only text the window was sent whole is edited; a binary or truncated file
// stays a read-only view.
export function editable(file: { binary: boolean; truncated: boolean }): boolean {
  return !file.binary && !file.truncated;
}

// Whether root/rel lies inside a task's worktree, where orch's agent for that
// task may be writing: `<project>.worktrees/<task>/…` next to the project, or
// the legacy `<project>/.worktrees/<task>/…` (internal/worktree.Dir and
// LegacyDir). It cannot tell whether a dispatch is live, so it warns for any.
export function inTaskWorktree(root: string, rel: string): boolean {
  const parts = `${root}/${rel}`.split("/").filter(Boolean);
  // A folder named *.worktrees, then a task's folder, then something in it.
  return parts.slice(0, -2).some((p) => p.endsWith(".worktrees"));
}

// The save state of an open file: the version its text is based on (what
// Files.Read or the last Files.Write said) and how the last save went.
export type Save = { kind: "idle" } | { kind: "saving" } | { kind: "conflict"; disk: string } | { kind: "error"; message: string };
export type Doc = { version: string; save: Save };
export type DocEvent =
  | { type: "loaded"; version: string } // read (or read again) from disk
  | { type: "save" }
  | { type: "saved"; version: string }
  | { type: "conflict"; disk: string } // changed on disk since; disk is its version now ("" gone)
  | { type: "failed"; message: string }
  | { type: "dismiss" };

export function docReducer(d: Doc, e: DocEvent): Doc {
  switch (e.type) {
    case "loaded":
      return { version: e.version, save: { kind: "idle" } };
    case "save":
      return d.save.kind === "saving" ? d : { ...d, save: { kind: "saving" } };
    case "saved":
      return { version: e.version, save: { kind: "idle" } };
    case "conflict":
      return { ...d, save: { kind: "conflict", disk: e.disk } };
    case "failed":
      return { ...d, save: { kind: "error", message: e.message } };
    case "dismiss":
      return { ...d, save: { kind: "idle" } };
  }
}

// The event for what Files.Write answered.
export function writeOutcome(res: { conflict: boolean; version: string }): DocEvent {
  return res.conflict ? { type: "conflict", disk: res.version } : { type: "saved", version: res.version };
}

// Unsaved text by tab key (tabs.ts tabKey), so it outlives the tab's view
// when another tab is shown, and the tab bar and close can ask. base is the
// version the edits started from, for the conflict check on save. Listeners
// hear only when the set of dirty tabs changes, never per keystroke.
export type Draft = { text: string; base: string };
const drafts = new Map<string, Draft>();
const listeners = new Set<() => void>();
let snapshot: ReadonlySet<string> = new Set();

function changed() {
  snapshot = new Set(drafts.keys());
  listeners.forEach((fn) => fn());
}

export function keepDraft(key: string, d: Draft) {
  const fresh = !drafts.has(key);
  drafts.set(key, d);
  if (fresh) changed();
}

export function dropDraft(key: string) {
  if (drafts.delete(key)) changed();
}

export const draftOf = (key: string): Draft | undefined => drafts.get(key);

// The text a file tab opens with: its unsaved draft when it has one (even an
// emptied one), else what was read from disk. The editor and the read-only
// view shown while it loads both start from it.
export const openingText = (key: string, fileText: string): string => draftOf(key)?.text ?? fileText;
export const dirtyKeys = (): ReadonlySet<string> => snapshot;

// A remote buffer while its server is not connected (D23, FR-34): the text and
// the dirty state stay in drafts (nothing here drops them), the view turns
// read-only, and nothing is cached to disk.
export function bufferLocked(root: string, s: ServersState): boolean {
  return !canAct(root, s).ok;
}

// Whether the editor refuses typing: the file is not editable at all, or its
// server is not connected.
export function bufferReadOnly(file: { binary: boolean; truncated: boolean }, root: string, s: ServersState): boolean {
  return !editable(file) || bufferLocked(root, s);
}

export type SaveRequest = { ok: true; text: string; base: string } | Extract<Guard, { ok: false }>;

// What a save sends: the draft's text with the version it started from, so
// Files.Write runs FR-23's conflict check against the server's file as it is
// after a reconnect. While the server is not connected the save is refused.
export function saveRequest(key: string, root: string, s: ServersState): SaveRequest | undefined {
  const d = draftOf(key);
  if (!d) return undefined;
  const g = remoteGuard("save", root, s);
  return g.ok ? { ok: true, text: d.text, base: d.base } : g;
}

// Moves the unsaved draft of a tab whose file moved (tab keys change with the
// path); the dirty set is told, so the tab bar's dot follows.
export function moveDraft(fromKey: string, toKey: string) {
  const d = drafts.get(fromKey);
  if (!d || fromKey === toKey) return;
  drafts.delete(fromKey);
  drafts.set(toKey, d);
  changed();
}

// Monaco's view state (cursor, selection, scroll, folds) by tab key, kept when
// the editor unmounts so the tab comes back where it was. The state is opaque
// here: this module never imports Monaco. A mounted editor registers how to
// read its state, so a move can take it before the editor unmounts.
const viewStates = new Map<string, unknown>();
const liveViews = new Map<string, () => unknown>();

export function keepViewState(key: string, state: unknown) {
  if (state) viewStates.set(key, state);
}
export const viewStateOf = (key: string): unknown => viewStates.get(key);

/** Registers a mounted editor's way to read its view state; returns how to unregister. */
export function watchViewState(key: string, read: () => unknown): () => void {
  liveViews.set(key, read);
  return () => {
    if (liveViews.get(key) === read) liveViews.delete(key);
  };
}

/** Gives toKey the view state of fromKey (a mounted editor's current one first). */
export function moveViewState(fromKey: string, toKey: string) {
  if (fromKey === toKey) return;
  const state = liveViews.get(fromKey)?.() ?? viewStates.get(fromKey);
  viewStates.delete(fromKey);
  if (state) viewStates.set(toKey, state);
}

export function subscribeDrafts(fn: () => void): () => void {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}
