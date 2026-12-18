import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "../i18n";
import { arc, clusterLabel, clusterRings, clusterState, clusterTitle, concentric, ringColor, ringsLegend, until, type Win } from "./usageRings";

afterEach(() => setLanguage("en"));
const plain = (s: string) => s.replace(/\u00a0|\u202f/g, " ");

const w = (window: string, utilization: number, resets_at = 0): Win => ({ window, utilization, resets_at });
const now = new Date(2026, 11, 1, 8, 0).getTime(); // Tue 1 Dec 2026 08:00 local

describe("ringColor", () => {
  it("is green, amber from 70%, red from 90%", () => {
    expect([ringColor(0), ringColor(69), ringColor(70), ringColor(89), ringColor(90), ringColor(100)]).toEqual(["#22c55e", "#22c55e", "#eab308", "#eab308", "#ef4444", "#ef4444"]);
  });
});

describe("arc", () => {
  it("fills the fraction of the circumference, clamped", () => {
    const c = 2 * Math.PI * 10;
    expect(arc(50, 10)).toBe(`${c / 2} ${c}`);
    expect(arc(150, 10)).toBe(`${c} ${c}`);
    expect(arc(-5, 10)).toBe(`0 ${c}`);
  });
});

describe("clusterRings", () => {
  it("gives one ring for the 5-hour window and one for the week, 5h first", () => {
    const r = clusterRings([w("seven_day", 0.61), w("five_hour", 0.34)]);
    expect(r.map((x) => [x.kind, x.pct])).toEqual([
      ["five_hour", 34],
      ["seven_day", 61],
    ]);
  });
  it("shows only the window a CLI has", () => {
    expect(clusterRings([w("seven_day", 0.04)]).map((x) => x.kind)).toEqual(["seven_day"]);
    expect(clusterRings([w("five_hour", 0)]).map((x) => x.kind)).toEqual(["five_hour"]);
  });
  it("falls back to the fullest other window as one ring, and none for no data", () => {
    const r = clusterRings([w("session", 0.2), w("other", 0.4)]);
    expect(r.map((x) => [x.kind, x.pct])).toEqual([["other", 40]]);
    expect(clusterRings([])).toEqual([]);
  });
});

describe("clusterState", () => {
  it("tells quota, connected without data, and not detected apart", () => {
    expect(clusterState({ detected: true, windows: [w("five_hour", 0)] })).toBe("quota");
    expect(clusterState({ detected: true, windows: [] })).toBe("nodata");
    expect(clusterState({ detected: false, windows: [] })).toBe("absent");
  });
});

describe("clusterTitle", () => {
  it("lists both windows with their resets, from real data only", () => {
    const in2h = now / 1000 + 2 * 3600;
    const fri = new Date(2026, 11, 4, 10, 0).getTime() / 1000;
    expect(clusterTitle("Codex", true, [w("five_hour", 0.34, in2h), w("seven_day", 0.61, fri)], now)).toBe("Codex · 5h 34% (resets in 2h 0m) · Week 61% (resets Fri 10:00)");
  });
  it("omits the reset when the CLI did not say, and a window it lacks", () => {
    expect(clusterTitle("Claude", true, [w("seven_day", 0.04)], now)).toBe("Claude · Week 4%");
  });
  it("says connected without quota data, or not detected", () => {
    expect(clusterTitle("Pi", true, [], now)).toBe("Pi · connected, no quota data");
    expect(clusterTitle("Pi", false, [], now)).toBe("Pi · not detected");
  });
});

