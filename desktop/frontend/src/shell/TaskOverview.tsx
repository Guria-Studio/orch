import { useState } from "react";
import { ChevronDown, ChevronRight, Search } from "lucide-react";
import type { ProjectTasks } from "../api";
import { statusLabel } from "../board";
import { useT } from "../i18n";
import { blockReason, overview, overviewSummary, type OverviewStatus } from "../taskOverview";
import { StatusDot } from "./bits";

// The right panel's Properties with no task selected: the project at a glance
// (taskOverview.ts) — how many tasks are where, a filter, and the tasks by
// status, done folded. A row opens its task; the panel then shows its details.
export function TaskOverview({ project, onOpenTask }: { project: ProjectTasks | null; onOpenTask: (id: string) => void }) {
  const t = useT();
  const [query, setQuery] = useState("");
  const [unfolded, setUnfolded] = useState<Partial<Record<OverviewStatus, boolean>>>({});
  if (!project) return <div className="flex h-full items-center justify-center px-4 text-center text-xs text-muted-fg">{t("shell.overview.no_project")}</div>;
  const o = overview(project.tasks, query);
  return (
    <div className="flex flex-col gap-2.5 px-3 py-3 text-xs">
      <p className="text-muted-fg">{overviewSummary(o.counts)}</p>
      {project.tasks.length > 0 && (
        <label className="flex items-center gap-2 rounded-md bg-white/5 px-2 py-1.5 text-fg/60 focus-within:bg-white/8">
          <Search className="size-3.5 shrink-0" strokeWidth={1.75} />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("shell.overview.filter")}
            aria-label={t("shell.overview.filter")}
            className="min-w-0 flex-1 bg-transparent text-xs text-fg outline-none placeholder:text-fg/50"
          />
        </label>
      )}
      {query.trim() && o.groups.length === 0 && <p className="py-2 text-center text-muted-fg">{t("shell.overview.no_match", { query: query.trim() })}</p>}
      {o.groups.map((g) => {
        // A search opens every group it found something in.
        const open = query.trim() ? true : (unfolded[g.status] ?? !g.folded);
        return (
          <section key={g.status} className="flex flex-col">
            <button
              type="button"
              aria-expanded={open}
              onClick={() => setUnfolded({ ...unfolded, [g.status]: !open })}
              className="flex h-7 items-center gap-1 rounded-md px-1 font-semibold text-muted-fg/80 hover:text-fg"
            >
              {open ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
              {statusLabel(g.status)}
              <span className="ml-auto font-normal tabular-nums">{g.tasks.length}</span>
            </button>
            {open &&
              g.tasks.map((task) => {
                const reason = blockReason(task);
                return (
                  <button
                    key={task.id}
                    type="button"
                    onClick={() => onOpenTask(task.id)}
                    title={reason ? `${task.title}\n${t("shell.overview.blocked_because", { reason })}` : task.title}
                    className="flex h-7 min-w-0 items-center gap-2 rounded-md px-2 text-left hover:bg-white/5"
                  >
                    <StatusDot status={task.status} />
                    <span className="shrink-0 font-mono text-2xs text-muted-fg">{task.id}</span>
                    <span className="min-w-0 truncate text-[13px] text-fg/90">{task.title}</span>
                  </button>
                );
              })}
          </section>
        );
      })}
    </div>
  );
}
