import type { ReactNode } from "react";
import { X } from "lucide-react";
import { useT } from "../i18n";
import { hostLabel, hostOf } from "../hosts";
import type { ServersState } from "../servers";

export type TabItem = { key: string; title: string; icon: ReactNode; busy?: boolean; dirty?: boolean; root?: string }; // dirty: a file with unsaved changes

// The middle's tabs, after Orca's: icon, title, a close button on hover (or
// always on the active one); middle-click closes too. The strip between them
// still drags the window.
export function TabBar({ items, active, onActivate, onClose, after, servers }: { servers?: ServersState; items: TabItem[]; active: string; onActivate: (key: string) => void; onClose: (key: string) => void; after?: ReactNode }) {
  const tr = useT();
  return (
    <div className="flex h-full min-w-0 flex-1 items-end gap-px overflow-x-auto">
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
      {after}
    </div>
  );
}
