import type { RefObject } from "react";

// The tree's roving keyboard contract (docs/arch/005 C12): every focusable row
// carries data-row and tabIndex -1; one is the tab stop and arrows move between
// them. A no-op until F14.4.T2 fills it.
export function useRovingRows(_container: RefObject<HTMLElement | null>): void {}
