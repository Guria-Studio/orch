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
};

// What waits to be sent. "flush" is a mark: all that was before it was answered.
type Drop = { type: "drop"; file: string; root: string; path: string };
type Waiting = { type: "keep"; file: string; draft: Draft } | Drop | { type: "flush"; file: ""; done: () => void };

const fileOf = (root: string, path: string) => JSON.stringify([root, path]);

export function createDraftStore({ api, scheduler, report }: { api: DraftsApi; scheduler: Scheduler; report: (input: ToastInput) => unknown }): DraftStore {
  let queue: Waiting[] = [];
  let sending = false;
  let listed: Promise<void> | null = null; // the one call to List
  let started = false; // it was answered, or failed: calls may go
  const pauses = new Map<string, () => void>(); // file → cancels the end of the pause after its Keep
  const failing = new Set<string>(); // files whose failed Keep was reported
  const undropped = new Map<string, Drop>(); // failed drops: their text is still in the file, and would come back

  const dropAgain = () => {
    queue.push(...undropped.values());
    undropped.clear();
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
      queue = [...queue.filter((w) => w.file !== file), { type: "drop", file, root, path }];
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
    sending = true;
    void (w.type === "keep" ? keep(w.file, w.draft) : drop(w)).then(() => {
      sending = false;
      pump();
    });
  }

  async function keep(file: string, d: Draft) {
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
    } catch (err) {
      if (failing.has(file)) return;
      failing.add(file);
      report({ ...errorToast(err), kind: "warning" });
    }
  }

  // One that fails goes again with the next change and in flush. It is not
  // reported: the code's text is about saving, and this text was let go.
  async function drop(d: Drop) {
    try {
      await api.Drop(d.root, d.path);
    } catch (err) {
      console.warn("orch: dropping a saved draft failed", err);
      if (!queue.some((w) => w.file === d.file)) undropped.set(d.file, d);
    }
  }

  async function list() {
    try {
      const saved = await api.List();
      for (const { root, path, text, base } of saved?.drafts ?? []) {
        // A drop that waits is of text typed since the page loaded, not of this
        // one, which nobody has seen yet.
        queue = queue.filter((w) => w.type !== "drop" || w.file !== fileOf(root, path));
        seedDraft(tabKey({ kind: "file", root, path }), { root, path, text, base });
      }
      // An error toast: it stays until dismissed, as the settings file's does.
      if (saved?.movedTo) report({ kind: "error", text: t("files.drafts.moved_aside", { path: saved.movedTo }) });
    } catch (err) {
      report({ ...errorToast(err), kind: "warning" });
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
