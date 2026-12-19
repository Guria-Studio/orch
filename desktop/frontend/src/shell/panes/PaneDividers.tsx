import type { Dispatch, SetStateAction } from "react";
import { useT } from "../../i18n";
import { dividers } from "../../paneGeometry";
import type { Layout } from "../../paneTree";

const pct = (f: number) => `${f * 100}%`;

// The sizes of the split whose id is id, or none.
function sizesOf(n: Layout["root"], id: string): number[] {
  if (n.kind === "leaf") return [];
  if (n.id === id) return n.sizes;
  for (const c of n.children) {
    const s = sizesOf(c, id);
    if (s.length) return s;
  }
  return [];
}

// One separator per divider between a split's children (arch 007 C18), placed
// from the pane tree's geometry. box: the middle's element, for its size in px.
// Stub: F20.3 gives it the pointer and the keys.
export function PaneDividers({ layout }: { layout: Layout; setLayout: Dispatch<SetStateAction<Layout>>; box: { current: HTMLElement | null } }) {
  const t = useT();
  return (
    <>
      {dividers(layout.root).map((d) => {
        const row = d.axis === "row"; // a row's divider is a vertical line
        const sizes = sizesOf(layout.root, d.split);
        // aria-valuenow: where the line sits in its own split, in percent.
        const before = sizes.slice(0, d.index + 1).reduce((a, s) => a + s, 0);
        return (
          <div
            key={`${d.split}:${d.index}`}
            role="separator"
            aria-label={t("shell.split.divider")}
            aria-orientation={row ? "vertical" : "horizontal"}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(before * 100)}
            tabIndex={0}
            className={`absolute z-20 outline-none hover:bg-accent/40 focus-visible:bg-accent/60 ${row ? "w-1.5 -translate-x-1/2 cursor-col-resize" : "h-1.5 -translate-y-1/2 cursor-row-resize"}`}
            style={row ? { left: pct(d.at), top: pct(d.from), height: pct(d.to - d.from) } : { top: pct(d.at), left: pct(d.from), width: pct(d.to - d.from) }}
          />
        );
      })}
    </>
  );
}
