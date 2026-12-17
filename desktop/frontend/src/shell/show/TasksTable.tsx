import { useMemo } from "react";
import type { TaskStatus } from "../../api";
import { statusLabel } from "../../board";
import { fmt, useT } from "../../i18n";
import { readTasks, type TaskRow } from "../../show";
import { StatusDot } from "../bits";
import type { BodyProps } from "./bodies";
import { useShowActions } from "./actions";
import { DataTable, type DataColumn } from "./DataTable";

// The Tasks component (PRD FR-10, FR-11): the rows orch resolved for the
// agent's filter, each opening its task; "and N more" past the cap; the
// filter named when nothing matched. A status is its word and its dot, never
// colour alone. Opening waits while the conversation's server is offline.
export function TasksTable({ shown }: BodyProps) {
  const t = useT();
  const actions = useShowActions();
  const data = useMemo(() => readTasks(shown.data), [shown.data]);
  const columns = useMemo<DataColumn<TaskRow>[]>(
    () => [
      { id: "id", header: t("show.tasks.col.id"), value: (r) => r.id, cell: (r) => <span className="font-mono whitespace-nowrap">{r.id}</span> },
      { id: "title", header: t("show.tasks.col.title"), value: (r) => r.title },
      {
        id: "status",
        header: t("show.tasks.col.status"),
        value: (r) => statusLabel(r.status as TaskStatus),
        cell: (r) => (
          <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
            <StatusDot status={r.status as TaskStatus} />
            {statusLabel(r.status as TaskStatus)}
          </span>
        ),
      },
      { id: "phase", header: t("show.tasks.col.phase"), value: (r) => r.phase, numeric: true, cell: (r) => fmt.number(r.phase) },
      { id: "deps", header: t("show.tasks.col.deps"), value: (r) => r.deps, numeric: true, cell: (r) => fmt.number(r.deps) },
    ],
    [t],
  );
  if (!data.rows.length) {
    const status = data.filter.status ?? [];
    return (
      <div className="text-xs text-muted-fg">
        {status.length ? t("show.tasks.empty_status", { status: fmt.list(status.map((s) => statusLabel(s as TaskStatus).toLowerCase())) }) : t("show.tasks.empty")}
      </div>
    );
  }
  const more = data.total - data.rows.length;
  const canOpen = !!actions.project;
  return (
    <div>
      <DataTable
        label={t("show.heading.tasks")}
        columns={columns}
        rows={data.rows}
        rowKey={(r) => r.id}
        onActivate={canOpen ? (r) => actions.openTask(actions.project, r.id) : undefined}
        activateLabel={(r) => t("show.tasks.open", { id: r.id })}
        disabledReason={actions.blocked || undefined}
      />
      {more > 0 && <div className="mt-1.5 text-2xs text-muted-fg">{t("show.tasks.more", { count: fmt.number(more) })}</div>}
    </div>
  );
}
