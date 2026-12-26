import type { RunEvent } from "./runFeed";

// What an event of orch.db adds to a sum of what was spent. priced_usd,
// unpriced and unpriced_reviews are the server's, by the metrics' own rule. A
// verdict is the row that blocks a task beside an attempt's outcome, and an
// operator_stop that only asks says no "attempt": neither adds anything.

export type Spent = {
  cost: number;
  /** Attempts and reviews with no price. */
  unpriced: number;
  /** A row of an older version says no cost: the sum falls short. */
  incomplete: boolean;
};

const usd = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? v : undefined);

export function spentOf({ event_type: type, raw }: RunEvent): Spent | null {
  const x = raw?.extra ?? {};
  if (type === "verify_passed" || type === "verify_failed") {
    const rows = x.review_spend;
    if (!Array.isArray(rows)) return x.reviewer || x.findings ? { cost: 0, unpriced: 0, incomplete: true } : null;
    const priced = usd(x.priced_usd);
    const unpriced = usd(x.unpriced_reviews) ?? 0;
    return { cost: priced ?? 0, unpriced, incomplete: rows.length > 0 && priced === undefined && unpriced === 0 };
  }
  if (type === "operator_stop" ? x.stopped !== "attempt" : type !== "success" && type !== "fail" && type !== "timeout") return null;
  if (x.verdict === true) return null;
  if (x.unpriced === true) return { cost: 0, unpriced: 1, incomplete: false };
  const served = usd(x.priced_usd);
  // With no price from the server, an older row's bill counts, when it has one.
  const cost = served ?? usd(x.cost_usd) ?? 0;
  return { cost, unpriced: 0, incomplete: served === undefined && !(cost > 0) };
}
