import { useState, type DragEvent, type ReactNode } from "react";
import { X } from "lucide-react";
import { useT } from "../i18n";
import { hostLabel, hostOf } from "../hosts";
import type { ServersState } from "../servers";
import { ContextMenu } from "./ContextMenu";

// A tab dragged from one pane's strip onto the other's carries its key as this type.
export const TAB_DRAG = "application/x-orch-tab";

export type TabItem = { key: string; title: string; icon: ReactNode; busy?: boolean; dirty?: boolean; root?: string }; // dirty: a file with unsaved changes

// The middle's tabs, after Orca's: icon, title, a close button on hover (or
// always on the active one); middle-click closes too. The strip between them
// still drags the window. With onMove (the middle can split, panes.ts) a
// tab's context menu offers Move to other side, and a tab dragged from the
// other pane's strip and dropped on this one moves here (onDrop).
export function TabBar({
  items,
  active,
  onActivate,
  onClose,
  after,
  servers,
  label,
  onMove,
  onDrop,
}: {
  servers?: ServersState;
  items: TabItem[];
  active: string;
  onActivate: (key: string) => void;
  onClose: (key: string) => void;
  after?: ReactNode;
  label?: string;
  onMove?: (key: string) => void;
  onDrop?: (key: string) => void;
}) {
  const tr = useT();
  const [menu, setMenu] = useState<{ key: string; at: { x: number; y: number } } | null>(null);
  const own = new Set(items.map((t) => t.key));
  // Only another strip's tab is taken: dropping one on its own strip does nothing.
  const dragged = (e: DragEvent) => (onDrop && e.dataTransfer.types.includes(TAB_DRAG) ? e.dataTransfer.getData(TAB_DRAG) : null);
  return (
    <div
      className="flex h-full min-w-0 flex-1 items-end gap-px overflow-x-auto"
      onDragOver={(e) => {
        if (onDrop && e.dataTransfer.types.includes(TAB_DRAG)) e.preventDefault();
      }}
      onDrop={(e) => {
        const key = dragged(e);
        if (!key || own.has(key)) return;
        e.preventDefault();
        onDrop?.(key);
      }}
    >
      <div role="tablist" aria-label={label} className="flex h-full shrink-0 items-end gap-px">
      {items.map((t) => {
        const on = t.key === active;
        return (
          <div
            key={t.key}
            role="tab"
            aria-selected={on}
            tabIndex={0}
            title={t.title}
            onClick={() => onActivate(t.key)}
            onAuxClick={(e) => e.button === 1 && onClose(t.key)}
            onContextMenu={(e) => {
              if (!onMove) return;
              e.preventDefault();
              setMenu({ key: t.key, at: { x: e.clientX, y: e.clientY } });
            }}
            draggable={!!onDrop}
            onDragStart={(e) => {
              e.dataTransfer.setData(TAB_DRAG, t.key);
              e.dataTransfer.effectAllowed = "move";
            }}
            onKeyDown={(e) => e.key === "Enter" && onActivate(t.key)}
            className={`group flex h-[calc(100%-6px)] max-w-52 min-w-28 shrink-0 cursor-pointer items-center gap-1.5 rounded-t-md border border-b-0 px-2.5 text-xs ${
              on ? "border-line bg-bg text-fg" : "border-transparent text-muted-fg hover:bg-white/5 hover:text-fg"
            }`}
            style={{ ["--wails-draggable" as string]: "no-drag" }}
          >
            <span className="shrink-0">{t.icon}</span>
            <span className="min-w-0 flex-1 truncate">{t.title}</span>
            {servers && t.root && hostOf(t.root) !== "local" && (
              <span data-testid="tab-host" className="max-w-20 shrink-0 truncate rounded bg-white/5 px-1 text-[10px] text-muted-fg">
                {hostLabel(hostOf(t.root), servers.servers)}
              </span>
            )}
            {t.busy && <span className="size-1.5 shrink-0 animate-pulse rounded-full bg-yellow-500" />}
            {t.dirty && <span role="img" aria-label={tr("files.editor.unsaved")} title={tr("files.editor.unsaved")} className="size-1.5 shrink-0 rounded-full bg-fg/80" />}
            <button
              type="button"
              aria-label={tr("shell.tab.close", { title: t.title })}
              onClick={(e) => {
                e.stopPropagation();
                onClose(t.key);
              }}
              className={`flex size-4 shrink-0 items-center justify-center rounded hover:bg-white/10 ${on ? "opacity-70" : "opacity-0 group-hover:opacity-70"}`}
            >
              <X className="size-3" />
            </button>
          </div>
        );
      })}
      </div>
      {after}
      {menu && (
        <ContextMenu
          at={menu.at}
          items={[
            { kind: "item", id: "move", label: tr("shell.split.move") },
            { kind: "item", id: "close", label: tr("shell.split.close_tab") },
          ]}
          onPick={(id) => {
            setMenu(null);
            if (id === "move") onMove?.(menu.key);
            else onClose(menu.key);
          }}
          onClose={() => setMenu(null)}
        />
      )}
    </div>
  );
}
