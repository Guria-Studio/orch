import { useEffect, useRef } from "react";
import { serverDownDetail, type AttentionItem } from "../attention";
import { useT } from "../i18n";
import { usePopover } from "./usePopover";

// The dot at the corner of the Agents icon: its own focusable button with the
// count and a "!" (not colour alone), opening a list of the tasks that need
// the operator. Rail renders its wrapper `relative`. A run that died has no
// task: its row opens the project, and is plain text without onOpenProject.
type Props = { items: AttentionItem[]; onOpenTask: (projectBase: string, taskId: string) => void; onOpenProject?: (projectBase: string) => void };

export function AttentionButton({ items, onOpenTask, onOpenProject }: Props) {
  const t = useT();
  const { open, setOpen, ref } = usePopover();
  const dot = useRef<HTMLButtonElement>(null);
  const rows = useRef<(HTMLButtonElement | null)[]>([]);
  const wasOpen = useRef(false);
  const picked = useRef(false);

  // Focus without scrolling the page; the row comes into view in the list.
  const show = (row: HTMLButtonElement | null | undefined) => {
    row?.focus({ preventScroll: true });
    row?.scrollIntoView?.({ block: "nearest" });
  };

  useEffect(() => {
    if (open) show(rows.current.find(Boolean));
    else if (wasOpen.current && !picked.current) dot.current?.focus();
    wasOpen.current = open;
    picked.current = false;
  }, [open]);

  if (items.length === 0) return null;
  // A cut list: the count is only a floor, and says so.
  const more = items.some((i) => i.more);

  const pick = (it: AttentionItem) => {
    picked.current = true;
    setOpen(false);
    if (it.taskId) onOpenTask(it.projectBase, it.taskId);
    else onOpenProject?.(it.projectBase);
  };
  const move = (from: number, step: number) => {
    const buttons = rows.current.slice(0, items.length).filter((b) => b !== null);
    const at = buttons.indexOf(rows.current[from]!);
    show(buttons[(at + step + buttons.length) % buttons.length]);
  };
  const row = "flex flex-col items-start rounded px-2 py-1 text-left";

  return (
    <div ref={ref} className="absolute -right-1 -top-1">
      <button
        ref={dot}
        type="button"
        aria-label={t(more ? "agentsPanel.attention.name_more" : "agentsPanel.attention.name", { count: items.length })}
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
        <span aria-hidden="true">{more ? `${items.length}+` : items.length}</span>
        <span aria-hidden="true">!</span>
      </button>
      {open && (
        // 12rem: the title strip and the three rail buttons above this one
        // (168 px), and 24 px to spare. A new one above it changes the number.
        <div role="group" aria-label={t("agentsPanel.attention.title")} className="absolute left-full top-0 z-50 ml-2 flex max-h-[calc(100vh-12rem)] w-64 flex-col overflow-y-auto rounded-md border bg-popover p-1 text-xs shadow-md">
          <div className="px-2 py-1 font-medium">{t("agentsPanel.attention.title")}</div>
          {items.map((it, i) => {
            const key = `${it.projectBase}/${it.taskId}/${it.reason}/${it.detail}`;
            const body = (
              <>
                <span className="text-muted-foreground">{it.taskId ? `${it.projectName} · ${it.taskId}` : it.projectName}</span>
                {it.title && <span>{it.title}</span>}
                <span className="text-muted-foreground">{t(`agentsPanel.attention.reason.${it.reason}`)}</span>
                {it.reason === "server_down" && <span className="break-all text-muted-foreground">{serverDownDetail(it.detail, t)}</span>}
              </>
            );
            if (!it.taskId && !onOpenProject)
              return (
                <div key={key} className={row}>
                  {body}
                </div>
              );
            return (
              <button
                key={key}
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
                className={`${row} hover:bg-accent focus:bg-accent`}
              >
                {body}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
