import type { Resolution, TransferConflict } from "../../fileTransfer";

// The question a name clash asks (docs/arch/007 C14): Keep both, Replace (not
// on a server folder, so `remote` hides it), Skip, Apply to all. A STUB until
// F19.4.T1: it answers Skip for every conflict without asking. The tree loads
// this module lazily (D21), so the dialog never weighs on the main entry.
export async function askConflicts(conflicts: TransferConflict[], _remote: boolean): Promise<Record<string, Resolution>> {
  return Object.fromEntries(conflicts.map((c) => [c.item, "skip" as const]));
}
