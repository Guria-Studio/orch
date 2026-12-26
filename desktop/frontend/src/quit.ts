import { Quit } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { draftStore } from "./draftStore";
import type { QuitAsk } from "./models";
import { realScheduler, toastError, type Scheduler } from "./toasts";

// The question before quitting (desktop/quit.go): the Go side emits
// "quit-asked", waits for Ack while the page puts it on screen
// (shell/QuitDialog.tsx) and then for the person's Answer. Only the newest
// round counts there, so only that one is acked and answered here.

// How long a yes waits for the drafts file.
const FLUSH_LIMIT_MS = 2000;

export type QuitApi = {
  Ack: (round: number) => PromiseLike<void>;
  Answer: (round: number, quit: boolean) => PromiseLike<void>;
};

export type QuitStore = {
  subscribe: (listener: () => void) => () => void;
  /** The question to show, or null. */
  snapshot: () => QuitAsk | null;
  /** The "quit-asked" event; a round that is not newer is ignored. */
  onQuitAsked: (ev: QuitAsk) => void;
  /** The dialog shows the question of round. */
  ack: (round: number) => void;
  /** Answers the question on screen and closes it. */
  answer: (quit: boolean) => void;
};

export function createQuitStore({ api, flush, scheduler, fail }: { api: QuitApi; flush: () => Promise<void>; scheduler: Scheduler; fail: (err: unknown) => void }): QuitStore {
  const listeners = new Set<() => void>();
  let question: QuitAsk | null = null;
  let round = 0; // the newest received
  let quitting = false; // a yes is waiting for the drafts

  const set = (q: QuitAsk | null) => {
    question = q;
    listeners.forEach((l) => l());
  };
  // Not awaited: Answer(true) does not return while the app quits.
  const send = (quit: boolean) => void Promise.resolve(api.Answer(round, quit)).catch(fail);

  return {
    subscribe: (listener) => {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    snapshot: () => question,
    onQuitAsked: (ev) => {
      if (ev.round <= round) return;
      round = ev.round;
      if (!quitting) set(ev); // else the yes that waits is for this round
    },
    // One that fails is left to the Go side's timer.
    ack: (r) => void Promise.resolve(api.Ack(r)).catch((err) => console.warn("orch: the quit question was not acked", err)),
    answer: (quit) => {
      if (!question) return;
      set(null);
      if (!quit) return send(false);
      quitting = true;
      const limit = new Promise<void>((done) => void scheduler.after(FLUSH_LIMIT_MS, done));
      void Promise.race([flush(), limit]).finally(() => {
        quitting = false;
        send(true);
      });
    },
  };
}

/** The window's quit question. */
export const quitStore = createQuitStore({ api: Quit, flush: () => draftStore.flush(), scheduler: realScheduler, fail: toastError });
