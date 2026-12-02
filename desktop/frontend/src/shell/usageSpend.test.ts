import { afterEach, describe, expect, it } from "vitest";
import type { CLISpend, SpendTotals } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { setLanguage } from "../i18n";
import {
  budgetInputValue,
  compactTokens,
  costText,
  formatBudget,
  formatUSD,
  mergeSpend,
  normSpend,
  parseBudget,
  quotaNames,
  sharesNote,
  spendRing,
  spendErrorText,
  spendState,
  spendTitle,
  tokenLine,
  type Spend,
} from "./usageSpend";

afterEach(() => setLanguage("en"));
const plain = (s: string) => s.replace(/\u00a0|\u202f/g, " ");

const tot = (cost: number, tokensIn = 0, tokensOut = 0, tokensCache = 0): SpendTotals => ({ cost, tokensIn, tokensOut, tokensCache, currency: "USD" });
const raw = (over: Partial<CLISpend> = {}): CLISpend => ({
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
const sp = (over: Partial<CLISpend> = {}): Spend => normSpend(raw(over));
const budget = (weekly: number) => ({ weekly, currency: "USD" });

describe("formatUSD", () => {
  it("shows two decimals, a floor for tiny amounts and thousands separators", () => {
    expect(formatUSD(0)).toBe("$0.00");
    expect(formatUSD(0.004)).toBe("<$0.01");
    expect(formatUSD(0.0001)).toBe("<$0.01");
    expect(formatUSD(0.01)).toBe("$0.01");
    expect(formatUSD(1.2)).toBe("$1.20");
    expect(formatUSD(8.399)).toBe("$8.40");
    expect(formatUSD(2.344)).toBe("$2.34");
    expect(formatUSD(1234.5)).toBe("$1,234.50");
    expect(formatUSD(1_000_000)).toBe("$1,000,000.00");
  });
  it("never shows a negative or a NaN", () => {
    expect(formatUSD(-3)).toBe("$0.00");
    expect(formatUSD(Number.NaN)).toBe("$0.00");
  });
});

describe("formatBudget", () => {
  it("drops the cents of a whole amount", () => {
    expect(formatBudget(20)).toBe("$20");
    expect(formatBudget(1000)).toBe("$1,000");
    expect(formatBudget(12.5)).toBe("$12.50");
  });
});

describe("compactTokens", () => {
  it("abbreviates thousands and millions with one decimal at most", () => {
    expect(compactTokens(0)).toBe("0");
    expect(compactTokens(950)).toBe("950");
    expect(compactTokens(12_345)).toBe("12.3k");
    expect(compactTokens(4_100)).toBe("4.1k");
    expect(compactTokens(80_000)).toBe("80k");
    expect(compactTokens(999_960)).toBe("1M");
    expect(compactTokens(1_234_567)).toBe("1.2M");
  });
});

describe("tokenLine", () => {
  it("reads in, out and cache, leaving cache out when there is none", () => {
    expect(tokenLine(tot(0, 12_345, 4_100, 80_000))).toBe("12.3k in · 4.1k out · 80k cache");
    expect(tokenLine(tot(0, 500, 20))).toBe("500 in · 20 out");
    expect(tokenLine(tot(0))).toBe("no tokens");
  });
});

describe("costText", () => {
  it("is a dash when tokens were used and none of them could be priced", () => {
    expect(costText(tot(0, 100, 10), false)).toBe("—");
    expect(costText(tot(0, 100, 10), true)).toBe("$0.00");
    expect(costText(tot(0), false)).toBe("$0.00");
    expect(costText(tot(1.5, 100, 10), false)).toBe("$1.50");
  });
});

describe("normSpend", () => {
  it("turns null arrays into empty ones", () => {
    const s = normSpend(raw({ sharesQuotaWith: null, unpricedModels: null }));
    expect(s.sharesQuotaWith).toEqual([]);
    expect(s.unpricedModels).toEqual([]);
  });
});

describe("quotaNames and sharesNote", () => {
  it("names one or both subscriptions", () => {
    expect(quotaNames(["claude"])).toBe("Claude");
    expect(quotaNames(["claude", "codex"])).toBe("Claude and Codex");
  });
  it("says a subscription-only CLI uses the other CLI's plan", () => {
    expect(sharesNote(sp({ mode: "subscription", sharesQuotaWith: ["claude"] }))).toEqual({ text: "Uses your Claude subscription", ids: ["claude"] });
    expect(sharesNote(sp({ mode: "subscription", sharesQuotaWith: ["claude", "codex"] }))).toEqual({ text: "Uses your Claude and Codex subscriptions", ids: ["claude", "codex"] });
  });
  it("says 'also' for an API key next to a subscription login, and nothing without one", () => {
    expect(sharesNote(sp({ mode: "api", sharesQuotaWith: ["codex"] }))).toEqual({ text: "Also uses your Codex subscription", ids: ["codex"] });
    expect(sharesNote(sp({ mode: "api" }))).toBeNull();
  });
});

describe("spendState", () => {
  it("has a budget ring with a budget, the spend glyph without one", () => {
    expect(spendState(sp({ budget: budget(20), week: tot(8.4) }))).toBe("budget");
    expect(spendState(sp({ week: tot(8.4) }))).toBe("spend");
    expect(spendState(sp())).toBe("spend");
  });
  it("draws no spend ring for a subscription-only CLI, but does with API spend too", () => {
    expect(spendState(sp({ mode: "subscription", sharesQuotaWith: ["claude"], week: tot(3, 1000) }))).toBe("shared");
    expect(spendState(sp({ mode: "api", sharesQuotaWith: ["claude"], week: tot(3, 1000) }))).toBe("spend");
  });
  it("is nodata without a login or usage, and error when nothing could be read", () => {
    expect(spendState(sp({ mode: "unknown" }))).toBe("nodata");
    expect(spendState(sp({ mode: "unknown", week: tot(0, 500, 10) }))).toBe("spend");
    expect(spendState(sp({ mode: "unknown", error: "permission denied" }))).toBe("error");
    // an error with numbers still shows them
    expect(spendState(sp({ week: tot(2, 100), error: "one file unreadable" }))).toBe("spend");
  });
});

describe("spendRing", () => {
  const circ = (r: number) => 2 * Math.PI * r;
  it("fills the week's spend against the budget, colored like quota", () => {
    const g = spendRing(sp({ budget: budget(20), week: tot(8.4) }), 22);
    expect(g.state).toBe("budget");
    expect(g.ring).toMatchObject({ r: 9.75, stroke: 2.5, pct: 42, color: "#22c55e", dash: `${0.42 * circ(9.75)} ${circ(9.75)}`, filled: true });
    expect(g.placeholder).toBeNull();
    expect(g.mark).toBe("$");
    expect(spendRing(sp({ budget: budget(20), week: tot(14) }), 22).ring!.color).toBe("#eab308");
    expect(spendRing(sp({ budget: budget(20), week: tot(18) }), 22).ring!.color).toBe("#ef4444");
  });
  it("draws a full red ring past the budget", () => {
    const g = spendRing(sp({ budget: budget(10), week: tot(25) }), 22);
    expect(g.ring).toMatchObject({ pct: 250, color: "#ef4444", dash: `${circ(9.75)} ${circ(9.75)}`, filled: true });
  });
  it("is an empty ring with a $ mark without a budget: neither a quota ring nor no-data", () => {
    const g = spendRing(sp({ week: tot(8.4) }), 22);
    expect(g.state).toBe("spend");
    expect(g.ring).toMatchObject({ filled: false });
    expect(g.mark).toBe("$");
    expect(g.placeholder).toBeNull();
    const none = spendRing(sp({ mode: "unknown" }), 22);
    expect(none.ring).toBeNull();
    expect(none.mark).toBe("");
    expect(none.placeholder!.dot).toBeGreaterThan(0);
  });
  it("draws no ring for a shared subscription, and marks an unreadable CLI", () => {
    const shared = spendRing(sp({ mode: "subscription", sharesQuotaWith: ["claude"] }), 22);
    expect(shared.ring).toBeNull();
    expect(shared.placeholder).toMatchObject({ dot: 0 });
    expect(shared.mark).toBe("↗");
    const err = spendRing(sp({ mode: "unknown", error: "boom" }), 22);
    expect(err.ring).toBeNull();
    expect(err.mark).toBe("!");
    expect(err.markColor).toBe("#ef4444");
  });
});

describe("spendTitle", () => {
  it("reads today, the week against the budget and the login, then the tokens", () => {
    const s = sp({ today: tot(1.2, 1200, 300), week: tot(8.4, 12_345, 4_100, 80_000), budget: budget(20) });
    expect(spendTitle("Pi", s)).toBe("Pi · today $1.20 · week $8.40 (of $20 budget) · API key\ntokens today: 1.2k in · 300 out\ntokens week: 12.3k in · 4.1k out · 80k cache");
  });
  it("adds the estimated, unpriced, partial and mixed-login flags", () => {
    const s = sp({ week: tot(3, 100), estimated: true, unpricedModels: ["x/a", "y/b"], partial: true, sharesQuotaWith: ["claude"] });
    expect(spendTitle("Pi", s)).toBe(
      "Pi · today $0.00 · week $3.00 · API key · also uses your Claude subscription · estimated · some models unpriced: x/a, y/b · partial data\ntokens week: 100 in · 0 out",
    );
  });
  it("names the shared subscription, no data, and an error", () => {
    expect(spendTitle("OpenCode", sp({ mode: "subscription", sharesQuotaWith: ["claude", "codex"] }))).toBe("OpenCode · uses your Claude and Codex subscriptions");
    expect(spendTitle("Pi", sp({ mode: "unknown" }))).toBe("Pi · connected, no usage this week");
    expect(spendTitle("Pi", sp({ mode: "unknown", error: "permission denied" }))).toBe("Pi · couldn't read usage: permission denied");
  });
});

describe("mergeSpend", () => {
  type C = { id: string; name: string; spend?: Spend };
  const make = (s: Spend): C => ({ id: s.cli, name: `new ${s.cli}` });
  it("attaches spend to the CLI's card, keeping the order and every other card", () => {
    const cards: C[] = [{ id: "claude", name: "Claude" }, { id: "opencode", name: "OpenCode" }, { id: "pi", name: "Pi" }];
    const got = mergeSpend(cards, [raw({ cli: "pi", week: tot(2) }), raw({ cli: "opencode" })], make);
    expect(got.map((c) => c.id)).toEqual(["claude", "opencode", "pi"]);
    expect(got[0].spend).toBeUndefined();
    expect(got[2].spend!.week.cost).toBe(2);
    expect(got[1].spend!.cli).toBe("opencode");
  });
  it("adds a spend CLI that has no card once, at the end, and ignores duplicates", () => {
    const got = mergeSpend([{ id: "claude", name: "Claude" }], [raw({ cli: "pi", week: tot(1) }), raw({ cli: "pi", week: tot(9) })], make);
    expect(got.map((c) => [c.id, c.name])).toEqual([
      ["claude", "Claude"],
      ["pi", "new pi"],
    ]);
    expect(got[1].spend!.week.cost).toBe(1);
  });
  it("leaves the cards alone without spend", () => {
    const cards: C[] = [{ id: "codex", name: "Codex" }];
    expect(mergeSpend(cards, [], make)).toEqual(cards);
  });
});

describe("parseBudget", () => {
  it("reads empty or 0 as no budget, and amounts with up to two decimals", () => {
    expect(parseBudget("")).toEqual({ ok: true, value: 0 });
    expect(parseBudget("  0 ")).toEqual({ ok: true, value: 0 });
    expect(parseBudget("20")).toEqual({ ok: true, value: 20 });
    expect(parseBudget("12.5")).toEqual({ ok: true, value: 12.5 });
    expect(parseBudget("$12.50")).toEqual({ ok: true, value: 12.5 });
    expect(parseBudget("1000000")).toEqual({ ok: true, value: 1_000_000 });
  });
  it("refuses negatives, too many decimals, too large and non-numbers", () => {
    expect(parseBudget("-1")).toMatchObject({ ok: false });
    expect(parseBudget("1.234")).toMatchObject({ ok: false, error: "At most two decimals." });
    expect(parseBudget("1000000.01")).toMatchObject({ ok: false, error: "At most $1,000,000." });
    expect(parseBudget("abc")).toMatchObject({ ok: false });
    expect(parseBudget("1e3")).toMatchObject({ ok: false });
  });
});

describe("budgetInputValue", () => {
  it("is empty without a budget, whole without cents, else two decimals", () => {
    expect(budgetInputValue(null)).toBe("");
    expect(budgetInputValue(undefined)).toBe("");
    expect(budgetInputValue(budget(0))).toBe("");
    expect(budgetInputValue(budget(20))).toBe("20");
    expect(budgetInputValue(budget(12.5))).toBe("12.50");
  });
});

describe("in Spanish and Portuguese", () => {
  it("formats dollars, budgets and token counts the locale's way", () => {
    setLanguage("es");
    expect([formatUSD(8.4), formatUSD(0.001), formatBudget(20)].map(plain)).toEqual(["8,40 US$", "<0,01 US$", "20 US$"]);
    expect(tokenLine(tot(0, 12_345, 4_100, 80_000))).toBe("12,3k entrada · 4,1k salida · 80k caché");
    setLanguage("pt");
    expect([formatUSD(1234.5), formatBudget(1000)].map(plain)).toEqual(["US$ 1.234,50", "US$ 1.000"]);
  });

  it("picks the plural of the shared subscriptions and joins their names", () => {
    setLanguage("es");
    expect(sharesNote(sp({ mode: "subscription", sharesQuotaWith: ["claude"] }))?.text).toBe("Usa tu suscripción de Claude");
    expect(sharesNote(sp({ mode: "api", sharesQuotaWith: ["claude", "codex"] }))?.text).toBe("También usa tus suscripciones de Claude y Codex");
    setLanguage("pt");
    expect(sharesNote(sp({ mode: "subscription", sharesQuotaWith: ["claude", "codex"] }))?.text).toBe("Usa suas assinaturas de Claude e Codex");
    expect(sharesNote(sp({ mode: "api", sharesQuotaWith: ["codex"] }))?.text).toBe("Também usa sua assinatura de Codex");
  });

  it("says the spend read's error by its code", () => {
    const s = sp({ mode: "unknown", error: "its database took too long to read", errorCode: "usage.spend.db_timeout" });
    expect(spendErrorText(s)).toBe("its database took too long to read");
    setLanguage("es");
    expect(spendTitle("OpenCode", s)).toBe("OpenCode · no se pudo leer el uso: su base de datos tardó demasiado en leerse");
    setLanguage("pt");
    expect(spendErrorText(s)).toBe("o banco de dados dele demorou demais para ser lido");
    expect(spendErrorText(sp({ error: "raw", errorCode: "usage.spend.new_one" }))).toBe("raw");
  });

  it("refuses a budget in the current language", () => {
    setLanguage("es");
    expect(parseBudget("1.234")).toMatchObject({ ok: false, error: "Como máximo dos decimales." });
    setLanguage("pt");
    expect(parseBudget("-1")).toMatchObject({ ok: false, error: "Deve ser 0 ou mais." });
  });
});
