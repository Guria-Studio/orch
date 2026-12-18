import type { ReactNode } from "react";
import type { TaskStatus } from "../api";
import { statusLabel } from "../board";
import { useLanguage } from "../i18n";

// Status colours after Orca's sidebar: working yellow, done emerald,
// blocked red, waiting grey.
const dot: Record<TaskStatus, string> = {
  "in-progress": "bg-yellow-500 animate-pulse",
  done: "bg-emerald-500",
  blocked: "bg-red-500",
  todo: "bg-neutral-500/60",
  backlog: "border border-neutral-500/60",
};

export function StatusDot({ status }: { status: TaskStatus }) {
  useLanguage();
  return (
    <span className="flex size-3 shrink-0 items-center justify-center" title={statusLabel(status)}>
      <span className={`size-2 rounded-full ${dot[status] ?? dot.todo}`} />
    </span>
  );
}

export function Kbd({ children }: { children: ReactNode }) {
  return (
    <kbd className="inline-flex min-w-6 justify-center rounded border border-line-strong bg-muted/70 px-1.5 py-0.5 font-sans text-xs font-medium text-muted-fg shadow-sm">
      {children}
    </kbd>
  );
}

export function IconButton({
  label,
  onClick,
  children,
  active,
}: {
  label: string;
  onClick: () => void;
  children: ReactNode;
  active?: boolean;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onClick}
      className={`flex size-7 items-center justify-center rounded-md text-muted-fg transition-colors hover:bg-white/8 hover:text-fg ${active ? "bg-white/10 text-fg" : ""}`}
    >
      {children}
    </button>
  );
}

// The drag handle on a side panel's edge.
export function ResizeHandle({ side, onPointerDown }: { side: "left" | "right"; onPointerDown: (e: React.PointerEvent<HTMLElement>) => void }) {
  return (
    <div
      role="separator"
      aria-orientation="vertical"
      onPointerDown={onPointerDown}
      className={`absolute top-0 z-10 h-full w-1 cursor-col-resize transition-colors hover:bg-accent/50 ${side === "left" ? "-right-0.5" : "-left-0.5"}`}
    />
  );
}
