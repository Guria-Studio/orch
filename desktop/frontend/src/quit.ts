import { Quit } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { draftStore, type DraftStore } from "./draftStore";
import { draftOf } from "./editor";
import type { QuitAsk, UnsavedFile } from "./models";
import { tabKey } from "./tabs";
import { realScheduler, toastError, type Scheduler } from "./toasts";

// The question before quitting (desktop/quit.go): the Go side emits
// "quit-asked", waits for Ack while the page puts it on screen
// (shell/QuitDialog.tsx) and then for the person's Answer. Only the newest
// round counts there, so only that one is acked and answered here.

// How long a yes waits for the drafts file.
const FLUSH_LIMIT_MS = 2000;

export type QuitApi = {
  Ack: (round: number) => PromiseLike<void>;
  Answer: (round: number, quit: boolean, withoutInstalling: boolean) => PromiseLike<void>;
};

export type QuitStore = {
  subscribe: (listener: () => void) => () => void;
  /** The question to show, or null. */
  snapshot: () => QuitAsk | null;
  /** The "quit-asked" event; a round that is not newer is ignored. */
  onQuitAsked: (ev: QuitAsk) => void;
  /** The dialog shows the question of round. */
  ack: (round: number) => void;
  /**
   * Answers the question on screen and closes it. A yes that finds that a copy
   * shown as kept has failed shows the question again instead, once per round.
   */
  answer: (quit: boolean, withoutInstalling?: boolean) => void;
  /** Whether a file's text is on disk: what its last Keep said, else what the event said. */
  isKept: (f: UnsavedFile) => boolean;
  /** Hears when what isKept says may have changed; returns how to stop. */
  subscribeKept: (listener: () => void) => () => void;
};

/** The files of q the page still has a draft for: a renamed one is listed under its old name too. */
export const unsavedFiles = (q: QuitAsk): UnsavedFile[] => (q.files ?? []).filter((f) => draftOf(tabKey({ kind: "file", root: f.root, path: f.path })));

type Drafts = Pick<DraftStore, "flush" | "kept" | "subscribe">;

export function createQuitStore({ api, drafts, scheduler, fail }: { api: QuitApi; drafts: Drafts; scheduler: Scheduler; fail: (err: unknown) => void }): QuitStore {
  const listeners = new Set<() => void>();
  let question: QuitAsk | null = null;
  let newest: QuitAsk | null = null; // the last one received
  let again = 0; // the last round that was shown a second time
  let quitting = false; // a yes is waiting for the drafts

  const set = (q: QuitAsk | null) => {
    question = q;
    listeners.forEach((l) => l());
  };
  const isKept = (f: UnsavedFile) => drafts.kept(f.root, f.path) ?? f.kept;
  // Not awaited: Answer(true) does not return while the app quits.
  const send = (quit: boolean, withoutInstalling = false) => void Promise.resolve(api.Answer(newest!.round, quit, withoutInstalling)).catch(fail);

  return {
    subscribe: (listener) => {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    snapshot: () => question,
    onQuitAsked: (ev) => {
      if (ev.round <= (newest?.round ?? 0)) return;
      newest = ev;
      if (!quitting) set(ev); // else the yes that waits is for this round
    },
    // One that fails is left to the Go side's timer.
    ack: (r) => void Promise.resolve(api.Ack(r)).catch((err) => console.warn("orch: the quit question was not acked", err)),
    answer: (quit, withoutInstalling = false) => {
      if (!question) return;
      const shownKept = unsavedFiles(question).filter(isKept);
      set(null);
      if (!quit) return send(false);
      quitting = true;
      const limit = new Promise<void>((done) => void scheduler.after(FLUSH_LIMIT_MS, done));
      void Promise.race([drafts.flush(), limit]).finally(() => {
        quitting = false;
        const q = newest!;
        // The round is still open and acked on the Go side. Once only: a disk
        // that stays full must not make the app impossible to quit.
        if (again !== q.round && unsavedFiles(q).some((f) => !isKept(f) && shownKept.some((s) => s.root === f.root && s.path === f.path))) {
          again = q.round;
          set(q);
        } else send(true, withoutInstalling);
      });
    },
    isKept,
    subscribeKept: (listener) => drafts.subscribe(listener),
  };
}

/** The window's quit question. */
export const quitStore = createQuitStore({ api: Quit, drafts: draftStore, scheduler: realScheduler, fail: toastError });
