import { placeText } from "./hosts";
import type { Entry } from "./models";
import type { MessageKey } from "./i18n";
import { t } from "./i18n";
import { toast } from "./toasts";
import { codedText } from "./coded";
import type { TransferRequest, TransferResult } from "./fileTransfer";

// What the tree says after a transfer (docs/arch/007 C12, D10): the toast for a
// finished batch, and, when the connection dropped mid-call, the report of where
// each item ended up once the server is back.

export type ReportDeps = {
  list(root: string, rel: string): Promise<Entry[]>;
  refresh(): void;
  /** The server's name for the "when <server> is back" warning; the root when absent. */
  server?: string;
};

type Part = { key: MessageKey; params: Record<string, string | number> };
export type Summary = Part & { level: "success" | "warning"; notes: Part[] };
export type Where = { at: "old" | "new" | "unknown"; item: string };

const parentOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));
const baseOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);

/** The toast for a finished batch: what was done, what failed and why, what was replaced or left out. */
export function summary(r: TransferResult, copy: boolean): Summary {
  const items = r.items ?? [];
  const done = items.filter((i) => i.status === (copy ? "copied" : "moved"));
  const failed = items.filter((i) => i.status === "failed");
  const notes: Part[] = [];
  const replaced = done.filter((i) => i.replaced).length;
  if (replaced) notes.push({ key: "files.transfer.replaced", params: { count: replaced } });
  const links = done.reduce((n, i) => n + (i.skipped?.length ?? 0), 0);
  if (links) notes.push({ key: "files.transfer.skipped_links", params: { count: links } });

  if (failed.length) {
    const errors = failed.map((i) => `${codedText(i.code, i.params, i.error ?? "")} (${baseOf(i.from)})`).join(", ");
    return { level: "warning", key: "files.transfer.partial", params: { done: done.length, total: items.length, failed: failed.length, errors }, notes };
  }
  if (!done.length) return { level: "success", key: "files.transfer.nothing", params: {}, notes };

  const toDir = parentOf(done[0].to ?? "");
  const dir = toDir === "" ? t("files.transfer.root") : baseOf(toDir);
  if (done.length === 1) {
    return { level: "success", key: copy ? "files.transfer.copied_one" : "files.transfer.moved_one", params: { name: baseOf(done[0].to ?? done[0].from), dir }, notes };
  }
  return { level: "success", key: copy ? "files.transfer.copied_many" : "files.transfer.moved_many", params: { count: done.length, dir }, notes };
}

// A "keep both" copy is named like "a copy.txt", "a (copy).txt" or "a copy 2.txt".
function isVariant(name: string, original: string): boolean {
  if (name === original) return true;
  const dot = original.lastIndexOf(".");
  const [stem, ext] = dot > 0 ? [original.slice(0, dot), original.slice(dot)] : [original, ""];
  if (!name.startsWith(stem) || !name.endsWith(ext) || name.length < stem.length + ext.length) return false;
  return /^[\s_-]*\(?copy\)?[\s_-]*\(?\d*\)?$/i.test(name.slice(stem.length, name.length - ext.length));
}

/**
 * Where each item of a pending request is, from listings of its source folders
 * and the destination (by folder path, as names): `old` while its name is still
 * in its source folder, `new` when it (or its "copy" variant) is in the
 * destination and not in the source, else `unknown`.
 */
export function reconcile(req: TransferRequest, listings: Record<string, string[]>): Where[] {
  const dest = listings[req.dir] ?? [];
  return (req.items ?? []).map((item) => {
    const name = baseOf(item);
    const source = listings[parentOf(item)] ?? [];
    if (source.includes(name)) return { at: "old", item };
    if (dest.some((n) => isVariant(n, name))) return { at: "new", item };
    return { at: "unknown", item };
  });
}

function reportOf(where: Where[], copy: boolean): { level: "success" | "warning"; text: string } {
  const key = (w: Where): MessageKey =>
    copy ? (w.at === "new" ? "files.reconcile.copied" : "files.reconcile.not_copied") : w.at === "new" ? "files.reconcile.moved" : w.at === "old" ? "files.reconcile.not_moved" : "files.reconcile.unknown";
  const lines = where.map((w) => t(w.at === "unknown" ? "files.reconcile.unknown" : key(w), { name: baseOf(w.item) }));
  return { level: where.every((w) => w.at === "new") ? "success" : "warning", text: lines.join("\n") };
}

/**
 * The one call the tree makes after a transfer. A finished one is toasted; a
 * pending one (the connection was lost mid-call) warns at once and returns what
 * to run when the server is connected again: list the source folders and the
 * destination, toast where each item is, refresh the tree.
 */
export function reportTransfer(
  root: string,
  outcome: { result: TransferResult } | { pending: TransferRequest },
  copy: boolean,
  deps: ReportDeps,
): (() => Promise<void>) | undefined {
  if ("result" in outcome) {
    const s = summary(outcome.result, copy);
    toast(s.level, [t(s.key, s.params), ...s.notes.map((n) => t(n.key, n.params))].join("; "));
    return undefined;
  }
  const req = outcome.pending;
  toast("warning", t("files.transfer.pending", { server: deps.server ?? placeText(root) }));
  return async () => {
    const folders = [...new Set([...(req.items ?? []).map(parentOf), req.dir])];
    const listings: Record<string, string[]> = {};
    await Promise.all(
      folders.map(async (rel) => {
        try {
          listings[rel] = (await deps.list(root, rel)).map((e) => e.name);
        } catch {
          // a folder that cannot be read leaves its items "unknown"
        }
      }),
    );
    const r = reportOf(reconcile(req, listings), copy);
    toast(r.level, r.text);
    deps.refresh();
  };
}
