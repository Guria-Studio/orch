import { Files } from "../bindings/github.com/Guria-Studio/orch/desktop";
import type { TransferConflict, TransferRequest, TransferResult } from "../bindings/github.com/Guria-Studio/orch/internal/workspace";
import { causeOf } from "./coded";

// The page's half of the file tree's move and copy (docs/arch/007 C12): the
// pure rules (what to send, what to refuse, what moved) and the one runner that
// calls the binding. One call carries the whole batch (D7); the Go side does
// nothing when a name clashes and answers the conflicts instead (D8).

export type { TransferConflict, TransferRequest, TransferResult };
export type Resolution = "keep_both" | "replace" | "skip";
export type Move = { from: string; to: string };

/** The drag payload of rows dragged inside a tree: the root they are in and the paths. */
export const FILES_DRAG_TYPE = "application/x-orch-files";
export type FilesDrag = { root: string; items: string[] };

type Transfer = Pick<DataTransfer, "setData" | "getData" | "types">;

export function setFilesDrag(dt: Pick<Transfer, "setData">, d: FilesDrag) {
  dt.setData(FILES_DRAG_TYPE, JSON.stringify(d));
}

/** The payload of a drag of tree rows, or null when the drag is something else (a Finder file, text). */
export function readFilesDrag(dt: Pick<Transfer, "getData" | "types">): FilesDrag | null {
  if (!Array.from(dt.types).includes(FILES_DRAG_TYPE)) return null;
  try {
    const d = JSON.parse(dt.getData(FILES_DRAG_TYPE)) as Partial<FilesDrag> | null;
    if (!d || typeof d.root !== "string" || !Array.isArray(d.items) || !d.items.every((i) => typeof i === "string")) return null;
    return { root: d.root, items: d.items };
  } catch {
    return null;
  }
}

const within = (path: string, dir: string) => dir === "" || path === dir || path.startsWith(dir + "/");
const parentOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));

/** Drops what is inside another selected folder, and repeats; keeps the order. */
export function normalize(items: string[]): string[] {
  if (items.includes("")) return [""]; // the root holds everything
  const out: string[] = [];
  for (const it of items) {
    if (out.some((o) => within(it, o))) continue;
    const kept = out.filter((o) => !within(o, it));
    out.length = 0;
    out.push(...kept, it);
  }
  return out;
}

/**
 * Why a drop must not be sent: an item is the folder it lands in or above it,
 * an item is the project root, or every item is already in that folder (a
 * no-op nobody needs told about).
 */
export function refusal(items: string[], dir: string): "into_itself" | "root" | "same_folder" | null {
  const its = normalize(items);
  if (its.includes("")) return "root";
  if (its.some((it) => within(dir, it))) return "into_itself";
  if (its.every((it) => parentOf(it) === dir)) return "same_folder";
  return null;
}

/** The {from, to} pairs of what was moved (not copied or skipped), for the open tabs to follow. */
export function moves(r: TransferResult): Move[] {
  const out: Move[] = [];
  for (const it of r.items ?? []) if (it.status === "moved" && it.to) out.push({ from: it.from, to: it.to });
  return out;
}

export type Ask = (c: TransferConflict[], remote: boolean) => Promise<Record<string, Resolution>>;
export type Outcome = { result: TransferResult } | { pending: TransferRequest };

// A name that clashed again between the answer and the second call asks once
// more; a folder being rewritten under the person's hands could ask forever.
const MAX_ASKS = 3;

/**
 * Runs one batch: the call, the question when names clash, the call again with
 * the answers. A lost server connection is not an error: the request comes back
 * as pending (answers included), for the tree to run when the server is back.
 */
export async function transfer(root: string, req: TransferRequest, ask: Ask, remote: boolean): Promise<Outcome> {
  let sent = req;
  try {
    let result = await Files.Transfer(root, sent);
    for (let asks = 0; result.conflicts?.length && asks < MAX_ASKS; asks++) {
      const answers = await ask(result.conflicts, remote);
      sent = { ...sent, resolve: { ...sent.resolve, ...answers } };
      result = await Files.Transfer(root, sent);
    }
    return { result };
  } catch (err) {
    if (causeOf(err)?.code === "remote.offline") return { pending: sent };
    throw err;
  }
}
