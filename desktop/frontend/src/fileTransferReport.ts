import type { Entry } from "./models";
import type { MessageKey } from "./i18n";
import { t } from "./i18n";
import { toast } from "./toasts";
import type { TransferRequest, TransferResult } from "./fileTransfer";

// What the tree says after a transfer (docs/arch/007 C12, D10). A STUB until
// F19.4.T2: it says a plain success and never resumes anything. That task fills
// `summary` (counts, failures), `reconcile` (what a lost connection left) and
// the resume `reportTransfer` returns for a pending outcome.

export type ReportDeps = { list(root: string, rel: string): Promise<Entry[]>; refresh(): void };

export type Summary = { level: "success" | "warning"; key: MessageKey; params: Record<string, string | number> };

/** The toast for a finished batch. Stub: moved or copied, one or many. */
export function summary(r: TransferResult, copy: boolean): Summary {
  const done = (r.items ?? []).filter((i) => i.status === (copy ? "copied" : "moved"));
  if (done.length === 1) return { level: "success", key: copy ? "files.transfer.copied_one" : "files.transfer.moved_one", params: { name: done[0].to ?? done[0].from } };
  return { level: "success", key: copy ? "files.transfer.copied_many" : "files.transfer.moved_many", params: { count: done.length } };
}

/** Where each item of a pending request is after the connection came back (D10). Stub. */
export function reconcile(_req: TransferRequest, _listings: Record<string, string[]>): { at: "old" | "new" | "unknown"; item: string }[] {
  return [];
}

/**
 * The one call the tree makes after a transfer. A finished one is toasted; a
 * pending one returns what to run when the server is connected again (the stub
 * has none).
 */
export function reportTransfer(
  _root: string,
  outcome: { result: TransferResult } | { pending: TransferRequest },
  copy: boolean,
  _deps: ReportDeps,
): (() => Promise<void>) | undefined {
  if ("pending" in outcome) return undefined;
  const s = summary(outcome.result, copy);
  toast(s.level, t(s.key, s.params));
  return undefined;
}
