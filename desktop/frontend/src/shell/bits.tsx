import type { ReactNode } from "react";
import { ArrowRightLeft } from "lucide-react";
import type { Handover, TaskStatus } from "../api";
import { statusLabel } from "../board";
import { shownModel } from "../handover";
import { useLanguage, useT } from "../i18n";

// Status colours after Orca's sidebar: working yellow, done emerald,
// blocked red, waiting grey.
const dot: Record<TaskStatus, string> = {
  "in-progress": "bg-yellow-500 animate-pulse motion-reduce:animate-none",
  done: "bg-emerald-500",
  blocked: "bg-red-500",
  todo: "bg-neutral-500/60",
  backlog: "border border-neutral-500/60",
};

// named: nothing beside the dot says the status, so the dot does.
export function StatusDot({ status, named }: { status: TaskStatus; named?: boolean }) {
  useLanguage();
  return (
    <span className="flex size-3 shrink-0 items-center justify-center" title={statusLabel(status)} role={named ? "img" : undefined} aria-label={named ? statusLabel(status) : undefined}>
      <span className={`size-2 rounded-full ${dot[status] ?? dot.todo}`} />
    </span>
  );
}

// A task's current model, marked when it was handed over. The mark does not
// shrink: in a narrow place the model's name is what gets cut.
export function ModelName({ task, className = "" }: { task: { model: string; handover?: Handover | null }; className?: string }) {
  const t = useT();
  const { model, note } = shownModel(task);
  return (
    <span className={`flex min-w-0 items-center gap-1 ${className}`}>
      {note && (
        <span role="img" aria-label={t("tasks.handover.mark")} title={note} className="flex shrink-0 text-accent-soft">
          <ArrowRightLeft className="size-3" />
        </span>
      )}
      <span className="truncate">{model || "—"}</span>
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
