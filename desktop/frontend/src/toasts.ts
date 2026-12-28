import { causeOf, codedText, errorText, type CodeParams } from "./coded";
import { placeText } from "./hosts";

// The app's system messages: what an operation reports (a save that failed, a
// server that would not connect, a run that did not start) shows as a toast in
// the window's corner, not inline in the page. A field the person must correct
// keeps its message beside the field; that is not a toast.
//
// One store for the window (`toasts`), rendered once by shell/Toaster.tsx.
// Errors stay until dismissed: they float for FOLD_AFTER, then fold into the
// list behind the status bar's item. Info and success go by themselves,
// warnings a little later. An identical toast pushed again while the last one
// is still up bumps its count instead of stacking a copy, and floats again. At
// most `max` float at once: a new one pushes out the oldest that is not an
// error, and when every one floating is an error the new one waits. Timing goes
// through an injected scheduler, so tests run on a fake clock.

export type ToastKind = "error" | "warning" | "info" | "success";

/** What a toast says. detail, code and params are the diagnosis behind "Details": the Go side's English message and its code's params. */
export type ToastInput = { kind: ToastKind; text: string; detail?: string; code?: string; params?: CodeParams };

export type Toast = ToastInput & { id: number; count: number };

/**
 * What the Toaster draws: the toasts floating, oldest first, how many wait
 * behind them, those folded into the list and whether the list is open.
 */
export type ToastState = { visible: readonly Toast[]; waiting: number; folded: readonly Toast[]; open: boolean };

/** Runs fn after ms; the returned function cancels it. */
export type Scheduler = { after: (ms: number, fn: () => void) => () => void };

export const realScheduler: Scheduler = {
  after(ms, fn) {
    const h = setTimeout(fn, ms);
    return () => clearTimeout(h);
  },
};

export const MAX_VISIBLE = 4;
/** How long a toast that stays floats before it folds, in ms. */
export const FOLD_AFTER = 10_000;
/** How long each kind stays up, in ms; null stays until dismissed. */
export const LIFETIME: Record<ToastKind, number | null> = { error: null, warning: 8000, info: 5000, success: 5000 };

export type ToastStore = {
  /** Shows input (or bumps the last toast when it is the same) and returns its id. */
  push: (input: ToastInput) => number;
  dismiss: (id: number) => void;
  clear: () => void;
  /** Stops a toast's folding clock while the pointer or the focus is on it; releasing starts it again. */
  hold: (id: number, on: boolean) => void;
  /** Opens or closes the list; opening folds into it every toast that stays. */
  setOpen: (open: boolean) => void;
  /** Dismisses everything the list shows. */
  dismissFolded: () => void;
  snapshot: () => ToastState;
  subscribe: (listener: () => void) => () => void;
};

const same = (a: ToastInput, b: ToastInput) =>
  a.kind === b.kind && a.text === b.text && (a.detail ?? "") === (b.detail ?? "") && (a.code ?? "") === (b.code ?? "") && paramsKey(a.params) === paramsKey(b.params);

function paramsKey(params: CodeParams): string {
  if (!params) return "";
  const keys = Object.keys(params).sort();
  return JSON.stringify(keys.map((k) => [k, params[k] ?? null]));
}

