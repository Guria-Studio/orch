import { Drafts } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { draftOf, dirtyKeys, onDraftChange, seedDraft, type Draft } from "./editor";
import { t } from "./i18n";
import type { DraftList, SavedDraft } from "./models";
import { tabKey, type Tab } from "./tabs";
import { errorToast, realScheduler, toasts, type Scheduler, type ToastInput } from "./toasts";

// The copy on disk of the unsaved text (editor.ts drafts), so that it outlives
// the app (desktop/drafts.go keeps the file). Every change of a draft is sent
// there, one call at a time and in order; at the start of the page the drafts
// of the last launch come back.

const PAUSE_MS = 500; // between two Keeps of one file

export type DraftsApi = {
  List: () => PromiseLike<DraftList>;
  Keep: (draft: SavedDraft) => PromiseLike<void>;
  Drop: (root: string, path: string) => PromiseLike<void>;
};

export type DraftStore = {
  /** Puts the saved drafts back, once per page load, and answers a tab for every unsaved file. */
  restore: () => Promise<Tab[]>;
  /** Sends what waits now; resolves once it was answered, failures included. */
  flush: () => Promise<void>;
  /** Whether the last Keep of a file made its copy; undefined before any answer. */
  kept: (root: string, path: string) => boolean | undefined;
  /** Hears when what kept says changes; returns how to stop. */
  subscribe: (listener: () => void) => () => void;
};

// What waits to be sent. "flush" is a mark: all that was before it was answered.
type Drop = { type: "drop"; file: string; root: string; path: string };
type Waiting = { type: "keep"; file: string; draft: Draft } | Drop | { type: "flush"; file: ""; done: () => void };

// at: where its text is open by now, "" once it was let go.
type Copy = { file: string; at: string };

const fileOf = (root: string, path: string) => JSON.stringify([root, path]);

