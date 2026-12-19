// What the file tree shows while rows are dragged over it, and the clipboard
// behind Cut / Copy / Paste (docs/arch/007 C13; D13). Pure, so it is tested
// without a window: Files.tsx wires these to the DOM events.
import { normalize, refusal } from "../../fileTransfer";
import type { MenuItem } from "../fileMenu";

/** The row under the pointer: null is the tree's background (the project's root). */
export type DropRow = { path: string; dir: boolean } | null;
export type DropEffect = "copy" | "move";
export type Refusal = NonNullable<ReturnType<typeof refusal>>;

/** How long a closed folder must be hovered before it opens. */
export const HOVER_OPEN_MS = 1000;

const parentOf = (path: string) => (path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "");

/** The folder a drop on this row lands in: the folder itself, a file's own folder, the root for the background. */
export function dropDir(row: DropRow): string {
  if (!row) return "";
  return row.dir ? row.path : parentOf(row.path);
}

/** ⌥ copies, anything else moves. Read on every dragover, so pressing or releasing ⌥ mid-drag switches it. */
export const effectOf = (altKey: boolean): DropEffect => (altKey ? "copy" : "move");

export type Feedback = {
  dir: string; // where the drop would land
  effect: DropEffect;
  refused: Refusal | null;
  // What to set as dataTransfer.dropEffect: "none" for a refused target.
  dropEffect: DropEffect | "none";
  // Whether the target gets the highlight (a refused one does not).
  highlight: boolean;
};

/** What the tree shows for `items` dragged over `row`, with ⌥ pressed or not. */
export function feedback(items: string[], row: DropRow, altKey: boolean): Feedback {
  const dir = dropDir(row);
  const effect = effectOf(altKey);
  const refused = items.length ? refusal(items, dir) : null;
  return { dir, effect, refused, dropEffect: refused ? "none" : effect, highlight: !refused };
}

/**
 * Opens a closed folder once the pointer has stayed on it for `ms`. dragover
 * fires all the time, so hovering the same folder again does not restart the
 * wait; moving to another one (or off folders: null) does.
 */
export function hoverOpener(open: (path: string) => void, ms = HOVER_OPEN_MS) {
  let path: string | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const cancel = () => {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
    path = null;
  };
  return {
    over(next: string | null) {
      if (next === path) return;
      cancel();
      if (next === null) return;
      path = next;
      timer = setTimeout(() => {
        timer = undefined;
        path = null;
        open(next);
      }, ms);
    },
    cancel,
  };
}

/** What Cut or Copy remembers: the rows, the tree's root, and whether Paste moves them. */
export type Clip = { root: string; items: string[]; cut: boolean };

/** The rows Cut / Copy act on: the whole selection when the row is in it, else the row alone. */
export function clipItems(selected: ReadonlySet<string>, path: string): string[] {
  return selected.has(path) ? normalize([...selected]) : [path];
}

/** Whether `path` is waiting to be moved: it, or a folder above it, was cut. */
export function isCut(clip: Clip | null, root: string, path: string): boolean {
  return !!clip && clip.cut && clip.root === root && clip.items.some((i) => path === i || path.startsWith(i + "/"));
}

/** The menu with Cut beside Copy. */
export function withCut(items: MenuItem[], label: string): MenuItem[] {
  const i = items.findIndex((m) => m.kind === "item" && m.id === "copy");
  if (i < 0) return items;
  return [...items.slice(0, i + 1), { kind: "item", id: "cut", label }, ...items.slice(i + 1)];
}
