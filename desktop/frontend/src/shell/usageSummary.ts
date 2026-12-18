// The folded usage panel's model: pure, so it is tested without a DOM. With
// eight backends one ring per CLI overflowed the sidebar (#842 let them wrap,
// which left a ring alone on a second row). Folded, the panel now shows one
// ring, the CLI closest to its limit, with "+N" for the others; its popover and
// the unfolded panel list every CLI in the same order: fullest first, and the
// ones with no number to compare (no data, no quota, 0%) last and dimmed.

import { fmt, t } from "../i18n";
import type { Card } from "./Usage";
import { budgetPct, spendState, type SpendState } from "./usageSpend";

// What a CLI's card says, reduced to one number to sort by.
// quota: its fullest window (0 to 100) and when that one resets (0 unknown).
// spend: a pay-per-token CLI; pct is its week against its budget, null without one.
// none: no number at all.
export type Reading = { kind: "quota"; pct: number; resetsAt: number } | { kind: "spend"; pct: number | null; state: SpendState } | { kind: "none" };

export function reading(c: Card, now: number): Reading {
  if (c.spend) return { kind: "spend", pct: budgetPct(c.spend), state: spendState(c.spend) };
  const live = c.windows.map((w) => (w.resets_at && w.resets_at * 1000 < now ? { ...w, utilization: 0 } : w));
  const top = live.reduce<(typeof live)[number] | null>((a, w) => (!a || w.utilization > a.utilization ? w : a), null);
  return top ? { kind: "quota", pct: Math.round(top.utilization * 100), resetsAt: top.resets_at } : { kind: "none" };
}

// The number a reading sorts by; null when it has none worth comparing.
export const pctOf = (r: Reading): number | null => (r.kind === "none" || r.pct === null || r.pct <= 0 ? null : r.pct);

export type Ranked = { card: Card; reading: Reading; pct: number | null; dim: boolean };

// Fullest first; equal ones, and the dimmed ones at the end, keep their order.
export function ranked(cards: Card[], now: number): Ranked[] {
  return cards
    .map((card, i) => {
      const r = reading(card, now);
      const pct = pctOf(r);
      return { i, row: { card, reading: r, pct, dim: pct === null } };
    })
    .sort((a, b) => (b.row.pct ?? -1) - (a.row.pct ?? -1) || a.i - b.i)
    .map((x) => x.row);
}

export type Summary = { top: Ranked; others: number };

// The CLI the folded ring shows and how many it stands for; null with none.
export function summary(cards: Card[], now: number): Summary | null {
  const rows = ranked(cards, now);
  return rows.length ? { top: rows[0], others: rows.length - 1 } : null;
}

// The summary ring's accessible name and tooltip:
// "Usage: Codex at 82%, 7 other providers" ("Pi at 40% of its budget" for a
// pay-per-token CLI); with no number anywhere,
// "Usage: no provider reports a limit, 8 providers".
export function summaryLabel(s: Summary): string {
  const head = t("usage.title");
  if (s.top.pct === null) return `${head}: ${t("usage.summary.none", { count: s.others + 1 })}`;
  const vars = { name: s.top.card.name, pct: fmt.percent(s.top.pct / 100) };
  // A spend CLI's percent is of the budget it was given, not of a plan.
  const top = s.top.reading.kind === "spend" ? t("usage.summary.top_budget", vars) : t("usage.summary.top", vars);
  return s.others ? `${head}: ${top}, ${t("usage.summary.others", { count: s.others })}` : `${head}: ${top}`;
}