describe("concentric", () => {
  const both = [w("seven_day", 0.61), w("five_hour", 0.34)];
  const circ = (r: number) => 2 * Math.PI * r;

  it("puts the week on the outer ring and the 5-hour window inside it, with a gap", () => {
    const g = concentric({ detected: true, windows: both }, 22, now);
    expect(g.state).toBe("quota");
    expect(g.mid).toBe(11);
    expect(g.outer).toMatchObject({ kind: "seven_day", r: 9.75, stroke: 2.5, pct: 61, color: "#22c55e", dash: `${0.61 * circ(9.75)} ${circ(9.75)}`, filled: true });
    expect(g.inner).toMatchObject({ kind: "five_hour", r: 6, stroke: 2, pct: 34, color: "#22c55e", dash: `${0.34 * circ(6)} ${circ(6)}`, filled: true });
    expect(g.gap).toBe(1.5);
    // the space between the outer ring's inner edge and the inner ring's outer edge
    expect(g.outer!.r - g.outer!.stroke / 2 - (g.inner!.r + g.inner!.stroke / 2)).toBe(g.gap);
    expect(g.placeholder).toBeNull();
  });

  it("keeps the rings apart by radius and stroke, not only color", () => {
    const g = concentric({ detected: true, windows: both }, 22, now);
    expect(g.outer!.r - g.inner!.r).toBeGreaterThanOrEqual(3);
    expect(g.outer!.stroke).toBeGreaterThan(g.inner!.stroke);
  });

  it("scales with the size and stays inside the box", () => {
    const g = concentric({ detected: true, windows: both }, 44, now);
    expect(g.mid).toBe(22);
    expect(g.outer).toMatchObject({ r: 19.5, stroke: 5 });
    expect(g.inner).toMatchObject({ r: 12, stroke: 4 });
    expect(g.gap).toBe(3);
    expect(g.outer!.r + g.outer!.stroke / 2).toBeLessThanOrEqual(22);
  });

  it("draws one full-size ring for a CLI with only one window", () => {
    const five = concentric({ detected: true, windows: [w("five_hour", 0.5)] }, 22, now);
    expect(five.inner).toBeNull();
    expect(five.outer).toMatchObject({ kind: "five_hour", r: 9.75, stroke: 2.5, pct: 50 });
    const week = concentric({ detected: true, windows: [w("seven_day", 0.04)] }, 22, now);
    expect(week.inner).toBeNull();
    expect(week.outer).toMatchObject({ kind: "seven_day", pct: 4 });
    const other = concentric({ detected: true, windows: [w("session", 0.2)] }, 22, now);
    expect(other.inner).toBeNull();
    expect(other.outer).toMatchObject({ kind: "other", pct: 20 });
  });

  it("gives a faint placeholder with a dot when connected without data, dashed when not detected", () => {
    const nodata = concentric({ detected: true, windows: [] }, 22, now);
    expect(nodata.state).toBe("nodata");
    expect(nodata.outer).toBeNull();
    expect(nodata.inner).toBeNull();
    expect(nodata.placeholder).toMatchObject({ r: 9.75, stroke: 2.5, dashed: false });
    expect(nodata.placeholder!.dot).toBeGreaterThan(0);
    const absent = concentric({ detected: false, windows: [] }, 22, now);
    expect(absent.state).toBe("absent");
    expect(absent.placeholder).toMatchObject({ dashed: true, dot: 0 });
  });

  it("draws no arc at 0%, a full one at 100%, and clamps past 100%", () => {
    const zero = concentric({ detected: true, windows: [w("five_hour", 0), w("seven_day", 0)] }, 22, now);
    expect(zero.inner).toMatchObject({ pct: 0, filled: false, dash: `0 ${circ(6)}` });
    expect(zero.outer).toMatchObject({ pct: 0, filled: false });
    const full = concentric({ detected: true, windows: [w("five_hour", 1), w("seven_day", 1.3)] }, 22, now);
    expect(full.inner).toMatchObject({ pct: 100, filled: true, dash: `${circ(6)} ${circ(6)}`, color: "#ef4444" });
    expect(full.outer).toMatchObject({ pct: 130, filled: true, dash: `${circ(9.75)} ${circ(9.75)}`, color: "#ef4444" });
  });

  it("reads a window past its reset as empty again", () => {
    const past = now / 1000 - 60;
    const future = now / 1000 + 3600;
    const g = concentric({ detected: true, windows: [w("five_hour", 0.9, past), w("seven_day", 0.8, future)] }, 22, now);
    expect(g.inner).toMatchObject({ pct: 0, filled: false, color: "#22c55e" });
    expect(g.outer).toMatchObject({ pct: 80, filled: true });
  });

  it("colors each ring by its own threshold", () => {
    const g = concentric({ detected: true, windows: [w("five_hour", 0.92), w("seven_day", 0.7)] }, 22, now);
    expect(g.inner!.color).toBe("#ef4444");
    expect(g.outer!.color).toBe("#eab308");
  });
});

describe("clusterLabel", () => {
  it("adds the inner/outer legend under the title when both rings are drawn", () => {
    const in2h = now / 1000 + 2 * 3600;
    const fri = new Date(2026, 11, 4, 10, 0).getTime() / 1000;
    expect(ringsLegend()).toBe("inner: 5 hours · outer: week");
    expect(clusterLabel("Codex", true, [w("five_hour", 0.34, in2h), w("seven_day", 0.61, fri)], now)).toBe(
      "Codex · 5h 34% (resets in 2h 0m) · Week 61% (resets Fri 10:00)\ninner: 5 hours · outer: week",
    );
  });
  it("leaves the legend out for a single ring or no data, where it would mislead", () => {
    expect(clusterLabel("Claude", true, [w("seven_day", 0.04)], now)).toBe("Claude · Week 4%");
    expect(clusterLabel("Pi", true, [], now)).toBe("Pi · connected, no quota data");
    expect(clusterLabel("Pi", false, [], now)).toBe("Pi · not detected");
  });
});

describe("until", () => {
  it("reads days, hours, minutes", () => {
    expect(until(100 + 90061, 100_000)).toBe("1d 1h");
    expect(until(100 + 3660, 100_000)).toBe("1h 1m");
    expect(until(100 + 120, 100_000)).toBe("2m");
  });
});

describe("in Spanish and Portuguese", () => {
  const in2h = now / 1000 + 2 * 3600;
  const fri = new Date(2026, 11, 4, 10, 0).getTime() / 1000;
  const ws = [w("five_hour", 0.34, in2h), w("seven_day", 0.61, fri)];
  it("says the resets with the locale's units, weekday and percent", () => {
    setLanguage("es");
    expect(plain(clusterTitle("Codex", true, ws, now))).toBe("Codex · 5h 34 % (se reinicia en 2h 0min) · Semana 61 % (se reinicia el vie a las 10:00)");
    expect(plain(clusterLabel("Codex", true, ws, now)).split("\n")[1]).toBe("interior: 5 horas · exterior: semana");
    setLanguage("pt");
    expect(plain(clusterTitle("Codex", true, ws, now))).toBe("Codex · 5h 34% (reinicia em 2 h 0 min) · Semana 61% (reinicia sex. às 10:00)");
    expect(clusterTitle("Pi", false, [], now)).toBe("Pi · não detectado");
  });
});
