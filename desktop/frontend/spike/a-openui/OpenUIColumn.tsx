// Stack A: OpenUI (@openuidev/react-ui, MIT), its primitives fed static data.
// No OpenUI Lang, no C1: the frontend would map {component, data} to these.
import { useMemo, useState } from "react";
// Deep imports, one per component: the package barrel ("@openuidev/react-ui")
// drags the whole chat surface (katex, refractor, zod, lang-core) into the
// bundle, about 5x the size (see the PR's size table).
import { BarChart, PieChart } from "@openuidev/react-ui/Charts";
import { Button } from "@openuidev/react-ui/Button";
import { Card } from "@openuidev/react-ui/Card";
import { CardHeader } from "@openuidev/react-ui/CardHeader";
import { Separator } from "@openuidev/react-ui/Separator";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@openuidev/react-ui/Table";
import { Tag, type TagVariant } from "@openuidev/react-ui/Tag";
import { ThemeProvider, createTheme } from "@openuidev/react-ui/ThemeProvider";
import "@openuidev/react-ui/layered/styles/index.css";
import { ArrowDown, ArrowUp, ArrowUpDown, Play, SlidersHorizontal } from "lucide-react";
import { estimate, relTime, sortTasks, spend, spendTotal, tasks, usd, type SortDir, type SortKey, type TaskStatus } from "../data";

// The app's tokens, by reference: one object serves both modes because the
// values are var()s that spike.css flips.
const appTokens = createTheme({
  background: "var(--color-bg)",
  foreground: "var(--color-card)",
  popoverBackground: "var(--color-card)",
  // OpenUI's "card" Card variant has no surface (it expects a chat bubble
  // around it); "sunk" does, so sunk carries the app's card colour.
  sunk: "var(--color-card)",
  sunkDeep: "var(--color-muted)",
  sunkLight: "color-mix(in srgb, var(--color-muted) 60%, transparent)",
  highlight: "var(--color-hover)",
  highlightSubtle: "color-mix(in srgb, var(--color-hover) 40%, transparent)",
  textNeutralPrimary: "var(--color-fg)",
  textNeutralSecondary: "var(--color-muted-fg)",
  textNeutralTertiary: "color-mix(in srgb, var(--color-muted-fg) 50%, transparent)",
  textBrand: "var(--color-accent)",
  textAccentPrimary: "#ffffff",
  interactiveAccentDefault: "var(--color-accent)",
  interactiveAccentHover: "var(--color-accent-soft)",
  interactiveAccentPressed: "var(--color-accent)",
  borderDefault: "var(--color-line)",
  borderInteractive: "var(--color-line-strong)",
  borderInteractiveEmphasis: "var(--color-line-strong)",
  fontBody: "var(--font-sans)",
  fontHeading: "var(--font-sans)",
  fontLabel: "var(--font-sans)",
  fontNumbers: "var(--font-sans)",
  fontCode: "var(--font-mono)",
  // Composite type tokens (font shorthands): the app's 12-13 px density.
  textBodySm: "400 12px/1.5 var(--font-sans)",
  textBodyDefault: "400 13px/1.5 var(--font-sans)",
  textHeadingSm: "600 14px/1.4 var(--font-sans)",
  textLabelSm: "500 11px/1.25 var(--font-sans)",
  textLabelDefault: "500 12px/1.25 var(--font-sans)",
});

// OpenUI treats a palette as a ramp and picks series colours around its middle
// (getDistributedColors): for 4 series out of 4 colours it takes indexes
// 1, 2, 3, 0. Rotate so series i gets --color-chart-(i+1).
const palette = ["var(--color-chart-4)", "var(--color-chart-1)", "var(--color-chart-2)", "var(--color-chart-3)"];

const statusVariant: Record<TaskStatus, TagVariant> = {
  "in-progress": "warning",
  done: "success",
  blocked: "danger",
  todo: "neutral",
  backlog: "neutral",
};

const columns: { key: SortKey; label: string; align?: "right" }[] = [
  { key: "id", label: "ID" },
  { key: "title", label: "Title" },
  { key: "status", label: "Status" },
  { key: "provider", label: "Provider / model" },
  { key: "cost", label: "Cost", align: "right" },
  { key: "updated", label: "Updated", align: "right" },
];

