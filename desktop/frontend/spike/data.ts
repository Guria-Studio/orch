// Static, made-up data shaped like what an orch project would hand to
// `orch_show` (spike only: nothing here is read from a real project).

export type TaskStatus = "in-progress" | "done" | "blocked" | "todo" | "backlog";

export interface TaskRow {
  id: string;
  title: string;
  status: TaskStatus;
  provider: string;
  model: string;
  cost: number; // USD
  updated: string; // ISO
}

export const tasks: TaskRow[] = [
  { id: "G9.1", title: "orch_show MCP tool: schema + Go validation", status: "done", provider: "claude", model: "opus-4.7", cost: 4.82, updated: "2026-12-17T09:12:00Z" },
  { id: "G9.2", title: "Desktop renderer for {component, data}", status: "in-progress", provider: "claude", model: "sonnet-4.6", cost: 1.97, updated: "2026-12-17T10:41:00Z" },
  { id: "G9.3", title: "Tasks table component", status: "in-progress", provider: "codex", model: "gpt-5.2-codex", cost: 2.31, updated: "2026-12-17T10:05:00Z" },
  { id: "G9.4", title: "Cost chart component", status: "todo", provider: "gemini", model: "gemini-3-pro", cost: 0, updated: "2026-12-16T18:20:00Z" },
  { id: "G9.5", title: "Estimate card with Run / Adjust", status: "blocked", provider: "claude", model: "sonnet-4.6", cost: 0, updated: "2026-12-16T18:20:00Z" },
  { id: "F4.1", title: "Worktree cleanup on task cancel", status: "done", provider: "opencode", model: "kimi-k2.5", cost: 0.64, updated: "2026-12-15T14:02:00Z" },
  { id: "F4.2", title: "Retry budget per provider", status: "blocked", provider: "codex", model: "gpt-5.2-codex", cost: 3.08, updated: "2026-12-16T22:47:00Z" },
  { id: "F4.3", title: "SSE reconnect after laptop sleep", status: "done", provider: "claude", model: "sonnet-4.6", cost: 1.12, updated: "2026-12-14T11:30:00Z" },
  { id: "F4.4", title: "Doctor check for stale lockfiles", status: "done", provider: "gemini", model: "gemini-3-flash", cost: 0.18, updated: "2026-12-13T16:55:00Z" },
  { id: "F5.1", title: "Pricing table for new models", status: "in-progress", provider: "opencode", model: "glm-4.7", cost: 0.41, updated: "2026-12-17T10:58:00Z" },
  { id: "F5.2", title: "Explain: show the blocking dependency", status: "in-progress", provider: "gemini", model: "gemini-3-pro", cost: 1.46, updated: "2026-12-17T08:33:00Z" },
  { id: "F5.3", title: "Atomize: keep spec anchors stable", status: "backlog", provider: "codex", model: "gpt-5.2-codex", cost: 0, updated: "2026-12-12T09:00:00Z" },
];

export const providers = ["claude", "codex", "gemini", "opencode"] as const;
export type Provider = (typeof providers)[number];

// Spend per provider per day, last 14 days (USD).
export type SpendRow = {
  day: string; // "Dec 04"
  claude: number;
  codex: number;
  gemini: number;
  opencode: number;
}

function seeded(i: number, k: number) {
  const x = Math.sin(i * 12.9898 + k * 78.233) * 43758.5453;
  return x - Math.floor(x);
}

export const spend: SpendRow[] = Array.from({ length: 14 }, (_, i) => {
  const d = new Date(Date.UTC(2026, 11, 4 + i));
  const day = d.toLocaleDateString("en-US", { month: "short", day: "2-digit", timeZone: "UTC" });
  const weekend = d.getUTCDay() === 0 || d.getUTCDay() === 6 ? 0.35 : 1;
  const r = (k: number, base: number, amp: number) => Math.round((base + seeded(i, k) * amp) * weekend * 100) / 100;
  return { day, claude: r(1, 3.2, 4.5), codex: r(2, 1.4, 2.6), gemini: r(3, 0.6, 1.6), opencode: r(4, 0.2, 0.9) };
});

export const spendTotal = spend.reduce((s, r) => s + r.claude + r.codex + r.gemini + r.opencode, 0);

export interface Estimate {
  tasks: number;
  costLow: number;
  costHigh: number;
  minutesLow: number;
  minutesHigh: number;
  parallel: number;
  byProvider: { provider: Provider; tasks: number; cost: number }[];
}

export const estimate: Estimate = {
  tasks: 7,
  costLow: 6.4,
  costHigh: 11.9,
  minutesLow: 38,
  minutesHigh: 65,
  parallel: 3,
  byProvider: [
    { provider: "claude", tasks: 3, cost: 5.1 },
    { provider: "codex", tasks: 2, cost: 2.7 },
    { provider: "gemini", tasks: 1, cost: 0.9 },
    { provider: "opencode", tasks: 1, cost: 0.4 },
  ],
};

export const usd = (n: number) => n.toLocaleString("en-US", { style: "currency", currency: "USD", minimumFractionDigits: 2 });

export function relTime(iso: string, now = Date.parse("2026-12-17T11:00:00Z")) {
  const m = Math.round((now - Date.parse(iso)) / 60000);
  if (m < 60) return `${m}m ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h}h ago`;
  return `${Math.round(h / 24)}d ago`;
}

export type SortDir = "asc" | "desc";
export type SortKey = keyof TaskRow;

const statusOrder: Record<TaskStatus, number> = { "in-progress": 0, blocked: 1, todo: 2, backlog: 3, done: 4 };

export function sortTasks(rows: TaskRow[], key: SortKey, dir: SortDir): TaskRow[] {
  const out = [...rows].sort((a, b) => {
    const va = key === "status" ? statusOrder[a.status] : a[key];
    const vb = key === "status" ? statusOrder[b.status] : b[key];
    return va < vb ? -1 : va > vb ? 1 : 0;
  });
  return dir === "asc" ? out : out.reverse();
}
