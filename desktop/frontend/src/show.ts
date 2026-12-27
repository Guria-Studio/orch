import { fmt } from "./i18n";

// What `orch_show` puts in the chat (docs/arch/004-generative-ui.md C7): the
// Go side's show.Shown, resolved by `orch mcp` and handed over as a "show"
// chat event. Pure helpers: shape checks, the tool row to hide, the stamp.

export type Shown = { id: string; component: string; v: number; at: string; source: "orch" | "agent"; wait?: boolean; data: unknown };

export type TaskRow = { id: string; title: string; status: string; phase: number; deps: number };
export type TaskFilter = { status?: string[]; ids?: string[]; milestone?: string; ready?: boolean };
export type TasksData = { filter: TaskFilter; total: number; rows: TaskRow[] };
export type Choice = { id: string; label: string };
export type OptionsData = { question: string; choices: Choice[] };

// The Estimate component (orch estimate's figures, internal/estimate): cost in
// USD, durations in seconds; confidence is "none" | "low" | "medium" | "high".
export type Estimate = {
  tasks: string[];
  cost_usd: number;
  cost_by_backend: Record<string, number>;
  wall_s: number;
  critical_path_s: number;
  slots: number;
  past_attempts: number;
  attempts_per_task: number;
  confidence: string;
  backlog: string[];
};
export type EstimateData = { only?: string; max_tasks?: number; estimate: Estimate; running: boolean };
// The Spend component: UTC days From..To, inclusive, every day present.
export type SpendDay = { day: string; by_backend: Record<string, number> };
export type SpendData = { days: number; from: string; to: string; totals: Record<string, number>; daily: SpendDay[] };

// The agent's own Chart and Table (PRD FR-20, FR-21): every string as the
// agent wrote it, drawn as text; a value that is not a finite number is a gap.
export type ChartSeries = { name: string; values: (number | null)[] };
export type ChartData = { kind: "bar" | "line"; title: string; labels: string[]; series: ChartSeries[] };
export type TableData = { title: string; columns: string[]; rows: string[][] };

// How a waiting Options ended (internal/chat: Event.Outcome).
export type ShowDone = { outcome: string; choice?: string };

// The components this window draws, all in the lazy chunk (shell/show/bodies.tsx).
export const ASYNC_COMPONENTS: readonly string[] = ["tasks", "options", "estimate", "spend", "chart", "table", "permissions"];

// The payload version this window reads.
const VERSION = 1;

const isObject = (x: unknown): x is Record<string, unknown> => !!x && typeof x === "object" && !Array.isArray(x);
const str = (x: unknown): string => (typeof x === "string" ? x : "");
const num = (x: unknown): number => (typeof x === "number" && Number.isFinite(x) ? x : 0);

// raw as a Shown this window can draw, or null: an unknown component, a later
// payload version or a payload that is not an object is drawn as text
// (PRD FR-7).
export function readShown(raw: unknown): Shown | null {
  if (!isObject(raw)) return null;
  if (typeof raw.id !== "string" || typeof raw.component !== "string") return null;
  if (!ASYNC_COMPONENTS.includes(raw.component)) return null;
  if (raw.v !== VERSION) return null;
  if (!isObject(raw.data)) return null;
  return raw as unknown as Shown;
}

const strings = (x: unknown): string[] | undefined => (Array.isArray(x) ? x.filter((s): s is string => typeof s === "string") : undefined);

export function readTasks(data: unknown): TasksData {
  const d = isObject(data) ? data : {};
  const f = isObject(d.filter) ? d.filter : {};
  const filter: TaskFilter = {};
  const status = strings(f.status);
  const ids = strings(f.ids);
  if (status?.length) filter.status = status;
  if (ids?.length) filter.ids = ids;
  if (typeof f.milestone === "string" && f.milestone) filter.milestone = f.milestone;
  if (f.ready === true) filter.ready = true;
  const rows = (Array.isArray(d.rows) ? d.rows : [])
    .filter(isObject)
    .map((r) => ({ id: str(r.id), title: str(r.title), status: str(r.status), phase: num(r.phase), deps: num(r.deps) }))
    .filter((r) => r.id);
  return { filter, total: Math.max(num(d.total), rows.length), rows };
}

