import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { ORDER, type Slot } from "../../statusBar";
import { fitItems, type Fit } from "../../statusBarFit";
import { Measure, type Measured } from "./Measure";
import { MoreLabel, MoreMenu } from "./MoreMenu";

type Sizes = { widths: Partial<Record<Slot, number>>; quotaCompact: number; more: number; available: number; gap: number };

const DEFAULT_GAP = 16; // gap-4

const has = (node: ReactNode) => node !== null && node !== undefined && node !== false;
const same = (a: Sizes | null, b: Sizes) => a !== null && JSON.stringify(a) === JSON.stringify(b);

// The footer's one row (C3): the items in ORDER, left to right, on one line.
// What does not fit in the window moves to "More". A second, invisible row
// (Measure) draws every item at its natural width; fitItems (pure) decides from
// those widths and the row's own. The slots after "quota" ride the right edge,
// as today's update notice, ports and count do.
export function FitRow({ items, quotaCompact }: { items: Partial<Record<Slot, ReactNode>>; quotaCompact?: ReactNode }) {
  const row = useRef<HTMLDivElement>(null);
  const measure = useRef<HTMLDivElement>(null);
  const [sizes, setSizes] = useState<Sizes | null>(null);
  const observed = typeof ResizeObserver !== "undefined";

  const slots = ORDER.filter((s) => has(items[s]));
  const entries: Measured[] = [...slots.map((key) => ({ key: key as string, node: items[key] })), ...(has(quotaCompact) ? [{ key: "quota-compact", node: quotaCompact }] : []), { key: "more", node: <MoreLabel /> }];

  // Widths are read after every render and on every resize, and kept only when
  // they changed: no state change, no new render, so no loop.
  const read = () => {
    const r = row.current;
    const m = measure.current;
    if (!r || !m) return;
    const widths: Partial<Record<Slot, number>> = {};
    let compact = 0;
    let more = 0;
    m.querySelectorAll<HTMLElement>("[data-fit]").forEach((el) => {
      const w = Math.ceil(el.getBoundingClientRect().width);
      const key = el.dataset.fit;
      if (key === "more") more = w;
      else if (key === "quota-compact") compact = w;
      else if (w > 0) widths[key as Slot] = w; // an empty item (no update, no ports) takes no room
    });
    const gap = parseFloat(getComputedStyle(r).columnGap);
    const next: Sizes = { widths, quotaCompact: compact, more, available: Math.floor(r.getBoundingClientRect().width), gap: Number.isFinite(gap) ? gap : DEFAULT_GAP };
    setSizes((prev) => (same(prev, next) ? prev : next));
  };
  useLayoutEffect(() => {
    if (observed) read();
  });
  useEffect(() => {
    if (!observed || !row.current || !measure.current) return;
    const ro = new ResizeObserver(() => read());
    ro.observe(row.current);
    ro.observe(measure.current);
    return () => ro.disconnect();
    // `read` only touches refs and setState: the observer outlives renders on purpose.
  }, [observed]);

  const fit: Fit | null =
    sizes === null
      ? null
      : fitItems({ widths: sizes.widths, quotaCompactWidth: sizes.quotaCompact > 0 ? sizes.quotaCompact : Number.POSITIVE_INFINITY, available: sizes.available, moreWidth: sizes.more, gap: sizes.gap });
  const hidden = new Set<Slot>(fit?.hidden ?? []);
  const compact = !!fit?.quotaCompact && has(quotaCompact);

  return (
    <div ref={row} data-fit-row className="relative flex h-full min-w-0 flex-1 items-center gap-4 whitespace-nowrap [overflow-x:clip]">
      {slots
        .filter((slot) => !hidden.has(slot))
        .map((slot) => {
          const node = slot === "quota" && compact ? quotaCompact : items[slot];
          return slot === "update" ? (
            // An update notice with nothing to say takes no room, nor its gap.
            <span key={slot} className="ml-auto flex items-center gap-4 empty:hidden">
              {node}
            </span>
          ) : (
            <span key={slot} className="contents">
              {node}
            </span>
          );
        })}
      {fit && fit.hidden.length > 0 && <MoreMenu items={fit.hidden.map((slot) => ({ slot, node: items[slot] }))} />}
      {observed && <Measure rowRef={measure} entries={entries} />}
    </div>
  );
}
