// The usage panel's spend model for the pay-per-token CLIs (pi, opencode):
// pure, so it is tested without a DOM. Where the numbers come from is in
// desktop/usage_spend.go (UsageSpend); this file only reads and labels them.
// A spend CLI is one ring: the week's spend against its weekly budget, colored
// like a quota ring, with a "$" in it so it never reads as a quota.

import type { CLISpend, SpendBudget, SpendTotals } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { codedText } from "../coded";
import { fmt, getLocale, t } from "../i18n";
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

const empty = (tt: SpendTotals | null | undefined): SpendTotals => tt ?? { cost: 0, tokensIn: 0, tokensOut: 0, tokensCache: 0, currency: "USD" };

export function normSpend(s: CLISpend): Spend {
  return { ...s, today: empty(s.today), week: empty(s.week), sharesQuotaWith: s.sharesQuotaWith ?? [], unpricedModels: s.unpricedModels ?? [] };
}

// "$8.40" / "8,40 US$" / "US$ 8,40"; below a cent, "<" the cent; nothing, zero.
export function formatUSD(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return fmt.usd(0);
  if (n < 0.01) return `<${fmt.usd(0.01)}`;
  return fmt.usd(n);
}

// Whole dollars, for a budget without cents: "$20" / "20 US$" / "US$ 20".
const wholeUSD = new Map<string, Intl.NumberFormat>();
function formatWholeUSD(n: number): string {
  const locale = getLocale();
  let f = wholeUSD.get(locale);
  if (!f) wholeUSD.set(locale, (f = new Intl.NumberFormat(locale, { style: "currency", currency: "USD", minimumFractionDigits: 0, maximumFractionDigits: 0 })));
  return f.format(n);
}

// A budget is typed by a person: "$20", or "$12.50" when it has cents.
export const formatBudget = (n: number): string => (Number.isInteger(n) ? formatWholeUSD(n) : formatUSD(n));

// 950, 12.3k, 80k, 1.2M (the decimal mark is the locale's: es "12,3k").
export function compactTokens(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0";
  if (n < 1000) return String(Math.round(n));
  const k = Math.round(n / 100) / 10;
  if (k < 1000) return `${fmt.number(k, 1)}k`;
  return `${fmt.number(Math.round((n / 1e6) * 10) / 10, 1)}M`;
}

const tokens = (tt: SpendTotals) => tt.tokensIn + tt.tokensOut + tt.tokensCache;

export function tokenLine(tt: SpendTotals): string {
  if (tokens(tt) === 0) return t("usage.spend.no_tokens");
  const parts = [t("usage.spend.tokens_in", { n: compactTokens(tt.tokensIn) }), t("usage.spend.tokens_out", { n: compactTokens(tt.tokensOut) })];
  if (tt.tokensCache > 0) parts.push(t("usage.spend.tokens_cache", { n: compactTokens(tt.tokensCache) }));
  return parts.join(" · ");
}

// The cost, or "—" when tokens were used and none could be priced.
export const costText = (tt: SpendTotals, costKnown: boolean): string => (tt.cost === 0 && !costKnown && tokens(tt) > 0 ? "—" : formatUSD(tt.cost));

// "Claude", "Claude and Codex" (es "Claude y Codex", pt "Claude e Codex").
export const quotaNames = (ids: string[]): string => fmt.list(ids.map(cliName));

// The CLIs whose subscription this one's logins use: "Uses your Claude
// subscription" when that is its only login, "Also uses …" next to an API key.
export function sharesNote(s: Spend): { text: string; ids: string[] } | null {
  const ids = s.sharesQuotaWith;
  if (!ids.length) return null;
  const vars = { names: quotaNames(ids), count: ids.length };
  return { text: s.mode === "api" ? t("usage.spend.also_uses", vars) : t("usage.spend.uses", vars), ids };
}

// What could not be read, by its code (desktop/usage_spend.go), else as sent.
export const spendErrorText = (s: Pick<Spend, "error" | "errorCode">): string => codedText(s.errorCode, null, s.error);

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

const modeText = (mode: string) => (mode === "api" ? t("usage.mode.api") : mode === "subscription" ? t("usage.mode.subscription") : "");

// The tooltip / accessible name: "Pi · today $1.20 · week $8.40 (of $20
// budget) · API key", its flags, then the tokens on their own lines.
export function spendTitle(name: string, s: Spend): string {
  const state = spendState(s);
  const error = spendErrorText(s);
  if (state === "error") return `${name} · ${t("usage.spend.title_unreadable", { error })}`;
  if (state === "nodata") return `${name} · ${t("usage.spend.title_no_usage")}`;
  const tokenLines = (
    [
      ["usage.spend.title_tokens_today", s.today],
      ["usage.spend.title_tokens_week", s.week],
    ] as const
  )
    .filter(([, tt]) => tokens(tt) > 0)
    .map(([key, tt]) => t(key, { tokens: tokenLine(tt) }));
  const note = sharesNote(s);
  const lowerFirst = (text: string) => text.charAt(0).toLowerCase() + text.slice(1);
  if (state === "shared") return [`${name} · ${lowerFirst(note!.text)}`, ...tokenLines].join("\n");
  const week = costText(s.week, s.costKnown);
  const head = [
    name,
    t("usage.spend.title_today", { cost: costText(s.today, s.costKnown) }),
    s.budget && s.budget.weekly > 0 ? t("usage.spend.title_week_budget", { cost: week, budget: formatBudget(s.budget.weekly) }) : t("usage.spend.title_week", { cost: week }),
    modeText(s.mode),
    note ? lowerFirst(note.text) : "",
    s.estimated ? t("usage.spend.title_estimated") : "",
    s.unpricedModels.length ? t("usage.spend.title_unpriced", { models: s.unpricedModels.join(", ") }) : "",
    s.partial ? t("usage.spend.title_partial") : "",
    s.error ? t("usage.spend.title_unreadable_some", { error }) : "",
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
  if (v.startsWith("-")) return { ok: false, error: t("usage.budget.negative") };
  if (!/^(\d+(\.\d*)?|\.\d+)$/.test(v)) return { ok: false, error: t("usage.budget.format") };
  if ((v.split(".")[1] ?? "").length > 2) return { ok: false, error: t("usage.budget.decimals") };
  const value = Number(v);
  if (value > MAX_BUDGET) return { ok: false, error: t("usage.budget.max", { max: formatBudget(MAX_BUDGET) }) };
  return { ok: true, value };
}

export const budgetInputValue = (b: SpendBudget | null | undefined): string => (!b || !(b.weekly > 0) ? "" : Number.isInteger(b.weekly) ? String(b.weekly) : b.weekly.toFixed(2));
