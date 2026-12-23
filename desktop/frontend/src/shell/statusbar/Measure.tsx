import { useLayoutEffect, type ReactNode, type RefObject } from "react";

export type Measured = { key: string; node: ReactNode };

// The footer's measuring row (C3): every item once more, at its natural width,
// invisible and out of the way, so FitRow can read how wide each one is without
// the visible row's own squeezing. `aria-hidden`, `visibility: hidden`, absolute,
// and nothing in it can take focus.
export function Measure({ rowRef, entries }: { rowRef: RefObject<HTMLDivElement | null>; entries: Measured[] }) {
  // The items are real buttons: take them out of the tab order after every render.
  useLayoutEffect(() => {
    const row = rowRef.current;
    if (!row) return;
    row.setAttribute("inert", "");
    row.querySelectorAll("a[href], button, input, select, textarea, [tabindex]").forEach((el) => el.setAttribute("tabindex", "-1"));
  });
  return (
    <div ref={rowRef} aria-hidden="true" data-fit-measure className="pointer-events-none invisible absolute left-0 top-0 flex items-center gap-4 whitespace-nowrap" style={{ visibility: "hidden" }}>
      {entries.map(({ key, node }) => (
        <span key={key} data-fit={key} className="flex shrink-0 items-center gap-4">
          {node}
        </span>
      ))}
    </div>
  );
}
