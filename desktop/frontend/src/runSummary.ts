import { spentOf } from "./eventCost";
import type { RunEvent } from "./runFeed";

// The run panel's header: where the run stands, from the project's
// in-process dashboard API — /api/now (the latest run, the task counts, the
// tasks held for a provider's budget), /api/estimate (what is left to
// dispatch: its cost and wall time, `orch estimate`'s numbers) — and, for an
// older server with no run.spent_usd, the run's events that cost something.
// Pure.

/** The parts of /api/now (internal/dashboard/nowroutes.go) the header reads. */
export type RunNow = {
  run: {
    run_id: string;
    started_at: string;
    status?: string;
    /** How it ended: finished, stopped, stuck, failed or died; absent while live or unknown. */
    end_reason?: string;
    end_detail?: string;
    /** `orch run --small` and --stop-after; absent for a plain run and from an older orch. */
    only_small?: boolean;
    stop_after_s?: number;
    /** What it cost so far, failed attempts too; absent from an older server. */
    spent_usd?: number;
  } | null;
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
  /** What this run spent; from an older server, what its events say. */
  spentUSD: number;
  /** When summed from the events: attempts and reviews with no price. */
  unpriced: number;
  /** When summed from the events: some row says no cost. */
  incomplete: boolean;
  /** Spent plus what the estimate says is left; undefined without an estimate. */
  estimateUSD?: number;
  /** The estimate's wall time for what is left, while the run goes and something is left. */
  remainingS?: number;
  waitingBudget: number;
};

const cents = (n: number) => Math.round(n * 100) / 100;

export function summarize(now: RunNow | null, estimate: RunEstimate | null, events: readonly RunEvent[], running: boolean): RunSummary {
  let spent = 0;
  let unpriced = 0;
  let incomplete = false;
  const served = now?.run?.spent_usd;
  if (typeof served === "number" && Number.isFinite(served)) spent = served;
  else
    for (const e of events) {
      const x = spentOf(e);
      if (!x) continue;
      spent += x.cost;
      unpriced += x.unpriced;
      incomplete ||= x.incomplete;
    }
  const left = estimate && estimate.tasks.length > 0;
  return {
    runId: now?.run?.run_id || undefined,
    startedAt: now?.run?.started_at || undefined,
    done: now?.summary?.done ?? 0,
    total: now?.summary?.total ?? 0,
    spentUSD: cents(spent),
    unpriced,
    incomplete,
    estimateUSD: estimate ? cents(spent + (estimate.cost_usd || 0)) : undefined,
    remainingS: running && left && estimate.wall_s > 0 ? estimate.wall_s : undefined,
    waitingBudget: now?.waiting_for_budget?.length ?? 0,
  };
}
