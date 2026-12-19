import type { Resolution, TransferConflict } from "../../fileTransfer";

// The question a name clash asks (docs/arch/007 C14): Keep both, Replace (not
// on a server folder, so `remote` hides it), Skip, Apply to all. Escape or
// closing answers Skip for every conflict not yet answered. The tree loads this
// module lazily and the dialog body (ConflictDialogView) loads on the first
// clash, so neither weighs on the main entry (D21).
export async function askConflicts(conflicts: TransferConflict[], remote: boolean): Promise<Record<string, Resolution>> {
  if (conflicts.length === 0) return {};
  const { showConflictDialog } = await import("./ConflictDialogView");
  return showConflictDialog(conflicts, remote);
}
