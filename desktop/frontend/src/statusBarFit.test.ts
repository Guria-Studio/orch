import { describe, expect, it } from "vitest";
import { PRIORITY, type Slot } from "./statusBar";
import { fitItems } from "./statusBarFit";

const gap = 16;
const moreWidth = 56;

// Ten slots of 50 px, quota 200 px (80 px compact): small enough to reason on.
const base: Partial<Record<Slot, number>> = { running: 50, update: 50, server: 50, quota: 200, branch: 50, spend: 50 };
const total = (w: Partial<Record<Slot, number>>) => Object.values(w).reduce((a, b) => a + (b ?? 0), 0) + gap * (Object.keys(w).length - 1);

describe("fitItems", () => {
  it("hides nothing and counts no more width when everything fits", () => {
    const need = total(base);
    const r = fitItems({ widths: base, quotaCompactWidth: 80, available: need, moreWidth, gap });
    expect(r.hidden).toEqual([]);
    expect(r.quotaCompact).toBe(false);
    expect(r.shown).toHaveLength(6);
  });

  it("one pixel short hides the last slot of PRIORITY first", () => {
    const w: Partial<Record<Slot, number>> = { ...base, projects: 50 };
    const need = total(w);
    // Dropping projects frees 50 + 16 but costs more (56 + 16): so give room for that.
    const r = fitItems({ widths: w, quotaCompactWidth: 80, available: need - 1, moreWidth: 10, gap });
    expect(r.hidden).toEqual(["projects"]);
    expect(r.shown).not.toContain("projects");
    expect(r.quotaCompact).toBe(false);
  });

  it("counts the more width and its gap only once something is hidden", () => {
    const w: Partial<Record<Slot, number>> = { running: 50, update: 50, spend: 150 };
    const full = 50 + 50 + 150 + gap * 2; // 282
    expect(fitItems({ widths: w, quotaCompactWidth: 0, available: full, moreWidth, gap }).hidden).toEqual([]);
    // One pixel short: spend goes; running + update + more (188) is the least it can be.
    const r = fitItems({ widths: w, quotaCompactWidth: 0, available: full - 1, moreWidth, gap });
    expect(r.hidden).toEqual(["spend"]);
    expect(r.shown).toEqual(["running", "update"]);
  });

  it("compacts quota before hiding any slot above it, and hides it only when that is not enough", () => {
    const w: Partial<Record<Slot, number>> = { running: 50, update: 50, server: 50, quota: 200, branch: 100 };
    // Without branch: running, update, server, quota and "more" (5 cells, 4 gaps).
    const fitFull = 50 * 3 + 200 + moreWidth + gap * 4;
    const keep = fitItems({ widths: w, quotaCompactWidth: 80, available: fitFull, moreWidth, gap });
    expect(keep.hidden).toEqual(["branch"]);
    expect(keep.quotaCompact).toBe(false);

    const compact = fitItems({ widths: w, quotaCompactWidth: 80, available: fitFull - 1, moreWidth, gap });
    expect(compact.hidden).toEqual(["branch"]);
    expect(compact.shown).toContain("quota");
    expect(compact.quotaCompact).toBe(true);
    expect(compact.shown).toContain("server");

    const fitCompact = 50 * 3 + 80 + moreWidth + gap * 4;
    const gone = fitItems({ widths: w, quotaCompactWidth: 80, available: fitCompact - 1, moreWidth, gap });
    expect(gone.hidden).toEqual(["branch", "quota"]);
    expect(gone.quotaCompact).toBe(false);
    expect(gone.shown).toEqual(["running", "server", "update"]);
  });

  it("never drops running and update, even when they alone overflow", () => {
    const w: Partial<Record<Slot, number>> = { running: 300, update: 300, server: 50, spend: 50 };
    const r = fitItems({ widths: w, quotaCompactWidth: 0, available: 100, moreWidth, gap });
    expect(r.shown).toEqual(["running", "update"]);
    expect(r.hidden).toEqual(["server", "spend"]);
  });

  it("ignores slots without a width and keeps lists in ORDER", () => {
    const r = fitItems({ widths: { projects: 10, running: 10 }, quotaCompactWidth: 0, available: 1000, moreWidth, gap });
    expect(r.shown).toEqual(["running", "projects"]);
    expect(r.hidden).toEqual([]);
  });

  it("fits a 1024 px window with two servers, three quota providers and a 40-character branch", () => {
    const widths: Partial<Record<Slot, number>> = {
      running: 90,
      done: 60,
      server: 150, // "2 servers"
      branch: 280, // 40 characters
      terminals: 70,
      update: 120,
      quota: 330, // three providers
      spend: 90,
      agents: 100,
      ports: 70,
      refresh: 20,
      projects: 80,
    };
    const available = 1024 - 24; // the footer's px-3
    const r = fitItems({ widths, quotaCompactWidth: 140, available, moreWidth, gap });
    expect(r.shown).toEqual(["running", "server", "update", "quota"]);
    expect(r.hidden).toEqual(["done", "branch", "terminals", "spend", "agents", "ports", "refresh", "projects"]);
    expect(r.quotaCompact).toBe(false);
    // Hidden slots go in reverse PRIORITY order: nothing above a hidden slot is lost to a lower one.
    const lowest = Math.min(...r.hidden.map((s) => PRIORITY.indexOf(s)));
    expect(r.shown.every((s) => PRIORITY.indexOf(s) < lowest)).toBe(true);
    // Nothing overlaps: shown widths, gaps and "more" fit.
    const sum = r.shown.reduce((n, s) => n + (s === "quota" && r.quotaCompact ? 140 : (widths[s] ?? 0)), 0);
    expect(sum + moreWidth + gap * r.shown.length).toBeLessThanOrEqual(available);
  });
});
