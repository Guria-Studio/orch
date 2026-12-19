import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import type { Card } from "./shell/Usage";
import { quotaLabel, quotaSegments, quotaText } from "./statusBarQuota";

afterEach(() => setLanguage("en"));

const NOW = Date.UTC(2026, 11, 19, 12, 0, 0);
const at = (minutes: number) => NOW / 1000 + minutes * 60;
const card = (id: string, windows: Card["windows"], extra: Partial<Card> = {}): Card => ({ id, name: id[0].toUpperCase() + id.slice(1), via: "", windows, asOf: "", note: "", live: "", paused: null, ...extra });
const win = (window: string, utilization: number, resets_at = 0) => ({ window, utilization, resets_at });

describe("quotaSegments", () => {
  it("says a Codex card's two windows", () => {
    const [s] = quotaSegments([card("codex", [win("five_hour", 0.4), win("seven_day", 0.12)])], NOW);
    expect(s.state).toBe("quota");
    expect(quotaText(s)).toBe("Codex 40% 5h · 12% wk");
  });

  it("says the week alone when there is no five-hour window", () => {
    const [s] = quotaSegments([card("codex", [win("seven_day", 0.12)])], NOW);
    expect(s.fiveHour).toBeNull();
    expect(quotaText(s)).toBe("Codex 12% wk");
  });

  it("marks a card waiting for its first reading as nodata, with the panel's note", () => {
    const [s] = quotaSegments([card("claude", [], { note: "Go text", noteCode: "usage.during_run" })], NOW);
    expect(s.state).toBe("nodata");
    expect(quotaText(s)).toBe("Claude —");
    expect(quotaLabel(s, NOW)).toContain("Reports its limits only while it runs");
  });

  it("leaves out a no-limits card and a spend card", () => {
    const gemini = card("gemini", [], { note: "x", noteCode: "usage.no_limits" });
    const pi = card("pi", [], { spend: { cli: "pi", mode: "api", sharesQuotaWith: [], unpricedModels: [] } as unknown as Card["spend"] });
    expect(quotaSegments([gemini, pi], NOW)).toEqual([]);
  });

  it("takes the fullest seven_day window as the week", () => {
    const [s] = quotaSegments([card("claude", [win("seven_day", 0.3), win("seven_day_opus", 0.8)])], NOW);
    expect(s.week?.pct).toBe(80);
  });

  it("reads a window past its reset as 0", () => {
    const [s] = quotaSegments([card("codex", [win("five_hour", 0.9, at(-1)), win("seven_day", 0.2, at(60))])], NOW);
    expect(s.fiveHour?.pct).toBe(0);
    expect(s.week?.pct).toBe(20);
    expect(s.level).toBe("ok");
  });

  it("is at when either window is 90 or more", () => {
    expect(quotaSegments([card("codex", [win("five_hour", 0.1), win("seven_day", 0.9)])], NOW)[0].level).toBe("at");
    expect(quotaSegments([card("codex", [win("five_hour", 0.75)])], NOW)[0].level).toBe("near");
  });

  it("orders segments fullest first", () => {
    const segs = quotaSegments([card("codex", [win("five_hour", 0.2)]), card("claude", [win("five_hour", 0.6)])], NOW);
    expect(segs.map((s) => s.cli)).toEqual(["claude", "codex"]);
  });
});

describe("quotaLabel", () => {
  it("names the level and the reset countdown", () => {
    const [s] = quotaSegments([card("codex", [win("five_hour", 0.91, at(130)), win("seven_day", 0.3, at(60 * 24 * 4 + 60 * 8))])], NOW);
    const label = quotaLabel(s, NOW);
    expect(label).toContain("at limit");
    expect(label).toContain("resets in 2h 10m");
    expect(label).toContain("resets in 4d 8h");
  });

  it("gives the source and the read time", () => {
    const [s] = quotaSegments([card("codex", [win("five_hour", 0.1)], { via: "codex CLI", asOf: "2026-12-19T11:00:00Z" })], NOW);
    const label = quotaLabel(s, NOW);
    expect(label).toContain("connected via codex CLI");
    expect(label).toContain("as of");
  });

  it("speaks Spanish with sem", () => {
    setLanguage("es");
    const [s] = quotaSegments([card("codex", [win("five_hour", 0.4), win("seven_day", 0.12)])], NOW);
    expect(quotaLabel(s, NOW)).toContain("sem");
  });
});
