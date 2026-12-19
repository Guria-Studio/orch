import { describe, expect, it } from "vitest";
import type { CLISpend, SpendTotals } from "./models";
import { spendLabel, spendSummary } from "./statusBarSpend";

const tot = (cost: number): SpendTotals => ({ cost, tokensIn: 0, tokensOut: 0, tokensCache: 0, currency: "USD" });
const cli = (over: Partial<CLISpend> = {}): CLISpend => ({
  cli: "pi",
  mode: "api",
  sharesQuotaWith: [],
  today: tot(0),
  week: tot(0),
  todayFrom: "",
  weekFrom: "",
  costKnown: true,
  estimated: false,
  unpricedModels: [],
  lastAt: "",
  budget: null,
  partial: false,
  error: "",
  ...over,
});
const budget = (weekly: number) => ({ weekly, currency: "USD" });

describe("spendSummary", () => {
  it("is null without an api CLI", () => {
    expect(spendSummary([])).toBeNull();
    expect(spendSummary([cli({ mode: "subscription" })])).toBeNull();
  });

  it("does not count a subscription CLI's cost", () => {
    const s = spendSummary([cli({ cli: "claude", mode: "subscription", today: tot(9), week: tot(40) }), cli({ today: tot(1), week: tot(2) })]);
    expect(s).toMatchObject({ today: 1, week: 2 });
  });

  it("sums today and week of two api CLIs", () => {
    const s = spendSummary([cli({ today: tot(1.2), week: tot(8) }), cli({ cli: "opencode", today: tot(2), week: tot(10.4) })]);
    expect(s?.today).toBeCloseTo(3.2);
    expect(s?.week).toBeCloseTo(18.4);
    expect(s?.budget).toBeNull();
    expect(s?.error).toBeNull();
  });

  it("sums the weekly budgets set", () => {
    const s = spendSummary([cli({ budget: budget(50) }), cli({ cli: "opencode", budget: budget(20) })]);
    expect(s?.budget).toBe(70);
  });

  it("takes the worst level of each CLI's own budget, not the total's", () => {
    const s = spendSummary([cli({ week: tot(19), budget: budget(20) }), cli({ cli: "opencode", week: tot(0), budget: budget(100) })]);
    expect(s?.week).toBe(19);
    expect(s?.level).toBe("at");
  });

  it("sets error when no CLI could be read", () => {
    const s = spendSummary([cli({ error: "no database" }), cli({ cli: "opencode", error: "no database" })]);
    expect(s?.error).toBeTruthy();
    expect(spendLabel(s!)).toBe("—");
  });

  it("is not an error while one CLI can be read", () => {
    const s = spendSummary([cli({ error: "boom" }), cli({ cli: "opencode", week: tot(3) })]);
    expect(s?.error).toBeNull();
    expect(s?.week).toBe(3);
  });

  it("reveals the first api CLI", () => {
    const s = spendSummary([cli({ cli: "claude", mode: "subscription" }), cli({ cli: "opencode" }), cli({ cli: "pi" })]);
    expect(s?.revealCli).toBe("opencode");
  });
});

describe("spendLabel", () => {
  it("says today and week, or the week against the budget", () => {
    expect(spendLabel(spendSummary([cli({ today: tot(3.2), week: tot(18.4) })])!)).toBe("$3.20 today · $18.40 wk");
    expect(spendLabel(spendSummary([cli({ today: tot(3.2), week: tot(18.4), budget: budget(50) })])!)).toBe("$18.40 / $50 wk");
  });
});
