import type { ReactNode } from "react";
import { ORDER, type Slot } from "../../statusBar";

// The footer's one row: every item in ORDER, left to right. The slots after
// "quota" ride the right edge, as today's update notice, ports and count do.
// F15.4 makes it measure and move what does not fit to "More".
export function FitRow({ items }: { items: Partial<Record<Slot, ReactNode>> }) {
  return (
    <>
      {ORDER.map((slot) => {
        const node = items[slot];
        if (node === null || node === undefined || node === false) return null;
        return slot === "update" ? (
          <span key={slot} className="ml-auto flex items-center gap-4">
            {node}
          </span>
        ) : (
          <span key={slot} className="contents">
            {node}
          </span>
        );
      })}
    </>
  );
}
