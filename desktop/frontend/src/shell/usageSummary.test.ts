import { afterEach, describe, expect, it } from "vitest";
import type { CLISpend } from "../models";
import { setLanguage } from "../i18n";
import type { Card } from "./Usage";
import { normSpend } from "./usageSpend";
import { ranked, reading, summary, summaryLabel } from "./usageSummary";

afterEach(() => setLanguage("en"));

const now = Date.parse("2026-12-01T12:00:00Z");
const card = (id: string, utils: number[] = [], over: Partial<Card> = {}): Card => ({
  id,
  name: id.charAt(0).toUpperCase() + id.slice(1),
  via: "PATH",
  windows: utils.map((u, i) => ({ window: i === 0 ? "five_hour" : "seven_day", utilization: u, resets_at: i === 0 ? now / 1000 + 3600 : 0 })),
  asOf: "",
  note: "",
  live: "",
  paused: null,
  ...over,
});
const spend = (over: Partial<CLISpend> = {}) =>
  normSpend({
    cli: "pi",
    mode: "api",
    sharesQuotaWith: [],
    today: { cost: 0, tokensIn: 0, tokensOut: 0, tokensCache: 0, currency: "USD" },
    week: { cost: 0, tokensIn: 0, tokensOut: 0, tokensCache: 0, currency: "USD" },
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

describe("reading", () => {
  it("takes a quota CLI's fullest window, with its reset", () => {
    const r = reading(card("codex", [0.2, 0.61]), now);
    expect(r).toMatchObject({ kind: "quota", pct: 61, resetsAt: 0 });
    expect(reading(card("claude", [0.8, 0.3]), now)).toMatchObject({ kind: "quota", pct: 80, resetsAt: now / 1000 + 3600 });
  });
  it("reads a spend CLI against its budget, and none without one", () => {
    const week = { cost: 8, tokensIn: 10, tokensOut: 0, tokensCache: 0, currency: "USD" };
    expect(reading(card("pi", [], { spend: spend({ week, budget: { weekly: 20, currency: "USD" } }) }), now)).toMatchObject({ kind: "spend", pct: 40 });
    expect(reading(card("pi", [], { spend: spend({ week }) }), now)).toMatchObject({ kind: "spend", pct: null });
  });
  it("is none for a CLI with no data", () => {
    expect(reading(card("agy"), now).kind).toBe("none");
  });
});

describe("ranked", () => {
  it("sorts by usage, highest first, and puts zero, no quota and no data last, dimmed, in their order", () => {
    const cards = [card("agy"), card("codex", [0.2, 0.61]), card("gemini", [0]), card("claude", [0.82]), card("pi", [], { spend: spend() }), card("muse", [0.4])];
    const got = ranked(cards, now);
    expect(got.map((r) => r.card.id)).toEqual(["claude", "codex", "muse", "agy", "gemini", "pi"]);
    expect(got.map((r) => r.dim)).toEqual([false, false, false, true, true, true]);
  });
  it("keeps the given order between equal usages", () => {
    expect(ranked([card("b", [0.5]), card("a", [0.5])], now).map((r) => r.card.id)).toEqual(["b", "a"]);
  });
});

describe("summary", () => {
  it("picks the provider closest to its limit and counts the others", () => {
    const s = summary([card("codex", [0.2]), card("claude", [0.9]), card("agy"), card("gemini", [0.5])], now)!;
    expect(s.top.card.id).toBe("claude");
    expect(s.others).toBe(3);
  });
  it("has no others with one provider, and none without providers", () => {
    expect(summary([card("claude", [0.1])], now)!.others).toBe(0);
    expect(summary([], now)).toBeNull();
  });
  it("names the provider, its percent and how many others", () => {
    const cards = [card("codex", [0.2]), card("claude", [0.82]), card("agy")];
    expect(summaryLabel(summary(cards, now)!)).toBe("Usage: Claude at 82%, 2 other providers");
    expect(summaryLabel(summary([card("claude", [0.82]), card("agy")], now)!)).toBe("Usage: Claude at 82%, 1 other provider");
    expect(summaryLabel(summary([card("claude", [0.82])], now)!)).toBe("Usage: Claude at 82%");
    expect(summaryLabel(summary([card("agy"), card("gemini")], now)!)).toBe("Usage: no provider reports a limit, 2 providers");
    const week = { cost: 8, tokensIn: 10, tokensOut: 0, tokensCache: 0, currency: "USD" };
    const pi = card("pi", [], { spend: spend({ week, budget: { weekly: 20, currency: "USD" } }) });
    expect(summaryLabel(summary([pi, card("codex", [0.2])], now)!)).toBe("Usage: Pi at 40% of its budget, 1 other provider");
    setLanguage("es");
    expect(summaryLabel(summary(cards, now)!).replace(/\u00a0|\u202f/g, " ")).toBe("Uso: Claude al 82 %, 2 proveedores más");
  });
});