export function createToastStore({
  scheduler = realScheduler,
  max = MAX_VISIBLE,
  lifetime = LIFETIME,
  foldAfter = FOLD_AFTER,
}: { scheduler?: Scheduler; max?: number; lifetime?: Record<ToastKind, number | null>; foldAfter?: number | null } = {}): ToastStore {
  let list: Toast[] = [];
  let next = 1;
  let lastId = 0;
  const timers = new Map<number, () => void>();
  const listeners = new Set<() => void>();
  const folded = new Set<number>();
  const held = new Set<number>();
  let open = false;
  let state: ToastState = { visible: [], waiting: 0, folded: [], open: false };

  const floating = () => list.filter((x) => !folded.has(x.id));
  const stays = (toast: Toast) => lifetime[toast.kind] == null;
  const disarm = (id: number) => {
    timers.get(id)?.();
    timers.delete(id);
  };
  const forget = (id: number) => {
    disarm(id);
    folded.delete(id);
    held.delete(id);
  };
  // A toast's clock starts when it shows: one waiting behind sticky errors
  // keeps its whole time for when it is seen. A toast that stays folds at the
  // end of its clock; the others go.
  const arm = () => {
    for (const toast of floating().slice(0, max)) {
      const ms = lifetime[toast.kind] ?? foldAfter;
      if (ms == null || timers.has(toast.id) || (stays(toast) && held.has(toast.id))) continue;
      timers.set(
        toast.id,
        scheduler.after(ms, () => {
          timers.delete(toast.id);
          if (!stays(toast)) return dismiss(toast.id);
          folded.add(toast.id);
          changed();
        }),
      );
    }
  };
  const changed = () => {
    arm();
    const up = floating();
    const kept = list.filter((x) => folded.has(x.id));
    open = open && kept.length > 0;
    state = { visible: up.slice(0, max), waiting: Math.max(0, up.length - max), folded: kept, open };
    listeners.forEach((l) => l());
  };

  function push(shown: ToastInput): number {
    const input = { ...shown, text: placeText(shown.text), detail: shown.detail && placeText(shown.detail) };
    const last = list.find((x) => x.id === lastId);
    if (last && same(last, input)) {
      list = list.map((x) => (x.id === last.id ? { ...x, count: x.count + 1 } : x));
      disarm(last.id); // its time starts again
      folded.delete(last.id);
      changed();
      return last.id;
    }
    const toast: Toast = { ...input, id: next++, count: 1 };
    lastId = toast.id;
    list = [...list, toast];
    const up = floating();
    if (up.length > max) {
      // Room for the new one: the oldest floating that is not an error goes.
      const out = up.slice(0, max).find((x) => x.kind !== "error");
      if (out) {
        forget(out.id);
        list = list.filter((x) => x !== out);
      }
    }
    changed();
    return toast.id;
  }

  function dismiss(id: number) {
    if (!list.some((x) => x.id === id)) return;
    forget(id);
    list = list.filter((x) => x.id !== id);
    changed();
  }

  function clear() {
    for (const id of [...timers.keys()]) disarm(id);
    folded.clear();
    held.clear();
    open = false;
    list = [];
    lastId = 0;
    changed();
  }

  function hold(id: number, on: boolean) {
    if (on === held.has(id) || !list.some((x) => x.id === id && stays(x))) return;
    if (on) {
      held.add(id);
      disarm(id);
    } else {
      held.delete(id);
      arm();
    }
  }

  function setOpen(to: boolean) {
    open = to;
    if (to)
      for (const toast of list.filter(stays)) {
        disarm(toast.id);
        held.delete(toast.id);
        folded.add(toast.id);
      }
    changed();
  }

  function dismissFolded() {
    for (const id of [...folded]) {
      forget(id);
      list = list.filter((x) => x.id !== id);
    }
    changed();
  }

  return {
    push,
    dismiss,
    clear,
    hold,
    setOpen,
    dismissFolded,
    snapshot: () => state,
    subscribe(listener) {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
  };
}

/** The window's toasts. */
export const toasts = createToastStore();

/**
 * A thrown binding error as a toast: its translated text (errorText), and as
 * detail the Go side's English message, code and params, so "Details" says
 * what the translation hides. context, when given, leads the text ("Saving
 * failed: …"), or builds it from the reason when it is a function.
 */
export function errorToast(err: unknown, context?: string | ((reason: string) => string), say?: (params: CodeParams) => CodeParams): ToastInput {
  const reason = errorText(err, say);
  const c = causeOf(err);
  const text = typeof context === "function" ? context(reason) : context ? `${context}: ${reason}` : reason;
  return { kind: "error", text, detail: String((err as Error | null)?.message ?? err), code: c?.code, params: c?.params ?? undefined };
}

/** A struct field's coded reason (GitCommitResult.error, RunStatus.error…) as a toast. */
export function codedToast(kind: ToastKind, code: string | null | undefined, params: CodeParams, fallback: string, context?: string): ToastInput {
  const reason = codedText(code, params, fallback);
  return { kind, text: context ? `${context}: ${reason}` : reason, detail: fallback || undefined, code: code || undefined, params: params ?? undefined };
}

/** Pushes a thrown error to the window's toasts. */
export const toastError = (err: unknown, context?: string | ((reason: string) => string), say?: (params: CodeParams) => CodeParams): number => toasts.push(errorToast(err, context, say));

/** Pushes a plain message to the window's toasts. */
export const toast = (kind: ToastKind, text: string): number => toasts.push({ kind, text });

/** An action refused because its server is not connected (canAct, inputGate) as a warning toast. */
export const refuseOffline = (r: { code: string; params: { server: string; state: string; since: string } }): number =>
  toasts.push(codedToast("warning", r.code, r.params, `${r.params.server} is offline`));

/** The "Details" block as plain text, for the copy button. */
export function detailText(t: Pick<ToastInput, "detail" | "code" | "params">): string {
  const lines: string[] = [];
  if (t.code) lines.push(`code: ${t.code}`);
  if (t.detail) lines.push(`message: ${t.detail}`);
  const p = paramsOf(t.params);
  if (p.length) lines.push(`params: ${JSON.stringify(Object.fromEntries(p))}`);
  return placeText(lines.join("\n"));
}

/** A toast's params as [name, value] pairs, those with a value, sorted by name. */
export function paramsOf(params: CodeParams): [string, string][] {
  return Object.entries(params ?? {})
    .filter((e): e is [string, string] => typeof e[1] === "string")
    .sort(([a], [b]) => a.localeCompare(b));
}

/** Whether a toast has anything behind "Details" its text does not already say. */
export const hasDetail = (t: ToastInput): boolean => !!t.code || paramsOf(t.params).length > 0 || (!!t.detail && t.detail !== t.text);
