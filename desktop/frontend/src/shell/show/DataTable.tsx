import { useMemo, useState, type KeyboardEvent, type ReactNode } from "react";
import { ArrowDown, ArrowUp, ArrowUpDown } from "lucide-react";
import { createColumnHelper, createSortedRowModel, rowSortingFeature, tableFeatures, useTable, type ColumnDef, type RowData, type SortingState } from "@tanstack/react-table";
import { useT } from "../../i18n";

// A sortable table for the chat's components (arch 004 C7, D7), on TanStack
// Table: it owns the sorted order, this file the markup, the theme and the
// accessibility. A header's button sorts by its column, ascending then
// descending, and the header says so with aria-sort. Rows are in tab order
// when they can be activated: Enter or a click calls onActivate. Every cell
// is React text, never markup (NFR-1).
export type DataColumn<T extends RowData> = {
  id: string;
  header: string;
  value: (row: T) => string | number; // what the column sorts by, and shows unless cell says otherwise
  cell?: (row: T) => ReactNode;
  numeric?: boolean; // right-aligned, tabular figures
};

const features = tableFeatures({ rowSortingFeature, sortedRowModel: createSortedRowModel() });

const ariaSort = (s: false | "asc" | "desc") => (s === "asc" ? "ascending" : s === "desc" ? "descending" : "none");

export function DataTable<T extends RowData>({
  label,
  columns,
  rows,
  rowKey,
  onActivate,
  activateLabel,
  disabledReason,
}: {
  label: string; // the table's accessible name
  columns: DataColumn<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  onActivate?: (row: T) => void;
  activateLabel?: (row: T) => string; // a row's accessible name when it can be activated
  disabledReason?: string; // activation is off, and this says why
}) {
  const t = useT();
  const [sorting, setSorting] = useState<SortingState>([]);
  const defs = useMemo((): ColumnDef<typeof features, T, any>[] => {
    const helper = createColumnHelper<typeof features, T>();
    return columns.map((c): ColumnDef<typeof features, T, any> =>
      helper.accessor((row: T) => c.value(row), {
        id: c.id,
        header: c.header,
        sortDescFirst: false,
        sortFn: (a, b, id) => {
          const x = a.getValue<string | number>(id);
          const y = b.getValue<string | number>(id);
          return typeof x === "number" && typeof y === "number" ? x - y : String(x).localeCompare(String(y), undefined, { numeric: true });
        },
      }),
    );
  }, [columns]);
  const table = useTable(
    {
      features,
      columns: defs,
      data: rows,
      getRowId: (row: T) => rowKey(row),
      state: { sorting },
      onSortingChange: setSorting,
      enableSortingRemoval: false,
      enableMultiSort: false,
    },
    (state) => state,
  );
  const byId = new Map(columns.map((c) => [c.id, c]));
  const active = !!onActivate;
  const disabled = active && !!disabledReason;
  const activate = (row: T) => {
    if (onActivate && !disabled) onActivate(row);
  };
  const onKey = (e: KeyboardEvent, row: T) => {
    if (e.key === "Enter") {
      e.preventDefault();
      activate(row);
    }
  };
  return (
    <div className="overflow-x-auto">
      <table aria-label={label} className="w-full border-collapse text-left text-xs">
        <thead>
          {table.getHeaderGroups().map((group) => (
            <tr key={group.id}>
              {group.headers.map((h) => {
                const c = byId.get(h.column.id);
                const sorted = h.column.getIsSorted();
                const Icon = sorted === "asc" ? ArrowUp : sorted === "desc" ? ArrowDown : ArrowUpDown;
                return (
                  <th key={h.id} scope="col" aria-sort={ariaSort(sorted)} className={`border-b border-line px-2 py-1.5 font-medium text-muted-fg ${c?.numeric ? "text-right" : ""}`}>
                    <button
                      type="button"
                      title={t("show.table.sort", { column: c?.header ?? h.column.id })}
                      onClick={h.column.getToggleSortingHandler()}
                      className={`inline-flex items-center gap-1 rounded hover:text-fg focus-visible:outline focus-visible:outline-1 focus-visible:outline-accent ${sorted ? "text-fg" : ""}`}
                    >
                      {c?.header ?? h.column.id}
                      <Icon aria-hidden className={`size-3 ${sorted ? "" : "opacity-40"}`} />
                    </button>
                  </th>
                );
              })}
            </tr>
          ))}
        </thead>
        <tbody>
          {table.getRowModel().rows.map((r) => {
            const row = r.original;
            return (
              <tr
                key={r.id}
                tabIndex={active ? 0 : undefined}
                aria-label={active && activateLabel ? activateLabel(row) : undefined}
                aria-disabled={disabled || undefined}
                title={disabled ? disabledReason : undefined}
                onClick={active ? () => activate(row) : undefined}
                onKeyDown={active ? (e) => onKey(e, row) : undefined}
                className={`border-b border-line/60 last:border-b-0 ${active ? (disabled ? "cursor-not-allowed opacity-70" : "cursor-pointer hover:bg-muted/50") : ""} focus-visible:bg-muted/60 focus-visible:outline-none`}
              >
                {columns.map((c) => (
                  <td key={c.id} className={`px-2 py-1.5 align-top ${c.numeric ? "text-right tabular-nums" : ""}`}>
                    {c.cell ? c.cell(row) : String(c.value(row))}
                  </td>
                ))}
              </tr>
            );
          })}
        </tbody>
      </table>
      {disabled && <div className="mt-1.5 text-2xs text-muted-fg">{disabledReason}</div>}
    </div>
  );
}
