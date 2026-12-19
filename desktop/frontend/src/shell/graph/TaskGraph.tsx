import { useMemo } from "react";
import { projectBase, type ProjectRef, type Task } from "../../api";
import { CARD_H, CARD_W, drawing } from "../../board";
import { taskGraphKey } from "../../graphViews";
import { useT } from "../../i18n";
import { StatusDot } from "../bits";
import { GraphCanvas } from "./GraphCanvas";
import type { CanvasNode } from "./canvasApi";

const statusBorder: Record<string, string> = {
  "in-progress": "border-yellow-500/50",
  done: "border-emerald-500/40",
  blocked: "border-red-500/50",
  todo: "border-line-strong",
  backlog: "border-line",
};

// A CSS colour per status, for the minimap's marks.
const statusTone: Record<string, string> = {
  "in-progress": "#eab308",
  done: "#10b981",
  blocked: "#ef4444",
  todo: "#71717a",
  backlog: "#3f3f46",
};

// The task graph on the canvas: every task a card, each after the tasks it
// depends on. A lazy chunk of Tasks (docs/arch/007-workspace-interactions.md, D5).
export function TaskGraph({ project, tasks, selected, onSelect }: { project: ProjectRef; tasks: Task[]; selected: string; onSelect: (id: string) => void }) {
  const t = useT();
  const d = useMemo(() => drawing(tasks), [tasks]);
  const nodes = useMemo<CanvasNode[]>(
    () =>
      tasks.flatMap((task) => {
        const p = d.pos.get(task.id);
        return p ? [{ id: task.id, rect: { x: p.x, y: p.y, w: CARD_W, h: CARD_H }, tone: statusTone[task.status] ?? statusTone.todo }] : [];
      }),
    [tasks, d],
  );
  return (
    <GraphCanvas drawing={d} nodes={nodes} viewKey={taskGraphKey(projectBase(project))} label={t("canvas.label.tasks")}>
      <svg width={d.width} height={d.height} className="absolute inset-0 overflow-visible" aria-hidden>
        {d.edges.map((e) => (
          <path
            key={`${e.source}>${e.target}`}
            d={e.d}
            fill="none"
            strokeWidth={1.5}
            className={selected === e.source || selected === e.target ? "stroke-accent" : "stroke-white/20"}
          />
        ))}
      </svg>
      {tasks.map((task) => {
        const p = d.pos.get(task.id);
        if (!p) return null;
        return (
          // A div, not a button: WebKit does not clip a button's text to its
          // box, so long titles spilled out of the card.
          <div
            key={task.id}
            role="button"
            tabIndex={0}
            data-canvas-node={task.id}
            onClick={() => onSelect(task.id)}
            onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && onSelect(task.id)}
            title={task.title}
            className={`absolute flex cursor-pointer flex-col justify-center gap-0.5 overflow-hidden rounded-md border bg-card px-2.5 py-1.5 hover:border-accent/60 ${selected === task.id ? "border-accent" : statusBorder[task.status]}`}
            style={{ left: p.x, top: p.y, width: CARD_W, height: CARD_H }}
          >
            <span className="flex min-w-0 items-center gap-1.5 font-mono text-3xs text-muted-fg">
              <StatusDot status={task.status} />
              <span className="truncate">{task.id}</span>
            </span>
            <span className="line-clamp-2 text-xs leading-snug break-words">{task.title}</span>
          </div>
        );
      })}
    </GraphCanvas>
  );
}
