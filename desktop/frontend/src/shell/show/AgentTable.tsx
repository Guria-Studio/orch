import { useMemo } from "react";
import { useT } from "../../i18n";
import { readTable } from "../../show";
import type { BodyProps } from "./bodies";
import { DataTable, type DataColumn } from "./DataTable";

type Row = { i: number; cells: string[] };

// The agent's Table (PRD FR-21): its own columns and rows over DataTable,
// sortable by any column from the keyboard with aria-sort (NFR-3). Every
// header and cell is React text, never markup or a link (NFR-1); rows open
// nothing. ShowItem puts the "Data from the agent" mark above it.
export function AgentTable({ shown }: BodyProps) {
  const t = useT();
  const data = useMemo(() => readTable(shown.data), [shown.data]);
  const rows = useMemo<Row[]>(() => data.rows.map((cells, i) => ({ i, cells })), [data.rows]);
  const columns = useMemo<DataColumn<Row>[]>(
    () =>
      data.columns.map((header, ci) => ({
        id: `c${ci}`,
        header,
        value: (r) => r.cells[ci] ?? "",
        cell: (r) => <span className="[overflow-wrap:anywhere]">{r.cells[ci] ?? ""}</span>,
      })),
    [data.columns],
  );
  return (
    <div className="space-y-1.5">
      <DataTable label={data.title || t("show.heading.table")} columns={columns} rows={rows} rowKey={(r) => String(r.i)} />
      {rows.length === 0 && <div className="text-xs text-muted-fg">{t("show.table.empty")}</div>}
    </div>
  );
}
