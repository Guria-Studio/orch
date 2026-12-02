import { afterEach, describe, expect, it } from "vitest";
import type { CLIUsage } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { setLanguage } from "../i18n";
import { ago, buildCards, cardNote, mergeQuotas, until, windowLabel, type Quota } from "./Usage";

afterEach(() => setLanguage("en"));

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

const cli = (id: string, over: Partial<CLIUsage> = {}): CLIUsage => ({ id, name: id, detected: true, via: "PATH", off: false, windows: [], asOf: "", source: "", note: "no data", live: "", ...over });

describe("buildCards", () => {
  const now = Date.parse("2026-12-01T12:00:00Z");
  it("lists only detected, enabled CLIs", () => {
    const got = buildCards([cli("claude"), cli("pi", { detected: false }), cli("gemini", { off: true })], [], now);
    expect(got.map((c) => c.id)).toEqual(["claude"]);
  });
  it("says no data with the CLI's note, never a number", () => {
    const [c] = buildCards([cli("agy", { note: "exposes none" })], [], now);
    expect(c.windows).toEqual([]);
    expect(c.note).toBe("exposes none");
  });
  it("takes the newer of disk and orch, and empties an elapsed window", () => {
    const disk = cli("codex", { asOf: "2026-12-01T10:00:00Z", windows: [{ window: "five_hour", utilization: 0.2, resets_at: 0 }] });
    const newer: Quota = { backend: "codex", seen_at: "2026-12-01T11:00:00Z", disabled: false, windows: [{ window: "five_hour", utilization: 0.6, resets_at: 0 }] };
    const older: Quota = { ...newer, seen_at: "2026-12-01T09:00:00Z" };
    expect(buildCards([disk], [newer], now)[0].windows[0].utilization).toBe(0.6);
    expect(buildCards([disk], [older], now)[0].windows[0].utilization).toBe(0.2);
    const stale = cli("codex", { windows: [{ window: "five_hour", utilization: 0.9, resets_at: now / 1000 - 5 }] });
    expect(buildCards([stale], [], now)[0].windows[0].utilization).toBe(0);
  });
  it("shows orch's numbers for a CLI with none on disk, and its pause", () => {
    const q: Quota = { backend: "claude", seen_at: "2026-12-01T11:00:00Z", disabled: true, reason: "quota", windows: [{ window: "seven_day", utilization: 0.3, resets_at: 0 }] };
    const [c] = buildCards([cli("claude")], [q], now);
    expect(c.windows[0].utilization).toBe(0.3);
    expect(c.note).toBe("");
    expect(c.paused).toBe("quota");
  });
});

describe("until", () => {
  it("reads days, hours, minutes", () => {
    expect(until(100 + 90061, 100_000)).toBe("1d 1h");
    expect(until(100 + 3660, 100_000)).toBe("1h 1m");
    expect(until(100 + 120, 100_000)).toBe("2m");
  });
});

describe("ago", () => {
  const now = Date.parse("2026-12-01T12:00:00Z");
  it("reads how old the data is", () => {
    expect(ago("2026-12-01T11:59:50Z", now)).toBe("just now");
    expect(ago("2026-12-01T11:57:00Z", now)).toBe("3m ago");
    expect(ago("2026-12-01T09:00:00Z", now)).toBe("3h ago");
    expect(ago("2026-11-29T12:00:00Z", now)).toBe("2d ago");
    expect(ago("", now)).toBe("");
  });
});

describe("buildCards live", () => {
  const now = Date.parse("2026-12-01T12:00:00Z");
  it("carries the live state, and a live read beats an older orch report", () => {
    const live = cli("claude", { live: "ok", asOf: "2026-12-01T11:59:00Z", windows: [{ window: "five_hour", utilization: 0.34, resets_at: 0 }] });
    const old: Quota = { backend: "claude", seen_at: "2026-12-01T08:00:00Z", disabled: false, windows: [{ window: "five_hour", utilization: 0.9, resets_at: 0 }] };
    const [c] = buildCards([live], [old], now);
    expect(c.windows[0].utilization).toBe(0.34);
    expect(c.live).toBe("ok");
    expect(buildCards([cli("claude", { live: "off" })], [], now)[0].live).toBe("off");
  });
});

describe("in Spanish and Portuguese", () => {
  const now = Date.parse("2026-12-01T12:00:00Z");
  it("says how old the data is with the locale's relative time", () => {
    setLanguage("es");
    expect([ago("2026-12-01T11:59:50Z", now), ago("2026-12-01T11:57:00Z", now)]).toEqual(["ahora mismo", "hace 3 min"]);
    setLanguage("pt");
    expect(ago("2026-12-01T09:00:00Z", now)).toBe("há 3 h");
    expect(windowLabel("seven_day_opus")).toBe("Semana · opus");
  });

  it("says a card's note by its code, else as Go wrote it", () => {
    const [c] = buildCards([cli("pi", { note: "Connected. It exposes no usage limits on this machine.", noteCode: "usage.no_limits" })], [], now);
    expect(cardNote(c)).toBe("Connected. It exposes no usage limits on this machine.");
    setLanguage("es");
    expect(cardNote(c)).toBe("Conectado. No expone límites de uso en esta máquina.");
    setLanguage("pt");
    const [codex] = buildCards([cli("codex", { note: "No recent Codex session with rate limits yet.", noteCode: "usage.codex_no_session" })], [], now);
    expect(cardNote(codex)).toBe("Ainda não há uma sessão recente do Codex com limites de uso.");
    expect(cardNote({ ...codex, noteCode: "" , note: "" })).toBe("Sem dados de cota.");
  });
});
