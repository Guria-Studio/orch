import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { ChevronRight } from "lucide-react";
import { useT } from "../i18n";
import type { MenuItem } from "./fileMenu";

type Item = Extract<MenuItem, { kind: "item" }>;

// The next entry that can be chosen from `from` going `step` (1 or -1),
// wrapping, skipping separators; -1 if there is none.
function step(items: MenuItem[], from: number, by: 1 | -1): number {
  const n = items.length;
  for (let k = 1; k <= n; k++) {
    const i = (((from + by * k) % n) + n) % n;
    if (items[i].kind === "item") return i;
  }
  return -1;
}

// A context menu at the pointer: arrows move, Enter or Space chooses, → opens
// a submenu and ← closes it, Esc closes. It also closes on a click outside, on
// a scroll, a resize and when the window loses focus.
export function ContextMenu({ at, items, onPick, onClose }: { at: { x: number; y: number }; items: MenuItem[]; onPick: (id: string) => void; onClose: () => void }) {
  const t = useT();
  const box = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState(at);
  const [active, setActive] = useState(-1);
  const [subOpen, setSubOpen] = useState(false);
  const [subActive, setSubActive] = useState(-1);

  // Kept inside the window: measured once drawn.
  useLayoutEffect(() => {
    const r = box.current?.getBoundingClientRect();
    if (!r) return;
    setPos({ x: Math.max(4, Math.min(at.x, window.innerWidth - r.width - 4)), y: Math.max(4, Math.min(at.y, window.innerHeight - r.height - 4)) });
  }, [at]);

  const activeItem = active >= 0 ? (items[active] as Item) : null;
  const sub = activeItem?.submenu;

  useEffect(() => {
    const away = (e: Event) => box.current && !box.current.contains(e.target as Node) && onClose();
    const scrolled = (e: Event) => box.current && !box.current.contains(e.target as Node) && onClose();
    window.addEventListener("mousedown", away, true);
    window.addEventListener("scroll", scrolled, true);
    window.addEventListener("resize", onClose);
    window.addEventListener("blur", onClose);
    return () => {
      window.removeEventListener("mousedown", away, true);
      window.removeEventListener("scroll", scrolled, true);
      window.removeEventListener("resize", onClose);
      window.removeEventListener("blur", onClose);
    };
  }, [onClose]);

  const choose = (item: Item) => {
    if (item.submenu) {
      setSubOpen(true);
      setSubActive(0);
    } else onPick(item.id);
  };

  useEffect(() => {
    const keys = (e: KeyboardEvent) => {
      const inSub = subOpen && sub;
      const list = inSub ? sub : items;
      const cur = inSub ? subActive : active;
      const move = (i: number) => (inSub ? setSubActive(i) : (setActive(i), setSubOpen(false)));
      switch (e.key) {
        case "Escape":
          if (inSub) setSubOpen(false);
          else onClose();
          break;
        case "ArrowDown":
          move(step(list, cur, 1));
          break;
        case "ArrowUp":
          move(step(list, cur < 0 ? 0 : cur, -1));
          break;
        case "Home":
          move(step(list, -1, 1));
          break;
        case "End":
          move(step(list, list.length, -1));
          break;
        case "ArrowRight":
          if (!inSub && activeItem?.submenu) choose(activeItem);
          break;
        case "ArrowLeft":
          if (inSub) setSubOpen(false);
          break;
        case "Enter":
        case " ":
          if (cur >= 0 && list[cur].kind === "item") choose(list[cur] as Item);
          break;
        default:
          return;
      }
      e.preventDefault();
      e.stopPropagation();
    };
    window.addEventListener("keydown", keys, true);
    return () => window.removeEventListener("keydown", keys, true);
  });

  const row = (it: Item, on: boolean) =>
    `flex w-full items-center gap-2 rounded px-2 py-1 text-left text-[13px] ${it.danger ? "text-red-400" : "text-fg/90"} ${on ? "bg-white/10" : ""}`;
  const panel = "min-w-44 rounded-lg border border-line-strong bg-sidebar p-1 shadow-xl shadow-black/50";
  // The submenu opens to the left when there is no room on the right.
  const flip = pos.x + 400 > window.innerWidth;

  return (
    <div ref={box} role="menu" aria-label={t("files.menu.label")} style={{ left: pos.x, top: pos.y }} className={`fixed z-50 ${panel}`} onContextMenu={(e) => e.preventDefault()}>
      {items.map((it, i) =>
        it.kind === "sep" ? (
          <div key={i} role="separator" className="my-1 border-t border-line" />
        ) : (
          <div key={it.id} className="relative">
            <button
              type="button"
              role="menuitem"
              aria-haspopup={it.submenu ? "menu" : undefined}
              aria-expanded={it.submenu ? subOpen && active === i : undefined}
              onMouseEnter={() => {
                setActive(i);
                setSubOpen(!!it.submenu);
                setSubActive(-1);
              }}
              onClick={() => choose(it)}
              className={row(it, active === i)}
            >
              <span className="flex-1 truncate">{it.label}</span>
              {it.submenu && <ChevronRight className="size-3 text-muted-fg" />}
            </button>
            {it.submenu && subOpen && active === i && (
              <div role="menu" aria-label={it.label} className={`absolute top-0 ${flip ? "right-full mr-1" : "left-full ml-1"} ${panel}`}>
                {it.submenu.map((s, j) =>
                  s.kind === "sep" ? (
                    <div key={j} role="separator" className="my-1 border-t border-line" />
                  ) : (
                    <button key={s.id} type="button" role="menuitem" onMouseEnter={() => setSubActive(j)} onClick={() => onPick(s.id)} className={row(s, subActive === j)}>
                      <span className="truncate">{s.label}</span>
                    </button>
                  ),
                )}
              </div>
            )}
          </div>
        ),
      )}
    </div>
  );
}
