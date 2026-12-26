import { describe, expect, it } from "vitest";
import type { RunEvent } from "./runFeed";
import { summarize, type RunEstimate, type RunNow } from "./runSummary";

const now: RunNow = {
  run: { run_id: "r-2", started_at: "2026-12-22T15:40:00Z", status: "live" },
  summary: { total: 12, done: 5 },
  waiting_for_budget: [{ task_id: "A" }, { task_id: "B" }],
};
const estimate: RunEstimate = { tasks: ["C", "D", "E"], cost_usd: 3.25, wall_s: 420 };
const ok = (cost: number): RunEvent => ({ ts: "2026-12-22T15:45:00Z", task_id: "X", event_type: "success", backend: "claude", raw: { run_id: "r-2", extra: { cost_usd: cost } } });

describe("summarize: the run panel's header", () => {
  it("adds up progress, what this run spent, what is left and who waits for budget", () => {
    expect(summarize(now, estimate, [ok(0.5), ok(0.7), { ...ok(9), event_type: "dispatch" }], true)).toEqual({
      runId: "r-2",
      startedAt: "2026-12-22T15:40:00Z",
      done: 5,
      total: 12,
      spentUSD: 1.2,
      estimateUSD: 4.45,
      remainingS: 420,
      waitingBudget: 2,
      unpriced: 0,
      incomplete: false,
    });
  });

  it("has no time left once the run is not going, nor with nothing left to run", () => {
    expect(summarize(now, estimate, [], false).remainingS).toBeUndefined();
    expect(summarize(now, { ...estimate, tasks: [] }, [], true).remainingS).toBeUndefined();
  });

  it("without an estimate gives what it knows", () => {
    expect(summarize(now, null, [ok(0.25)], true)).toMatchObject({ spentUSD: 0.25, estimateUSD: undefined, remainingS: undefined });
  });

  it("adds every attempt that ended and its reviews, and says what it could not", () => {
    const row = (event_type: string, extra: Record<string, unknown>) => ({ ...ok(0), event_type, raw: { extra } });
    const events = [
      row("fail", { priced_usd: 0.5 }),
      row("fail", { verdict: true }),
      row("timeout", { unpriced: true }),
      row("verify_passed", { review_spend: [{}], priced_usd: 0.25 }),
    ];
    expect(summarize(now, null, events, true)).toMatchObject({ spentUSD: 0.75, unpriced: 1, incomplete: false });
    expect(summarize(now, null, [...events, row("fail", {})], true).incomplete).toBe(true);
    // The server's figure is from the spend rows: nothing to add about it.
    const run = { ...now, run: { ...now.run!, spent_usd: 2 } };
    expect(summarize(run, null, [...events, row("fail", {})], true)).toMatchObject({ spentUSD: 2, unpriced: 0, incomplete: false });
  });

  it("takes the server's figure, which counts a failed attempt", () => {
    const run = { ...now, run: { ...now.run!, spent_usd: 2.5 } };
    const events = [ok(0.5), { ...ok(0), event_type: "fail" }];
    expect(summarize(run, estimate, events, true)).toMatchObject({ spentUSD: 2.5, estimateUSD: 5.75 });
    expect(summarize(now, estimate, events, true)).toMatchObject({ spentUSD: 0.5, estimateUSD: 3.75 });
  });

  it("is empty until /api/now answers", () => {
    expect(summarize(null, null, [], false)).toEqual({ done: 0, total: 0, spentUSD: 0, unpriced: 0, incomplete: false, waitingBudget: 0 });
  });
});
