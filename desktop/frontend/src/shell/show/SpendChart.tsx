import { useMemo, useState } from "react";
import { Table2, BarChart3 } from "lucide-react";
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { fmt, useT } from "../../i18n";
import { readSpend } from "../../show";
import type { BodyProps } from "./bodies";
import { DataTable, type DataColumn } from "./DataTable";

// Series colours: the app's chart tokens (index.css), in order of spend.
const COLOURS = 8;
const colour = (i: number) => `var(--color-chart-${(i % COLOURS) + 1})`;

// A UTC day ("2026-12-17") in the window's language; noon UTC keeps it the
// same calendar day in any time zone a person is likely in.
const dayLabel = (day: string) => fmt.day(`${day}T12:00:00Z`);

type Row = { day: string; label: string; costs: Record<string, number>; total: number };

// The Spend component (PRD FR-18, FR-19): the project's spend per UTC day,
// one stacked series per provider, drawn with Recharts (D7) in the app's
// colours. The legend writes every provider's total in numbers, each bar
// carries its value in its accessible name, and "Show as table" — a plain
// button, in tab order — draws the same figures as a table (NFR-3). A period
// with nothing recorded says so instead of drawing an empty chart. Provider
// names are text.
export function SpendChart({ shown }: BodyProps) {
  const t = useT();
  const data = useMemo(() => readSpend(shown.data), [shown.data]);
  const [asTable, setAsTable] = useState(false);
  const providers = useMemo(() => Object.entries(data.totals).sort(([a, x], [b, y]) => y - x || a.localeCompare(b)).map(([name]) => name), [data.totals]);
  const rows = useMemo<Row[]>(
    () => data.daily.map((d) => ({ day: d.day, label: dayLabel(d.day), costs: d.by_backend, total: Object.values(d.by_backend).reduce((a, b) => a + b, 0) })),
    [data.daily],
  );
  const columns = useMemo<DataColumn<Row>[]>(
    () => [
      { id: "day", header: t("show.spend.col.day"), value: (r) => r.day, cell: (r) => <span className="whitespace-nowrap">{r.label}</span> },
      ...providers.map((p): DataColumn<Row> => ({ id: `p:${p}`, header: p, value: (r) => r.costs[p] ?? 0, numeric: true, cell: (r) => fmt.usd(r.costs[p] ?? 0) })),
      { id: "total", header: t("show.spend.col.total"), value: (r) => r.total, numeric: true, cell: (r) => fmt.usd(r.total) },
    ],
    [providers, t],
  );
  if (providers.length === 0) {
    return <div className="text-xs text-muted-fg">{t("show.spend.empty", { days: fmt.number(data.days) })}</div>;
  }
  const total = Object.values(data.totals).reduce((a, b) => a + b, 0);
  const from = data.from ? dayLabel(data.from) : "";
  const to = data.to ? dayLabel(data.to) : "";
  const legendId = `${shown.id}-legend`;
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <span className="text-2xs text-muted-fg">{t("show.spend.period", { from, to })}</span>
        <span id={legendId} className="text-xs font-medium tabular-nums">
          {t("show.spend.total", { cost: fmt.usd(total) })}
        </span>
        <button
          type="button"
          aria-pressed={asTable}
          onClick={() => setAsTable((v) => !v)}
          className="ml-auto inline-flex items-center gap-1 rounded border border-line-strong px-2 py-0.5 text-2xs hover:bg-muted focus-visible:outline focus-visible:outline-1 focus-visible:outline-accent"
        >
          {asTable ? <BarChart3 aria-hidden className="size-3" /> : <Table2 aria-hidden className="size-3" />}
          {t(asTable ? "show.spend.show_chart" : "show.spend.show_table")}
        </button>
      </div>
      <ul aria-labelledby={legendId} className="flex flex-wrap gap-x-3 gap-y-1 text-xs">
        {providers.map((p, i) => (
          <li key={p} className="inline-flex items-center gap-1.5">
            <span aria-hidden className="size-2.5 rounded-sm" style={{ background: colour(i) }} />
            <span>{p}</span>
            <span className="tabular-nums text-muted-fg">{fmt.usd(data.totals[p] ?? 0)}</span>
          </li>
        ))}
      </ul>
      {asTable ? (
        <DataTable label={t("show.spend.table_caption", { from, to })} columns={columns} rows={rows} rowKey={(r) => r.day} />
      ) : (
        <div className="h-48 w-full" role="group" aria-label={t("show.spend.table_caption", { from, to })}>
          <ResponsiveContainer width="100%" height="100%" initialDimension={{ width: 480, height: 192 }}>
            <BarChart data={rows} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
              <CartesianGrid vertical={false} stroke="var(--color-line-strong)" />
              <XAxis dataKey="label" tick={{ fill: "var(--color-muted-fg)", fontSize: 10 }} tickLine={false} axisLine={{ stroke: "var(--color-line-strong)" }} interval="preserveStartEnd" />
              <YAxis tickFormatter={(v: number) => fmt.usd(v)} tick={{ fill: "var(--color-muted-fg)", fontSize: 10 }} tickLine={false} axisLine={false} width={56} />
              <Tooltip
                cursor={{ fill: "var(--color-hover)", opacity: 0.4 }}
                contentStyle={{ background: "var(--color-card)", border: "1px solid var(--color-line-strong)", borderRadius: 6, fontSize: 11, color: "var(--color-fg)" }}
                labelStyle={{ color: "var(--color-fg)" }}
                formatter={(v) => fmt.usd(Number(v))}
              />
              {providers.map((p, i) => (
                <Bar
                  key={p}
                  name={p}
                  stackId="spend"
                  dataKey={(r: Row) => r.costs[p] ?? 0}
                  fill={colour(i)}
                  isAnimationActive={false}
                  shape={(props: { x?: number; y?: number; width?: number; height?: number; payload?: Row }) => (
                    <rect
                      x={props.x}
                      y={props.y}
                      width={props.width}
                      height={props.height}
                      fill={colour(i)}
                      role="img"
                      aria-label={t("show.spend.bar", { day: props.payload?.label ?? "", provider: p, cost: fmt.usd(props.payload?.costs[p] ?? 0) })}
                    />
                  )}
                />
              ))}
            </BarChart>
          </ResponsiveContainer>
        </div>
      )}
    </div>
  );
}
