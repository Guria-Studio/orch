import { describe, expect, it } from "vitest";
import { mergeQuotas, type Quota } from "./Usage";

const q = (backend: string, seen: string, util: number, resets = 0, disabled = false): Quota => ({
  backend,
  seen_at: seen,
  disabled,
  windows: [{ window: "five_hour", utilization: util, resets_at: resets }],
});

describe("mergeQuotas", () => {
  it("keeps the newest report per backend, sorted", () => {
    const got = mergeQuotas([[q("codex", "2026-12-01T10:00:00Z", 0.1), q("claude", "2026-12-01T09:00:00Z", 0.2)], [q("claude", "2026-12-01T11:00:00Z", 0.55)]], 0);
    expect(got.map((x) => [x.backend, x.windows[0].utilization])).toEqual([
      ["claude", 0.55],
      ["codex", 0.1],
    ]);
  });
  it("empties a window whose reset has passed, and keeps disabled from any project", () => {
    const now = Date.parse("2026-12-01T12:00:00Z");
    const got = mergeQuotas([[q("claude", "2026-12-01T11:00:00Z", 0.9, now / 1000 - 60)], [q("claude", "2026-12-01T08:00:00Z", 0, 0, true)]], now);
    expect(got[0].windows[0].utilization).toBe(0);
    expect(got[0].disabled).toBe(true);
  });
});
