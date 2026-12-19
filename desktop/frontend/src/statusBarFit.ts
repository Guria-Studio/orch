// The narrow-window decision: which footer slots stay, which go to "More".
// Pure: widths in, lists out (docs/arch/006-status-bar.md, C2).
import { NEVER_HIDDEN, ORDER, PRIORITY, type Slot } from "./statusBar";

export type FitInput = {
  widths: Partial<Record<Slot, number>>; // measured, enabled slots only
  quotaCompactWidth: number; // the fullest segment + "+N"
  available: number;
  moreWidth: number;
  gap: number;
};

export type Fit = { shown: Slot[]; hidden: Slot[]; quotaCompact: boolean };

// Drops slots from the end of PRIORITY until the rest plus the "more" button
// fit. The quota item compacts before it is dropped; NEVER_HIDDEN stay even if
// they alone overflow. Both lists come back in ORDER (as drawn).
export function fitItems({ widths, quotaCompactWidth, available, moreWidth, gap }: FitInput): Fit {
  const enabled = PRIORITY.filter((s) => widths[s] !== undefined);
  const shown = new Set<Slot>(enabled);
  let quotaCompact = false;

  const width = (s: Slot) => (s === "quota" && quotaCompact ? quotaCompactWidth : (widths[s] ?? 0));
  const fits = () => {
    const hidden = enabled.length - shown.size;
    const cells = shown.size + (hidden > 0 ? 1 : 0);
    let total = hidden > 0 ? moreWidth : 0;
    for (const s of shown) total += width(s);
    return total + gap * Math.max(0, cells - 1) <= available;
  };

  for (const slot of [...enabled].reverse()) {
    if (fits()) break;
    if (NEVER_HIDDEN.includes(slot)) continue;
    if (slot === "quota" && !quotaCompact && quotaCompactWidth < (widths.quota ?? 0)) {
      quotaCompact = true;
      if (fits()) break;
    }
    shown.delete(slot);
    if (slot === "quota") quotaCompact = false;
  }

  const inOrder = (pick: (s: Slot) => boolean) => ORDER.filter((s) => widths[s] !== undefined && pick(s));
  return { shown: inOrder((s) => shown.has(s)), hidden: inOrder((s) => !shown.has(s)), quotaCompact };
}
