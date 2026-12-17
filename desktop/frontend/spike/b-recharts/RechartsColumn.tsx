// Stack B: Recharts + TanStack Table, styled only with the app's Tailwind
// tokens (bg-card, border-line, text-muted-fg, accent...). shadcn-charts style
// without the shadcn CLI: a card, a tooltip and series colours from CSS vars.
import { useState, type ReactNode } from "react";
import {
  createColumnHelper,
  flexRender,
  getCoreRowModel,
  getSortedRowModel,
  useReactTable,
  type SortingState,
} from "@tanstack/react-table";
import { Bar, BarChart, CartesianGrid, Cell, Pie, PieChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { ArrowDown, ArrowUp, ArrowUpDown, Play, SlidersHorizontal } from "lucide-react";
import { estimate, providers, relTime, spend, spendTotal, tasks, usd, type TaskRow, type TaskStatus } from "../data";

const color = (i: number) => `var(--color-chart-${i + 1})`;

function Card({ title, subtitle, children }: { title: string; subtitle?: ReactNode; children: ReactNode }) {
  return (
    <section className="rounded-xl border border-line bg-card p-4 shadow-sm">
      <header className="mb-3">
        <h3 className="text-sm font-semibold text-fg">{title}</h3>
        {subtitle && <p className="text-xs text-muted-fg">{subtitle}</p>}
      </header>
      {children}
    </section>
  );
}

const pill: Record<TaskStatus, string> = {
  "in-progress": "bg-yellow-500/15 text-yellow-700 dark:text-yellow-300 ring-yellow-500/30",
  done: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 ring-emerald-500/30",
  blocked: "bg-red-500/15 text-red-700 dark:text-red-300 ring-red-500/30",
  todo: "bg-muted text-muted-fg ring-line-strong",
  backlog: "bg-transparent text-muted-fg ring-line-strong",
};

function StatusPill({ status }: { status: TaskStatus }) {
  return (
    <span className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2 py-0.5 text-2xs font-medium ring-1 ring-inset ${pill[status]}`}>
      <span className="size-1.5 rounded-full bg-current" />
      {status}
    </span>
  );
}

const statusOrder: Record<TaskStatus, number> = { "in-progress": 0, blocked: 1, todo: 2, backlog: 3, done: 4 };
const col = createColumnHelper<TaskRow>();
const columns = [
  col.accessor("id", { header: "ID", cell: (c) => <span className="font-mono text-muted-fg">{c.getValue()}</span> }),
  col.accessor("title", { header: "Title", cell: (c) => <span className="text-fg">{c.getValue()}</span> }),
  col.accessor("status", {
    header: "Status",
    sortingFn: (a, b) => statusOrder[a.original.status] - statusOrder[b.original.status],
    cell: (c) => <StatusPill status={c.getValue()} />,
  }),
  col.accessor("provider", {
    header: "Provider / model",
    cell: (c) => (
      <span>
        <span className="text-fg">{c.getValue()}</span> <span className="text-muted-fg">{c.row.original.model}</span>
      </span>
    ),
  }),
  col.accessor("cost", { header: "Cost", meta: { right: true }, cell: (c) => (c.getValue() ? usd(c.getValue()) : "—") }),
  col.accessor("updated", { header: "Updated", meta: { right: true }, cell: (c) => <span className="text-muted-fg">{relTime(c.getValue())}</span> }),
];

function TasksTable() {
  const [sorting, setSorting] = useState<SortingState>([{ id: "updated", desc: true }]);
  const table = useReactTable({
    data: tasks,
    columns,
    state: { sorting },
    onSortingChange: setSorting,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
  });
  return (
    <Card title="Tasks" subtitle={`${tasks.length} tasks`}>
      <div className="-mx-4 overflow-x-auto">
        <table className="w-full text-xs tabular-nums">
          <thead>
            {table.getHeaderGroups().map((hg) => (
              <tr key={hg.id} className="border-y border-line bg-muted/40">
                {hg.headers.map((h) => {
                  const dir = h.column.getIsSorted();
                  const right = (h.column.columnDef.meta as { right?: boolean } | undefined)?.right;
                  const Icon = dir === "asc" ? ArrowUp : dir === "desc" ? ArrowDown : ArrowUpDown;
                  return (
                    <th
                      key={h.id}
                      aria-sort={dir === "asc" ? "ascending" : dir === "desc" ? "descending" : "none"}
                      className={`px-4 py-2 font-medium text-muted-fg ${right ? "text-right" : "text-left"}`}
                    >
                      <button
                        type="button"
                        onClick={h.column.getToggleSortingHandler()}
                        className={`inline-flex items-center gap-1 rounded hover:text-fg focus-visible:outline-2 focus-visible:outline-accent ${dir ? "text-fg" : ""}`}
                      >
                        {flexRender(h.column.columnDef.header, h.getContext())}
                        <Icon className={`size-3 ${dir ? "opacity-100" : "opacity-40"}`} aria-hidden />
                      </button>
                    </th>
                  );
                })}
              </tr>
            ))}
          </thead>
          <tbody>
            {table.getRowModel().rows.map((r) => (
              <tr key={r.id} className="border-b border-line last:border-0 hover:bg-hover/40">
                {r.getVisibleCells().map((c) => (
                  <td
                    key={c.id}
                    className={`px-4 py-2 ${(c.column.columnDef.meta as { right?: boolean } | undefined)?.right ? "text-right" : ""}`}
                  >
                    {flexRender(c.column.columnDef.cell, c.getContext())}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}

function ChartTooltip({ active, payload, label }: { active?: boolean; payload?: { name?: string; value?: number; color?: string }[]; label?: string }) {
  if (!active || !payload?.length) return null;
  const total = payload.reduce((s, p) => s + (p.value ?? 0), 0);
  return (
    <div className="min-w-36 rounded-lg border border-line-strong bg-card px-3 py-2 text-xs shadow-lg">
      <div className="mb-1 font-medium text-fg">{label}</div>
      {payload.map((p) => (
        <div key={p.name} className="flex items-center justify-between gap-4">
          <span className="flex items-center gap-1.5 text-muted-fg">
            <span className="size-2 rounded-sm" style={{ background: p.color }} />
            {p.name}
          </span>
          <span className="tabular-nums text-fg">{usd(p.value ?? 0)}</span>
        </div>
      ))}
      <div className="mt-1 flex justify-between border-t border-line pt-1 text-fg">
        <span>total</span>
        <span className="tabular-nums">{usd(total)}</span>
      </div>
    </div>
  );
}

function Legend() {
  return (
    <div className="mt-2 flex flex-wrap gap-3 text-2xs text-muted-fg">
      {providers.map((p, i) => (
        <span key={p} className="flex items-center gap-1.5">
          <span className="size-2 rounded-sm" style={{ background: color(i) }} />
          {p}
        </span>
      ))}
    </div>
  );
}

function CostChart() {
  return (
    <Card
      title="Spend, last 14 days"
      subtitle={
        <>
          <span className="text-lg font-semibold text-fg tabular-nums">{usd(spendTotal)}</span> total
        </>
      }
    >
      <div className="h-56">
        <ResponsiveContainer width="100%" height="100%">
          <BarChart title={`Daily spend per provider, last 14 days; ${usd(spendTotal)} total`} data={spend} margin={{ top: 4, right: 0, left: -16, bottom: 0 }}>
            <CartesianGrid vertical={false} stroke="var(--color-line)" />
            <XAxis dataKey="day" tickLine={false} axisLine={false} tick={{ fill: "var(--color-muted-fg)", fontSize: 10 }} interval={1} />
            <YAxis tickLine={false} axisLine={false} tick={{ fill: "var(--color-muted-fg)", fontSize: 10 }} tickFormatter={(v) => `$${v}`} />
            <Tooltip content={<ChartTooltip />} cursor={{ fill: "var(--color-hover)", opacity: 0.4 }} />
            {providers.map((p, i) => (
              <Bar
                key={p}
                dataKey={p}
                stackId="spend"
                fill={color(i)}
                radius={i === providers.length - 1 ? [4, 4, 0, 0] : [0, 0, 0, 0]}
                isAnimationActive={false}
              />
            ))}
          </BarChart>
        </ResponsiveContainer>
      </div>
      <Legend />
    </Card>
  );
}

function EstimateCard() {
  const e = estimate;
  return (
    <Card title="Next run" subtitle={`${e.tasks} tasks ready · ${e.parallel} in parallel`}>
      <div className="grid grid-cols-[1fr_auto] items-center gap-4">
        <dl className="grid grid-cols-2 gap-x-6 gap-y-3">
          <div>
            <dt className="text-2xs text-muted-fg">Tasks</dt>
            <dd className="text-xl font-semibold tabular-nums text-fg">{e.tasks}</dd>
          </div>
          <div>
            <dt className="text-2xs text-muted-fg">Duration</dt>
            <dd className="text-xl font-semibold tabular-nums text-fg">
              {e.minutesLow}–{e.minutesHigh}
              <span className="ml-1 text-xs font-normal text-muted-fg">min</span>
            </dd>
          </div>
          <div className="col-span-2">
            <dt className="text-2xs text-muted-fg">Estimated cost</dt>
            <dd className="text-xl font-semibold tabular-nums text-fg">
              {usd(e.costLow)} <span className="text-muted-fg">–</span> {usd(e.costHigh)}
            </dd>
          </div>
        </dl>
        <div className="size-28">
          <ResponsiveContainer width="100%" height="100%">
            <PieChart title="Estimated cost per provider">
              <Pie data={e.byProvider} dataKey="cost" nameKey="provider" innerRadius="62%" outerRadius="100%" paddingAngle={2} stroke="none" isAnimationActive={false}>
                {e.byProvider.map((p) => (
                  <Cell key={p.provider} fill={color(providers.indexOf(p.provider))} />
                ))}
              </Pie>
            </PieChart>
          </ResponsiveContainer>
        </div>
      </div>
      <ul className="mt-3 space-y-1.5">
        {e.byProvider.map((p) => {
          const pct = (p.cost / e.byProvider.reduce((s, x) => s + x.cost, 0)) * 100;
          return (
            <li key={p.provider} className="grid grid-cols-[5rem_1fr_3rem_4rem] items-center gap-2 text-xs">
              <span className="text-fg">{p.provider}</span>
              <span className="h-1.5 overflow-hidden rounded-full bg-muted">
                <span className="block h-full rounded-full" style={{ width: `${pct}%`, background: color(providers.indexOf(p.provider)) }} />
              </span>
              <span className="text-right text-muted-fg">{p.tasks} task{p.tasks > 1 ? "s" : ""}</span>
              <span className="text-right tabular-nums text-fg">{usd(p.cost)}</span>
            </li>
          );
        })}
      </ul>
      <div className="mt-4 flex justify-end gap-2 border-t border-line pt-3">
        <button
          type="button"
          className="inline-flex items-center gap-1.5 rounded-md border border-line-strong px-3 py-1.5 text-xs font-medium text-fg hover:bg-hover focus-visible:outline-2 focus-visible:outline-accent"
        >
          <SlidersHorizontal className="size-3.5" /> Adjust
        </button>
        <button
          type="button"
          className="inline-flex items-center gap-1.5 rounded-md bg-accent px-3 py-1.5 text-xs font-medium text-white hover:bg-accent-soft focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
          <Play className="size-3.5" /> Run
        </button>
      </div>
    </Card>
  );
}

export function RechartsColumn() {
  return (
    <div className="flex flex-col gap-4">
      <TasksTable />
      <CostChart />
      <EstimateCard />
    </div>
  );
}
