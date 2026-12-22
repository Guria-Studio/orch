import type { RunEvent } from "./runFeed";

// The run panel's header: where the run stands, from the project's
// in-process dashboard API — /api/now (the latest run, the task counts, the
// tasks held for a provider's budget), /api/estimate (what is left to
// dispatch: its cost and wall time, `orch estimate`'s numbers) — and the
// run's own events (what its finished attempts cost). Pure.

/** The parts of /api/now (internal/dashboard/nowroutes.go) the header reads. */
export type RunNow = {
  run: { run_id: string; started_at: string; status?: string } | null;
  summary?: { total: number; done: number };
  waiting_for_budget?: unknown[] | null;
};
/** The parts of /api/estimate (internal/estimate.Estimate) the header reads. */
export type RunEstimate = { tasks: string[]; cost_usd: number; wall_s: number };

export type RunSummary = {
  runId?: string;
  startedAt?: string;
  done: number;
  total: number;
  /** What this run's finished attempts reported costing. */
  spentUSD: number;
  /** Spent plus what the estimate says is left; undefined without an estimate. */
  estimateUSD?: number;
  /** The estimate's wall time for what is left, while the run goes and something is left. */
  remainingS?: number;
  waitingBudget: number;
};

const cents = (n: number) => Math.round(n * 100) / 100;

export function summarize(now: RunNow | null, estimate: RunEstimate | null, events: readonly RunEvent[], running: boolean): RunSummary {
  let spent = 0;
  for (const e of events) {
    const c = e.event_type === "success" ? e.raw?.extra?.cost_usd : undefined;
    if (typeof c === "number" && Number.isFinite(c)) spent += c;
  }
  const left = estimate && estimate.tasks.length > 0;
  return {
    runId: now?.run?.run_id || undefined,
    startedAt: now?.run?.started_at || undefined,
    done: now?.summary?.done ?? 0,
    total: now?.summary?.total ?? 0,
    spentUSD: cents(spent),
    estimateUSD: estimate ? cents(spent + (estimate.cost_usd || 0)) : undefined,
    remainingS: running && left && estimate.wall_s > 0 ? estimate.wall_s : undefined,
    waitingBudget: now?.waiting_for_budget?.length ?? 0,
  };
}
