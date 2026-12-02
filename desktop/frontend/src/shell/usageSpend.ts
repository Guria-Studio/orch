// The usage panel's spend model for the pay-per-token CLIs (pi, opencode):
// pure, so it is tested without a DOM. Where the numbers come from is in
// desktop/usage_spend.go (UsageSpend); this file only reads and labels them.
// A spend CLI is one ring: the week's spend against its weekly budget, colored
// like a quota ring, with a "$" in it so it never reads as a quota.

import type { CLISpend, SpendBudget, SpendTotals } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { arc, ringColor } from "./usageRings";

// CLISpend with the arrays the bindings type as nullable made plain.
export type Spend = Omit<CLISpend, "sharesQuotaWith" | "unpricedModels"> & { sharesQuotaWith: string[]; unpricedModels: string[] };

// budget: a ring against the weekly budget. spend: API spend, no budget (an
// empty ring with "$"). shared: only a subscription login another CLI's card
// shows (no spend ring). error: nothing could be read. nodata: no login, no usage.
export type SpendState = "budget" | "spend" | "shared" | "error" | "nodata";

export type SpendRing = {
  state: SpendState;
  size: number;
  mid: number;
  ring: { r: number; stroke: number; pct: number; color: string; dash: string; filled: boolean } | null;
  placeholder: { r: number; stroke: number; dot: number } | null;
  mark: string;
  markColor: string;
};

const NAMES: Record<string, string> = { claude: "Claude", codex: "Codex", pi: "Pi", opencode: "OpenCode" };
export const cliName = (id: string) => NAMES[id] ?? id.charAt(0).toUpperCase() + id.slice(1);

const empty = (t: SpendTotals | null | undefined): SpendTotals => t ?? { cost: 0, tokensIn: 0, tokensOut: 0, tokensCache: 0, currency: "USD" };

export function normSpend(s: CLISpend): Spend {
  return { ...s, today: empty(s.today), week: empty(s.week), sharesQuotaWith: s.sharesQuotaWith ?? [], unpricedModels: s.unpricedModels ?? [] };
}

const cents = (n: number) => n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

// "$8.40"; "<$0.01" for a tiny non-zero amount; "$0.00" for nothing.
export function formatUSD(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "$0.00";
  if (n < 0.01) return "<$0.01";
  return `$${cents(n)}`;
}

// A budget is typed by a person: "$20", or "$12.50" when it has cents.
export const formatBudget = (n: number): string => (Number.isInteger(n) ? `$${n.toLocaleString("en-US")}` : formatUSD(n));

const oneDecimal = (v: number) => String(Math.round(v * 10) / 10);

// 950, 12.3k, 80k, 1.2M.
export function compactTokens(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0";
  if (n < 1000) return String(Math.round(n));
  const k = Math.round(n / 100) / 10;
  if (k < 1000) return `${oneDecimal(k)}k`;
  return `${oneDecimal(n / 1e6)}M`;
}

const tokens = (t: SpendTotals) => t.tokensIn + t.tokensOut + t.tokensCache;

export function tokenLine(t: SpendTotals): string {
  if (tokens(t) === 0) return "no tokens";
  const parts = [`${compactTokens(t.tokensIn)} in`, `${compactTokens(t.tokensOut)} out`];
  if (t.tokensCache > 0) parts.push(`${compactTokens(t.tokensCache)} cache`);
  return parts.join(" · ");
}

// The cost, or "—" when tokens were used and none could be priced.
export const costText = (t: SpendTotals, costKnown: boolean): string => (t.cost === 0 && !costKnown && tokens(t) > 0 ? "—" : formatUSD(t.cost));

