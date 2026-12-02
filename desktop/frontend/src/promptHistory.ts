// The prompts sent in a folder, for ↑/↓ in the composer: the last 100, text
// and mentions only (never an image), in localStorage per folder.

export const HISTORY_MAX = 100;

export type HistoryEntry = { text: string; mentions?: string[] };

// Where ↑/↓ are: index into the list (null: at the draft) and the draft that
// was being typed when navigation began.
export type Nav = { index: number | null; draft: HistoryEntry };

const clean = (e: HistoryEntry): HistoryEntry => (e.mentions?.length ? { text: e.text, mentions: [...e.mentions] } : { text: e.text });

// The list with e last: blank prompts and an immediate repeat are not kept.
export function remember(list: HistoryEntry[], e: HistoryEntry, max = HISTORY_MAX): HistoryEntry[] {
  if (!e.text.trim() || list[list.length - 1]?.text === e.text) return list;
  return [...list, clean(e)].slice(-max);
}

// One step up (older) or down (newer, then back to the draft); null when
// there is nowhere to go.
export function step(list: HistoryEntry[], nav: Nav, dir: "up" | "down", current: HistoryEntry): { nav: Nav; entry: HistoryEntry } | null {
  if (!list.length) return null;
  if (dir === "up") {
    const index = nav.index === null ? list.length - 1 : Math.max(0, nav.index - 1);
    const draft = nav.index === null ? current : nav.draft;
    return { nav: { index, draft }, entry: list[index] };
  }
  if (nav.index === null) return null;
  const index = nav.index + 1;
  if (index >= list.length) return { nav: { index: null, draft: nav.draft }, entry: nav.draft };
  return { nav: { index, draft: nav.draft }, entry: list[index] };
}

// Whether an arrow key walks the history rather than moving the caret: ↑ on
// an empty box or with the caret at the start, ↓ only while walking; either
// while the recalled prompt is unchanged. Never while a menu takes the
// arrows or an IME is composing.
export function wantsHistory(o: { key: string; text: string; caretStart: number; caretEnd: number; navigating: boolean; unchanged: boolean; popover: boolean; composing: boolean }): boolean {
  if (o.popover || o.composing) return false;
  const walking = o.navigating && o.unchanged;
  if (o.key === "ArrowUp") return walking || (o.caretStart === 0 && o.caretEnd === 0);
  if (o.key === "ArrowDown") return walking;
  return false;
}

type Store = { getItem(k: string): string | null; setItem(k: string, v: string): void };
const key = (root: string) => `orch.promptHistory:${root}`;
function defaultStore(): Store | null {
  try {
    return globalThis.localStorage ?? null;
  } catch {
    return null;
  }
}

export function loadHistory(root: string, store: Store | null = defaultStore()): HistoryEntry[] {
  try {
    const raw = store?.getItem(key(root));
    const list: unknown = raw ? JSON.parse(raw) : [];
    if (!Array.isArray(list)) return [];
    return list
      .filter((e): e is { text: string; mentions?: unknown } => typeof e?.text === "string")
      .map((e) => clean({ text: e.text, mentions: Array.isArray(e.mentions) ? e.mentions.filter((m): m is string => typeof m === "string") : undefined }))
      .slice(-HISTORY_MAX);
  } catch {
    return [];
  }
}

export function saveHistory(root: string, list: HistoryEntry[], store: Store | null = defaultStore()) {
  try {
    store?.setItem(key(root), JSON.stringify(list.slice(-HISTORY_MAX).map(clean)));
  } catch {
    // history is a convenience
  }
}
