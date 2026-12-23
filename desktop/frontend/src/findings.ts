import type { FindingNotice, FindingsEvent } from "./models";
import { t } from "./i18n";
import { codedToast, toasts, type ToastInput } from "./toasts";

// The agents' reports about orch (desktop/findings.go). On its watch tick the
// Go side reads each project's queue and sends a "findings" event: reports to
// ask about, reports it sent by itself (Settings › General's automatic
// sending) and an automatic send that failed. The asked ones wait here, one
// dialog at a time (shell/FindingsDialog.tsx); the others are toasts.

export type FindingsStore = {
  /** Queues the reports not already waiting. */
  add: (list: readonly FindingNotice[]) => void;
  /** Takes a report off the queue (sent, dismissed, or left for later). */
  drop: (key: string) => void;
  snapshot: () => readonly FindingNotice[];
  subscribe: (listener: () => void) => () => void;
};

export function createFindingsStore(): FindingsStore {
  let list: readonly FindingNotice[] = [];
  const listeners = new Set<() => void>();
  const changed = () => listeners.forEach((l) => l());
  return {
    add(more) {
      const fresh = more.filter((n) => !list.some((x) => x.key === n.key));
      if (!fresh.length) return;
      list = [...list, ...fresh];
      changed();
    },
    drop(key) {
      if (!list.some((x) => x.key === key)) return;
      list = list.filter((x) => x.key !== key);
      changed();
    },
    snapshot: () => list,
    subscribe(listener) {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
  };
}

/**
 * Whether a secret was redacted from report n (findings.Redacted in Go): such
 * a report is never sent without a person reading it, here or in the Go side.
 */
export const wasRedacted = (n: FindingNotice): boolean => (n.title + n.body).includes("[redacted]");

/** The window's queue of reports to ask about. */
export const findingsQueue = createFindingsStore();

/** The toast saying report n was filed as url. */
export function sentToast(n: FindingNotice, url: string): ToastInput {
  return { kind: "success", text: t("findings.sent", { project: n.projectName || n.projectId, url }), detail: url };
}

/** One "findings" event: its sent and failed reports as toasts, the rest queued for the dialog. */
export function onFindingsEvent(ev: FindingsEvent | null | undefined, store: FindingsStore = findingsQueue): void {
  if (!ev) return;
  for (const s of ev.sent ?? []) toasts.push(sentToast(s.finding, s.url));
  if (ev.failed) toasts.push(codedToast("error", ev.failed.code, ev.failed.params, ev.failed.error));
  if (ev.ask?.length) store.add(ev.ask);
}
