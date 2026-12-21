import { useEffect, useRef } from "react";
import type { AttentionItem } from "../attention";
import { useT } from "../i18n";
import { usePopover } from "./usePopover";

// The dot at the corner of the Agents icon: its own focusable button with the
// count and a "!" (not colour alone), opening a list of the tasks that need
// the operator. Rail renders its wrapper `relative`.
export function AttentionButton({ items, onOpenTask }: { items: AttentionItem[]; onOpenTask: (projectBase: string, taskId: string) => void }) {
  const t = useT();
  const { open, setOpen, ref } = usePopover();
  const dot = useRef<HTMLButtonElement>(null);
  const rows = useRef<(HTMLButtonElement | null)[]>([]);
  const wasOpen = useRef(false);
  const picked = useRef(false);

  useEffect(() => {
    if (open) rows.current[0]?.focus();
    else if (wasOpen.current && !picked.current) dot.current?.focus();
    wasOpen.current = open;
    picked.current = false;
  }, [open]);

  if (items.length === 0) return null;

  const pick = (it: AttentionItem) => {
    picked.current = true;
    setOpen(false);
    onOpenTask(it.projectBase, it.taskId);
  };
  const move = (from: number, step: number) => rows.current[(from + step + items.length) % items.length]?.focus();

  return (
    <div ref={ref} className="absolute -right-1 -top-1">
      <button
        ref={dot}
        type="button"
        aria-label={t("agentsPanel.attention.name", { count: items.length })}
        aria-haspopup="true"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        onKeyDown={(e) => {
          if (e.key !== "Enter") return;
          e.preventDefault();
          setOpen(!open);
        }}
        className="flex min-h-4 min-w-4 items-center justify-center gap-px rounded-full px-1 text-[10px] font-semibold leading-none"
      >
        <span aria-hidden="true">{items.length}</span>
        <span aria-hidden="true">!</span>
      </button>
      {open && (
        <div role="group" aria-label={t("agentsPanel.attention.title")} className="absolute left-full top-0 z-50 ml-2 flex w-64 flex-col rounded-md border bg-popover p-1 text-xs shadow-md">
          <div className="px-2 py-1 font-medium">{t("agentsPanel.attention.title")}</div>
          {items.map((it, i) => (
            <button
              key={`${it.projectBase}/${it.taskId}/${it.reason}`}
              ref={(el) => {
                rows.current[i] = el;
              }}
              type="button"
              onClick={() => pick(it)}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown") (e.preventDefault(), move(i, 1));
                else if (e.key === "ArrowUp") (e.preventDefault(), move(i, -1));
                else if (e.key === "Enter") (e.preventDefault(), pick(it));
              }}
              className="flex flex-col items-start rounded px-2 py-1 text-left hover:bg-accent focus:bg-accent"
            >
              <span className="text-muted-foreground">
                {it.projectName} · {it.taskId}
              </span>
              <span>{it.title}</span>
              <span className="text-muted-foreground">{t(`agentsPanel.attention.reason.${it.reason}`)}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
