import { useEffect, useRef, type Dispatch, type KeyboardEvent, type PointerEvent, type SetStateAction } from "react";
import { useT } from "../../i18n";
import { dividers, type Divider } from "../../paneGeometry";
import { dividerRange, resize } from "../../paneResize";
import type { Layout } from "../../paneTree";

const pct = (f: number) => `${f * 100}%`;
const STEP = 0.02; // a key press moves the line 2 % of its split

type Box = { current: HTMLElement | null };

// The middle's size in px; 0 x 0 until it is laid out.
const boxSize = (box: Box) => {
  const r = box.current?.getBoundingClientRect();
  return { w: r?.width ?? 0, h: r?.height ?? 0 };
};

// One separator per divider between a split's children (arch 007 C18), placed
// from the pane tree's geometry. box: the middle's element, for its size in px.
export function PaneDividers({ layout, setLayout, box }: { layout: Layout; setLayout: Dispatch<SetStateAction<Layout>>; box: Box }) {
  return (
    <>
      {dividers(layout.root).map((d) => (
        <Separator key={`${d.split}:${d.index}`} d={d} layout={layout} setLayout={setLayout} box={box} />
      ))}
    </>
  );
}

function Separator({ d, layout, setLayout, box }: { d: Divider; layout: Layout; setLayout: Dispatch<SetStateAction<Layout>>; box: Box }) {
  const t = useT();
  const row = d.axis === "row"; // a row's divider is a vertical line
  const drag = useRef<{ id: number; from: number; at: number } | null>(null);
  const pending = useRef<number | null>(null); // the target waiting for its frame
  const frame = useRef(0);

  useEffect(() => () => cancelAnimationFrame(frame.current), []);

  // Where the line sits in its own split, in percent, and the bounds.
  const range = dividerRange(layout, d, boxSize(box));
  const toPct = (f: number) => (range ? Math.round(((f - range.start) / range.extent) * 100) : 0);

  const apply = (to: number) => setLayout((l) => resize(l, d, to, boxSize(box)));
  const flush = () => {
    cancelAnimationFrame(frame.current);
    frame.current = 0;
    if (pending.current === null) return;
    const to = pending.current;
    pending.current = null;
    apply(to);
  };

  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0 && e.button !== undefined) return;
    e.preventDefault();
    e.currentTarget.setPointerCapture?.(e.pointerId);
    const at = dividerRange(layout, d, boxSize(box))?.at ?? d.at;
    drag.current = { id: e.pointerId, from: row ? e.clientX : e.clientY, at };
  };
  const onPointerMove = (e: PointerEvent<HTMLDivElement>) => {
    const g = drag.current;
    if (!g) return;
    const size = boxSize(box);
    const px = row ? size.w : size.h;
    if (!(px > 0)) return;
    pending.current = g.at + ((row ? e.clientX : e.clientY) - g.from) / px;
    // Once per frame: the sizes are written when the browser is about to paint.
    if (!frame.current) frame.current = requestAnimationFrame(() => {
      frame.current = 0;
      flush();
    });
  };
  const onPointerEnd = (e: PointerEvent<HTMLDivElement>) => {
    if (!drag.current) return;
    drag.current = null;
    flush();
    e.currentTarget.releasePointerCapture?.(e.pointerId);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const dir = row ? { ArrowLeft: -1, ArrowRight: 1 }[e.key] : { ArrowUp: -1, ArrowDown: 1 }[e.key];
    if (!range || (dir === undefined && e.key !== "Home" && e.key !== "End")) return;
    e.preventDefault();
    if (e.key === "Home") apply(range.lo);
    else if (e.key === "End") apply(range.hi);
    else apply(range.at + (dir as number) * STEP * range.extent);
  };

  return (
    <div
      role="separator"
      aria-label={t("shell.split.divider")}
      aria-orientation={row ? "vertical" : "horizontal"}
      aria-valuemin={range ? toPct(range.lo) : 0}
      aria-valuemax={range ? toPct(range.hi) : 100}
      aria-valuenow={range ? toPct(range.at) : 0}
      tabIndex={0}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerEnd}
      onPointerCancel={onPointerEnd}
      onKeyDown={onKeyDown}
      className={`absolute z-20 touch-none outline-none hover:bg-accent/40 focus-visible:bg-accent/60 ${row ? "w-1.5 -translate-x-1/2 cursor-col-resize" : "h-1.5 -translate-y-1/2 cursor-row-resize"}`}
      style={row ? { left: pct(d.at), top: pct(d.from), height: pct(d.to - d.from) } : { top: pct(d.at), left: pct(d.from), width: pct(d.to - d.from) }}
    />
  );
}