export function quotaNames(ids: string[]): string {
  const names = ids.map(cliName);
  return names.length <= 1 ? (names[0] ?? "") : `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

// The CLIs whose subscription this one's logins use: "Uses your Claude
// subscription" when that is its only login, "Also uses …" next to an API key.
export function sharesNote(s: Spend): { text: string; ids: string[] } | null {
  const ids = s.sharesQuotaWith;
  if (!ids.length) return null;
  const plan = `${quotaNames(ids)} subscription${ids.length > 1 ? "s" : ""}`;
  return { text: s.mode === "api" ? `Also uses your ${plan}` : `Uses your ${plan}`, ids };
}

const hasUsage = (s: Spend) => tokens(s.week) > 0 || s.week.cost > 0 || tokens(s.today) > 0 || s.today.cost > 0;

export function spendState(s: Spend): SpendState {
  if (s.error && !hasUsage(s)) return "error";
  const money = s.budget && s.budget.weekly > 0 ? "budget" : "spend";
  if (s.mode === "api") return money;
  if (s.sharesQuotaWith.length) return "shared";
  return hasUsage(s) ? money : "nodata";
}

// The week's spend as a percent of the budget; null without one.
export function budgetPct(s: Spend): number | null {
  return s.budget && s.budget.weekly > 0 ? Math.round((s.week.cost / s.budget.weekly) * 100) : null;
}

const half = (n: number) => Math.round(n * 2) / 2;
const RED = "#ef4444";

// The same geometry as a single quota ring (usageRings.concentric's outer slot).
export function spendRing(s: Spend, size: number): SpendRing {
  const stroke = half(size * 0.11);
  const mid = size / 2;
  const r = mid - stroke / 2;
  const state = spendState(s);
  const base = { state, size, mid, ring: null, placeholder: null, mark: "", markColor: "" };
  switch (state) {
    case "budget": {
      const pct = budgetPct(s) ?? 0;
      return { ...base, ring: { r, stroke, pct, color: ringColor(pct), dash: arc(pct, r), filled: pct > 0 }, mark: "$" };
    }
    case "spend":
      return { ...base, ring: { r, stroke, pct: 0, color: "", dash: arc(0, r), filled: false }, mark: "$" };
    case "shared":
      return { ...base, placeholder: { r, stroke, dot: 0 }, mark: "↗" };
    case "error":
      return { ...base, placeholder: { r, stroke, dot: 0 }, mark: "!", markColor: RED };
    default:
      return { ...base, placeholder: { r, stroke, dot: half(size * 0.07) } };
  }
}

const MODE: Record<string, string> = { api: "API key", subscription: "subscription" };

// The tooltip / accessible name: "Pi · today $1.20 · week $8.40 (of $20
// budget) · API key", its flags, then the tokens on their own lines.
export function spendTitle(name: string, s: Spend): string {
  const state = spendState(s);
  if (state === "error") return `${name} · couldn't read usage: ${s.error}`;
  if (state === "nodata") return `${name} · connected, no usage this week`;
  const lines = (pairs: [string, SpendTotals][]) => pairs.filter(([, t]) => tokens(t) > 0).map(([w, t]) => `tokens ${w}: ${tokenLine(t)}`);
  const tokenLines = lines([
    ["today", s.today],
    ["week", s.week],
  ]);
  const note = sharesNote(s);
  const lowerFirst = (t: string) => t.charAt(0).toLowerCase() + t.slice(1);
  if (state === "shared") return [`${name} · ${lowerFirst(note!.text)}`, ...tokenLines].join("\n");
  const head = [
    name,
    `today ${costText(s.today, s.costKnown)}`,
    `week ${costText(s.week, s.costKnown)}${s.budget && s.budget.weekly > 0 ? ` (of ${formatBudget(s.budget.weekly)} budget)` : ""}`,
    MODE[s.mode] ?? "",
    note ? lowerFirst(note.text) : "",
    s.estimated ? "estimated" : "",
    s.unpricedModels.length ? `some models unpriced: ${s.unpricedModels.join(", ")}` : "",
    s.partial ? "partial data" : "",
    s.error ? `couldn't read all usage: ${s.error}` : "",
  ].filter(Boolean);
  return [head.join(" · "), ...tokenLines].join("\n");
}

// The spend of each CLI on its card, so a CLI appears once and the order stays
// as the quota cards have it; a spend CLI without a card (its quota read
// failed) gets one from make, at the end. Only the first spend per CLI counts.
export function mergeSpend<C extends { id: string; spend?: Spend }>(cards: C[], spend: CLISpend[], make: (s: Spend) => C): C[] {
  const byId = new Map<string, Spend>();
  for (const s of spend) if (!byId.has(s.cli)) byId.set(s.cli, normSpend(s));
  const out = cards.map((c) => (byId.has(c.id) ? { ...c, spend: byId.get(c.id) } : c));
  const have = new Set(cards.map((c) => c.id));
  for (const [id, s] of byId) if (!have.has(id)) out.push({ ...make(s), spend: s });
  return out;
}

const MAX_BUDGET = 1_000_000;

// A typed weekly budget: empty or 0 is none; up to two decimals, 0 to 1,000,000.
export function parseBudget(input: string): { ok: true; value: number } | { ok: false; error: string } {
  const v = input.trim().replace(/^\$/, "").trim();
  if (v === "") return { ok: true, value: 0 };
  if (v.startsWith("-")) return { ok: false, error: "Must be 0 or more." };
  if (!/^(\d+(\.\d*)?|\.\d+)$/.test(v)) return { ok: false, error: "Enter an amount in USD, like 20 or 12.50." };
  if ((v.split(".")[1] ?? "").length > 2) return { ok: false, error: "At most two decimals." };
  const value = Number(v);
  if (value > MAX_BUDGET) return { ok: false, error: "At most $1,000,000." };
  return { ok: true, value };
}

export const budgetInputValue = (b: SpendBudget | null | undefined): string => (!b || !(b.weekly > 0) ? "" : Number.isInteger(b.weekly) ? String(b.weekly) : b.weekly.toFixed(2));
