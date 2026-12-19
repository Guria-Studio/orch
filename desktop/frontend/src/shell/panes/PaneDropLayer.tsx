import { useEffect, useRef, useState, type DragEvent } from "react";
import { t } from "../../i18n";
import { paneLabel } from "../../panes";
import { rects, type Rect } from "../../paneGeometry";
import { leaves, paneOf, type Layout } from "../../paneTree";
import { canSplit, zoneAt, type Zone } from "../../paneZones";
import { TAB_DRAG } from "../TabBar";

// The layer over the whole middle while a tab is dragged (arch 007 C18, D17):
// it hit-tests the panes' rects, draws the preview and on drop reports the pane
// and the zone. It sits above the terminal boxes, which would otherwise swallow
// the drag events of the panes under them.

/** The pane's strip, in px: over it the target is always the centre (the tab bar's own drop). */
const STRIP_PX = 40;

const DROP_TEXT = {
  left: "shell.split.drop.left",
  right: "shell.split.drop.right",
  top: "shell.split.drop.top",
  bottom: "shell.split.drop.bottom",
  center: "shell.split.drop.center",
} as const;

type Target ={ leaf: string; zone: Zone; rect: Rect };

export function PaneDropLayer({ layout, draggingTab, onDropTab }: { layout: Layout; draggingTab: string | null; onDropTab: (leaf: string, zone: Zone) => void }) {
  const root = useRef<HTMLDivElement>(null);
  const [over, setOver] = useState<Target | null>(null);
  const [ended, setEnded] = useState(false);

  // A drag that ends anywhere (dropped outside, Escape) takes the layer away.
  useEffect(() => {
    setEnded(false);
    setOver(null);
    if (!draggingTab) return;
    const end = () => setEnded(true);
    window.addEventListener("dragend", end);
    return () => window.removeEventListener("dragend", end);
  }, [draggingTab]);

  if (!draggingTab || ended) return null;

  // The pane and zone under the pointer, or null when that spot refuses the tab.
  const hit = (e: DragEvent): Target | null => {
    const box = root.current?.getBoundingClientRect();
    if (!box) return null;
    const size = { w: box.width, h: box.height };
    const p = { x: e.clientX - box.left, y: e.clientY - box.top };
    const all = rects(layout.root);
    const leaf = Object.keys(all).find((id) => {
      const r = all[id];
      return p.x >= r.x * size.w && p.x < (r.x + r.w) * size.w && p.y >= r.y * size.h && p.y < (r.y + r.h) * size.h;
    });
    if (!leaf) return null;
    const rect = all[leaf];
    const zone = zoneAt(rect, p, size, STRIP_PX);
    const own = paneOf(layout, draggingTab) === leaf;
    const alone = own && (leaves(layout).find((x) => x.id === leaf)?.tabs.length ?? 0) <= 1;
    if (own && (zone === "center" || alone)) return null; // it is there already, or splitting would leave nothing behind
    if (zone !== "center" && !canSplit(rect, zone, size)) return null;
    return { leaf, zone, rect };
  };

  const carries = (e: DragEvent) => Array.from(e.dataTransfer.types).includes(TAB_DRAG);

  const onDragOver = (e: DragEvent) => {
    if (!carries(e)) return;
    const target = hit(e);
    if (!target) {
      e.dataTransfer.dropEffect = "none";
      setOver(null);
      return;
    }
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    setOver((cur) => (cur && cur.leaf === target.leaf && cur.zone === target.zone ? cur : target));
  };

  const onDrop = (e: DragEvent) => {
    if (!carries(e)) return;
    const target = hit(e);
    setOver(null);
    if (!target) return; // a refused spot: the browser sends dragend, which removes the layer
    e.preventDefault();
    setEnded(true);
    onDropTab(target.leaf, target.zone);
  };

  const label = over ? paneLabel(layout, over.leaf) : null;
  const text = over && label ? t(DROP_TEXT[over.zone], { pane: t(label.key, label.vars) }) : "";

  return (
    <div ref={root} data-testid="pane-drop-layer" className="absolute inset-0 z-50" onDragOver={onDragOver} onDragLeave={() => setOver(null)} onDrop={onDrop}>
      {over && <div data-testid="pane-drop-preview" data-zone={over.zone} className="pointer-events-none absolute border-2 border-accent bg-accent/20" style={preview(over.rect, over.zone)} />}
      <div aria-live="polite" className="sr-only">
        {text}
      </div>
    </div>
  );
}

/** The half of the pane on the zone's side, or all of it for the centre, as percentages of the middle. */
function preview(r: Rect, zone: Zone): { left: string; top: string; width: string; height: string } {
  let { x, y, w, h } = r;
  if (zone === "left") w /= 2;
  else if (zone === "right") (x += w / 2), (w /= 2);
  else if (zone === "top") h /= 2;
  else if (zone === "bottom") (y += h / 2), (h /= 2);
  const pct = (n: number) => `${n * 100}%`;
  return { left: pct(x), top: pct(y), width: pct(w), height: pct(h) };
}