// With the app's tokens a card needs "sunk" to get a surface (see above).
let surface: "card" | "sunk" = "sunk";

function TasksTable() {
  const [sort, setSort] = useState<{ key: SortKey; dir: SortDir }>({ key: "updated", dir: "desc" });
  const rows = useMemo(() => sortTasks(tasks, sort.key, sort.dir), [sort]);
  return (
    <Card variant={surface} width="full">
      <CardHeader title="Tasks" subtitle={`${tasks.length} tasks · sorted by ${sort.key}`} />
      <Table>
        <TableHeader>
          <TableRow>
            {columns.map((c) => {
              const on = sort.key === c.key;
              const Icon = !on ? ArrowUpDown : sort.dir === "asc" ? ArrowUp : ArrowDown;
              return (
                <TableHead key={c.key} align={c.align} aria-sort={on ? (sort.dir === "asc" ? "ascending" : "descending") : "none"}>
                  <button
                    type="button"
                    className="inline-flex items-center gap-1"
                    onClick={() => setSort({ key: c.key, dir: on && sort.dir === "asc" ? "desc" : "asc" })}
                  >
                    {c.label}
                    <Icon size={12} aria-hidden />
                  </button>
                </TableHead>
              );
            })}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((t) => (
            <TableRow key={t.id}>
              <TableCell>{t.id}</TableCell>
              <TableCell>{t.title}</TableCell>
              <TableCell>
                <Tag size="sm" variant={statusVariant[t.status]} text={t.status} />
              </TableCell>
              <TableCell>
                {t.provider} · {t.model}
              </TableCell>
              <TableCell align="right">{t.cost ? usd(t.cost) : "—"}</TableCell>
              <TableCell align="right">{relTime(t.updated)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Card>
  );
}

function CostChart() {
  return (
    <Card variant={surface} width="full">
      <CardHeader title="Spend, last 14 days" subtitle={`${usd(spendTotal)} total`} />
      <BarChart
        data={spend}
        categoryKey="day"
        variant="stacked"
        customPalette={palette}
        height={260}
        condensed
        grid
      />
    </Card>
  );
}

function EstimateCard() {
  const e = estimate;
  return (
    <Card variant={surface} width="full">
      <CardHeader title="Next run" subtitle={`${e.tasks} tasks ready · ${e.parallel} in parallel`} />
      <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 16 }}>
        <div>
          <div style={{ fontSize: 12, opacity: 0.7 }}>Estimated cost</div>
          <div style={{ fontSize: 22, fontWeight: 600 }}>
            {usd(e.costLow)} – {usd(e.costHigh)}
          </div>
          <div style={{ fontSize: 12, opacity: 0.7, marginTop: 8 }}>Duration</div>
          <div style={{ fontSize: 22, fontWeight: 600 }}>
            {e.minutesLow}–{e.minutesHigh} min
          </div>
        </div>
        <PieChart
          data={e.byProvider}
          categoryKey="provider"
          dataKey="cost"
          variant="donut"
          format="number"
          customPalette={palette}
          legendVariant="default"
          height={180}
        />
      </div>
      <Separator />
      <div style={{ display: "flex", gap: 8, justifyContent: "flex-end" }}>
        <Button variant="secondary" size="small" iconLeft={<SlidersHorizontal size={14} />}>
          Adjust
        </Button>
        <Button variant="primary" size="small" iconLeft={<Play size={14} />}>
          Run
        </Button>
      </div>
    </Card>
  );
}

export function OpenUIColumn({ mode, mapTokens }: { mode: "light" | "dark"; mapTokens: boolean }) {
  surface = mapTokens ? "sunk" : "card";
  return (
    <ThemeProvider mode={mode} lightTheme={mapTokens ? appTokens : undefined} cssSelector=".spike-a">
      <div className="spike-a flex flex-col gap-4">
        <TasksTable />
        <CostChart />
        <EstimateCard />
      </div>
    </ThemeProvider>
  );
}