export function readOptions(data: unknown): OptionsData {
  const d = isObject(data) ? data : {};
  const choices = (Array.isArray(d.choices) ? d.choices : [])
    .filter(isObject)
    .filter((c) => typeof c.id === "string" && typeof c.label === "string")
    .map((c) => ({ id: c.id as string, label: c.label as string }));
  return { question: str(d.question), choices };
}

// A backend → USD map, finite numbers only.
function costs(x: unknown): Record<string, number> {
  const out: Record<string, number> = {};
  if (isObject(x)) for (const [k, v] of Object.entries(x)) if (typeof v === "number" && Number.isFinite(v)) out[k] = v;
  return out;
}

export function readEstimate(data: unknown): EstimateData {
  const d = isObject(data) ? data : {};
  const e = isObject(d.estimate) ? d.estimate : {};
  const out: EstimateData = {
    estimate: {
      tasks: strings(e.tasks) ?? [],
      cost_usd: num(e.cost_usd),
      cost_by_backend: costs(e.cost_by_backend),
      wall_s: num(e.wall_s),
      critical_path_s: num(e.critical_path_s),
      slots: num(e.slots),
      past_attempts: num(e.past_attempts),
      attempts_per_task: num(e.attempts_per_task),
      confidence: str(e.confidence) || "none",
      backlog: strings(e.backlog) ?? [],
    },
    running: d.running === true,
  };
  if (typeof d.only === "string" && d.only) out.only = d.only;
  if (num(d.max_tasks) > 0) out.max_tasks = num(d.max_tasks);
  return out;
}

export function readSpend(data: unknown): SpendData {
  const d = isObject(data) ? data : {};
  const daily = (Array.isArray(d.daily) ? d.daily : [])
    .filter(isObject)
    .map((x) => ({ day: str(x.day), by_backend: costs(x.by_backend) }))
    .filter((x) => x.day);
  return { days: num(d.days) || daily.length, from: str(d.from), to: str(d.to), totals: costs(d.totals), daily };
}

// The caps orch_show's schema holds (internal/show/catalog.go): the window
// trusts nothing and draws at most this much.
const MAX_SERIES = 8;
const MAX_POINTS = 366;
const MAX_COLUMNS = 12;
const MAX_ROWS = 200;

const list = (x: unknown): unknown[] => (Array.isArray(x) ? x : []);

export function readChart(data: unknown): ChartData {
  const d = isObject(data) ? data : {};
  const labels = list(d.labels).slice(0, MAX_POINTS).map(str);
  const series = list(d.series)
    .filter(isObject)
    .slice(0, MAX_SERIES)
    .map((s) => {
      const values = list(s.values);
      return { name: str(s.name), values: labels.map((_, i) => (typeof values[i] === "number" && Number.isFinite(values[i]) ? (values[i] as number) : null)) };
    });
  return { kind: d.kind === "line" ? "line" : "bar", title: str(d.title), labels, series };
}

export function readTable(data: unknown): TableData {
  const d = isObject(data) ? data : {};
  const columns = list(d.columns).slice(0, MAX_COLUMNS).map(str);
  const rows = list(d.rows)
    .filter(Array.isArray)
    .slice(0, MAX_ROWS)
    .map((r) => columns.map((_, i) => str((r as unknown[])[i])));
  return { title: str(d.title), columns, rows };
}

// The heading an agent gave its Chart or Table, "" for none (or any other
// component): text, shown as written.
export function agentTitle(shown: Shown): string {
  if (shown.component !== "chart" && shown.component !== "table") return "";
  return isObject(shown.data) ? str(shown.data.title) : "";
}

// D6: the tool call whose title names orch_show is hidden behind its
// component: mcp__orch__orch_show, orch.orch_show, orch_show.
const TOOL = /(^|[^a-z])orch_show([^a-z]|$)/i;
export function hidesTool(title: string): boolean {
  return TOOL.test(title);
}

// The "as of" stamp's time, in the language's format; "" when unreadable.
export function asOf(at: string): string {
  const ms = Date.parse(at);
  return Number.isFinite(ms) ? fmt.dateTime(ms) : "";
}

// The text a component falls back to (PRD FR-7): its payload, as written.
export function summary(raw: unknown): string {
  const data = isObject(raw) && "data" in raw ? raw.data : raw;
  try {
    return typeof data === "string" ? data : JSON.stringify(data, null, 2) ?? "";
  } catch {
    return "";
  }
}