export function createDraftStore({ api, scheduler, report }: { api: DraftsApi; scheduler: Scheduler; report: (input: ToastInput) => unknown }): DraftStore {
  let queue: Waiting[] = [];
  let sending: Copy | null = null; // the call in flight, with the copy a Keep is making
  let listed: Promise<void> | null = null; // the one call to List
  let started = false; // it was answered, or failed: calls may go
  const pauses = new Map<string, () => void>(); // file → cancels the end of the pause after its Keep
  const failing = new Map<string, string>(); // files whose last Keep failed, which was reported → its code
  const undropped = new Map<string, Drop>(); // drops that failed or cannot go yet: their text is still in the file

  const outcomes = new Map<string, boolean>(); // file → its last Keep was answered without an error
  const listeners = new Set<() => void>();
  const record = (file: string, ok: boolean | undefined) => {
    if (outcomes.get(file) === ok) return;
    if (ok === undefined) outcomes.delete(file);
    else outcomes.set(file, ok);
    listeners.forEach((l) => l());
  };

  // Not one of a file with something newer waiting, which it would take.
  const dropLater = (d: Drop) => {
    if (!queue.some((w) => w.file === d.file)) undropped.set(d.file, d);
  };
  const dropAgain = () => {
    queue.push(...undropped.values());
    undropped.clear();
  };

  // The copies in the drafts file: file → its Copy's `at`. A moved text that
  // could not be kept in its new place has its only copy under an old name, and
  // no drop takes that one; unless the new place may hold secrets: then no copy
  // is to be left.
  const copies = new Map<string, string>();
  const onlyCopy = (d: Drop) => {
    const at = copies.get(d.file);
    return !!at && failing.has(at) && failing.get(at) !== "drafts.secret";
  };
  // The text open at `from` is at `to` now ("": let go). The drops of its
  // copies go behind the Keep of the new place.
  const follow = (from: string, to: string) => {
    const making = sending?.at === from ? sending.file : undefined;
    const late = queue.filter((w): w is Drop => w.type === "drop" && (copies.get(w.file) === from || w.file === making));
    queue = queue.filter((w) => !late.some((d) => d === w));
    for (const [file, at] of copies) if (at === from) copies.set(file, to);
    if (sending?.at === from) sending.at = to;
    late.forEach(dropLater);
  };

  onDraftChange((c) => {
    const { root, path } = c.type === "keep" ? c.draft : c;
    const file = fileOf(root, path);
    undropped.delete(file); // this change replaces that drop, which would take the new text
    if (c.type === "keep") {
      const next: Waiting = { type: "keep", file, draft: c.draft };
      // The last text takes the place of the one that waits.
      const at = queue.findIndex((w) => w.type === "keep" && w.file === file);
      if (at < 0) queue.push(next);
      else queue[at] = next;
    } else {
      record(file, undefined);
      queue = queue.filter((w) => w.file !== file);
      follow(file, c.to ? fileOf(c.to.root, c.to.path) : "");
      queue.push({ type: "drop", file, root, path });
    }
    dropAgain();
    pump();
  });

  // Whether what waits at i may go now. A Drop waits for every Keep before it,
  // one in its pause too: a move is a Keep of the new place and then a Drop of
  // the old one, and the text must be in the file all along.
  const ready = (w: Waiting, i: number): boolean => {
    const before = queue.slice(0, i);
    if (w.type === "flush") return !before.length;
    if (!started) return false;
    if (w.type === "drop") return !before.some((x) => x.type === "keep");
    return !before.some((x) => x.file === w.file) && (!pauses.has(w.file) || queue.slice(i).some((x) => x.type === "flush"));
  };

  function pump() {
    if (sending) return;
    const i = queue.findIndex(ready);
    if (i < 0) return;
    const [w] = queue.splice(i, 1);
    if (w.type === "flush") {
      w.done();
      return pump();
    }
    if (w.type === "drop" && onlyCopy(w)) {
      dropLater(w);
      return pump();
    }
    const copy = (sending = { file: w.file, at: w.type === "keep" ? w.file : "" });
    void (w.type === "keep" ? keep(copy, w.draft) : drop(w)).then(() => {
      sending = null;
      pump();
    });
  }

  async function keep(copy: Copy, d: Draft) {
    const { file } = copy;
    pauses.get(file)?.();
    pauses.set(
      file,
      scheduler.after(PAUSE_MS, () => {
        pauses.delete(file);
        pump();
      }),
    );
    try {
      await api.Keep({ root: d.root, path: d.path, text: d.text, base: d.base, savedAt: "" }); // savedAt is the Go side's to set
      failing.delete(file);
      copies.set(file, copy.at);
      record(file, true);
    } catch (err) {
      const toast = errorToast(err);
      if (!failing.has(file)) report({ ...toast, kind: "warning" });
      failing.set(file, toast.code ?? "");
      record(file, false);
    }
  }

  // One that fails goes again with the next change and in flush. It is not
  // reported: the code's text is about saving, and this text was let go.
  async function drop(d: Drop) {
    try {
      await api.Drop(d.root, d.path);
      copies.delete(d.file);
    } catch (err) {
      console.warn("orch: dropping a saved draft failed", err);
      dropLater(d);
    }
  }

  async function list() {
    try {
      const saved = await api.List();
      for (const { root, path, text, base } of saved?.drafts ?? []) {
        // A drop that waits is of text typed since the page loaded, not of this
        // one, which nobody has seen yet.
        const file = fileOf(root, path);
        queue = queue.filter((w) => w.type !== "drop" || w.file !== file);
        copies.set(file, file);
        seedDraft(tabKey({ kind: "file", root, path }), { root, path, text, base });
      }
      // An error toast, as the one below: it stays until dismissed.
      if (saved?.movedTo) report({ kind: "error", text: t("files.drafts.moved_aside", { path: saved.movedTo }) });
    } catch (err) {
      report(errorToast(err, (reason) => t("files.drafts.not_read", { reason })));
    }
    started = true;
    pump();
  }

  return {
    async restore() {
      await (listed ??= list());
      return [...dirtyKeys()].map((key) => {
        const { root, path } = draftOf(key)!;
        return { kind: "file", root, path };
      });
    },
    kept: (root, path) => outcomes.get(fileOf(root, path)),
    subscribe: (listener) => {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    flush: () =>
      new Promise((done) => {
        dropAgain();
        queue.push({ type: "flush", file: "", done });
        pump();
      }),
  };
}

/** The window's drafts. */
export const draftStore = createDraftStore({ api: Drafts, scheduler: realScheduler, report: toasts.push });
