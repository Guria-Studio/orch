import { useMemo, useState } from "react";
import { BarChart3, Table2 } from "lucide-react";
import { Bar, BarChart, CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { fmt, useT } from "../../i18n";
import { readChart } from "../../show";
import type { BodyProps } from "./bodies";
import { DataTable, type DataColumn } from "./DataTable";

// Series colours: the app's chart tokens (index.css), in the agent's order.
// The agent picks no colour, style or URL: the schema has no field for one.
const COLOURS = 8;
const colour = (i: number) => `var(--color-chart-${(i % COLOURS) + 1})`;

type Row = { i: number; label: string; values: (number | null)[] };

const axisTick = { fill: "var(--color-muted-fg)", fontSize: 10 };

// The agent's Chart (PRD FR-20): its own figures as bars or lines, one
// series per entry, in the app's chart colours, drawn with Recharts (D7). The
// legend names every series in words, each point carries its label, series
// and value in its accessible name, and "Show as table" — a plain button, in
// tab order — draws the same figures through DataTable (NFR-3). Every string
// the agent wrote (title, labels, series names) is React text: no markup, no
// link (NFR-1). ShowItem puts the "Data from the agent" mark above it.
export function AgentChart({ shown }: BodyProps) {
  const t = useT();
  const data = useMemo(() => readChart(shown.data), [shown.data]);
  const [asTable, setAsTable] = useState(false);
  const heading = data.title || t("show.heading.chart");
  const rows = useMemo<Row[]>(() => data.labels.map((label, i) => ({ i, label, values: data.series.map((s) => s.values[i] ?? null) })), [data]);
  const value = (v: number | null) => (v === null ? t("show.chart.no_value") : fmt.number(v));
  const columns = useMemo<DataColumn<Row>[]>(
    () => [
      { id: "label", header: t("show.chart.col.label"), value: (r) => r.label },
      ...data.series.map(
        (s, si): DataColumn<Row> => ({
          id: `s${si}`,
          header: s.name,
          value: (r) => r.values[si] ?? Number.NEGATIVE_INFINITY,
          numeric: true,
          cell: (r) => (r.values[si] === null ? "—" : fmt.number(r.values[si] as number)),
        }),
      ),
    ],
    [data.series, t],
  );
  const pointName = (r: Row | undefined, si: number) =>
    t("show.chart.point", { label: r?.label ?? "", series: data.series[si]?.name ?? "", value: value(r?.values[si] ?? null) });
  const legendId = `${shown.id}-legend`;
  const caption = t("show.chart.table_caption", { title: heading });
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-start gap-x-3 gap-y-1">
        <ul id={legendId} aria-label={heading} className="flex min-w-0 flex-1 flex-wrap gap-x-3 gap-y-1 text-xs">
          {data.series.map((s, i) => (
            <li key={i} className="inline-flex min-w-0 items-center gap-1.5">
              <span aria-hidden className="size-2.5 shrink-0 rounded-sm" style={{ background: colour(i) }} />
              <span className="[overflow-wrap:anywhere]">{s.name}</span>
            </li>
          ))}
        </ul>
        <button
          type="button"
          aria-pressed={asTable}
          onClick={() => setAsTable((v) => !v)}
          className="ml-auto inline-flex items-center gap-1 rounded border border-line-strong px-2 py-0.5 text-2xs hover:bg-muted focus-visible:outline focus-visible:outline-1 focus-visible:outline-accent"
        >
          {asTable ? <BarChart3 aria-hidden className="size-3" /> : <Table2 aria-hidden className="size-3" />}
          {t(asTable ? "show.chart.show_chart" : "show.chart.show_table")}
        </button>
      </div>
      {asTable ? (
        <DataTable label={caption} columns={columns} rows={rows} rowKey={(r) => String(r.i)} />
      ) : (
        <div className="h-48 w-full" role="group" aria-label={heading}>
          <ResponsiveContainer width="100%" height="100%" initialDimension={{ width: 480, height: 192 }}>
            {data.kind === "line" ? (
              <LineChart data={rows} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
                {chrome(value)}
                {data.series.map((s, si) => (
                  <Line
                    key={si}
                    name={s.name}
                    dataKey={(r: Row) => r.values[si]}
                    stroke={colour(si)}
                    strokeWidth={1.5}
                    isAnimationActive={false}
                    connectNulls={false}
                    dot={(props: { cx?: number | null; cy?: number | null; index?: number; payload?: Row }) => (
                      <circle
                        key={`${si}-${props.index ?? 0}`}
                        cx={props.cx ?? 0}
                        cy={props.cy ?? 0}
                        r={props.cx == null || props.cy == null ? 0 : 2.5}
                        fill={colour(si)}
                        role="img"
                        aria-label={pointName(props.payload, si)}
                      />
                    )}
                  />
                ))}
              </LineChart>
            ) : (
              <BarChart data={rows} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
                {chrome(value)}
                {data.series.map((s, si) => (
                  <Bar
                    key={si}
                    name={s.name}
                    dataKey={(r: Row) => r.values[si]}
                    fill={colour(si)}
                    isAnimationActive={false}
                    shape={(props: { x?: number; y?: number; width?: number; height?: number; payload?: Row }) => (
                      <rect x={props.x} y={props.y} width={props.width} height={props.height} fill={colour(si)} role="img" aria-label={pointName(props.payload, si)} />
                    )}
                  />
                ))}
              </BarChart>
            )}
          </ResponsiveContainer>
        </div>
      )}
    </div>
  );
}

// The grid, axes and tooltip both kinds share; the tooltip writes values in
// the window's language and draws names as text.
function chrome(value: (v: number | null) => string) {
  return [
    <CartesianGrid key="grid" vertical={false} stroke="var(--color-line-strong)" />,
    <XAxis key="x" dataKey="label" tick={axisTick} tickLine={false} axisLine={{ stroke: "var(--color-line-strong)" }} interval="preserveStartEnd" />,
    <YAxis key="y" tickFormatter={(v: number) => fmt.number(v)} tick={axisTick} tickLine={false} axisLine={false} width={56} />,
    <Tooltip
      key="tip"
      cursor={{ fill: "var(--color-hover)", opacity: 0.4 }}
      contentStyle={{ background: "var(--color-card)", border: "1px solid var(--color-line-strong)", borderRadius: 6, fontSize: 11, color: "var(--color-fg)" }}
      labelStyle={{ color: "var(--color-fg)" }}
      formatter={(v) => value(typeof v === "number" ? v : null)}
    />,
  ];
}
