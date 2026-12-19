// What the footer says about spend (FR-10, D11): pure, so it is tested without
// a DOM. Only the pay-per-token CLIs (mode "api") count; a subscription CLI's
// cost is its quota, which the quota segment already shows.

import type { CLISpend } from "./models";
import { t } from "./i18n";
import { level, type Level } from "./statusBar";
import { budgetPct, formatBudget, formatUSD, normSpend, spendErrorText, spendState } from "./shell/usageSpend";

export type SpendSummary = {
  today: number;
  week: number;
  budget: number | null; // the weekly budgets set, summed; null when none
  level: Level; // the worst of each budgeted CLI's own level
  error: string | null; // why nothing could be read, when no CLI could be
  revealCli: string; // the first counted CLI: what activating the item reveals
};

const WORST: Record<Level, number> = { ok: 0, near: 1, at: 2 };

export function spendSummary(spend: CLISpend[]): SpendSummary | null {
  const seen = new Set<string>();
  const api = spend
    .map(normSpend)
    .filter((s) => s.mode === "api" && !seen.has(s.cli) && !!seen.add(s.cli));
  if (api.length === 0) return null;
  const readable = api.filter((s) => spendState(s) !== "error");
  const base = { revealCli: api[0].cli };
  if (readable.length === 0) return { ...base, today: 0, week: 0, budget: null, level: "ok", error: spendErrorText(api[0]) };
  let budget: number | null = null;
  let worst: Level = "ok";
  for (const s of readable) {
    const pct = budgetPct(s);
    if (pct === null) continue;
    budget = (budget ?? 0) + s.budget!.weekly;
    const l = level(pct);
    if (WORST[l] > WORST[worst]) worst = l;
  }
  return {
    ...base,
    today: readable.reduce((n, s) => n + s.today.cost, 0),
    week: readable.reduce((n, s) => n + s.week.cost, 0),
    budget,
    level: worst,
    error: null,
  };
}

// "$3.20 today · $18.40 wk", or "$18.40 / $50 wk" against a budget; "—" when
// nothing could be read.
export function spendLabel(summary: SpendSummary): string {
  if (summary.error !== null) return "—";
  const week = formatUSD(summary.week);
  if (summary.budget !== null) return t("statusbar.spend.week_budget", { week, budget: formatBudget(summary.budget) });
  return [t("statusbar.spend.today", { today: formatUSD(summary.today) }), t("statusbar.spend.week", { week })].join(" · ");
}
