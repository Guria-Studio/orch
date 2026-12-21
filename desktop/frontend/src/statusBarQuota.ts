// The footer's quota segments: one per CLI that has quota or is waiting for its
// first reading, in the order the usage panel ranks them. Pure, so it is tested
// without a DOM (docs/arch/006-status-bar.md, Interfaces › Footer model).

import { codedText } from "./coded";
import { fmt, t } from "./i18n";
import type { Card, Window } from "./shell/Usage";
import { until } from "./shell/usageRings";
import { ranked } from "./shell/usageSummary";
import { level, type Level } from "./statusBar";

// One window as the footer shows it: its fill (0 to 100) and when it resets
// (unix seconds, 0 unknown).
export type QuotaPart = { pct: number; resetsAt: number };

export type QuotaSegment = {
  cli: string;
  name: string;
  state: "quota" | "nodata";
  fiveHour: QuotaPart | null;
  week: QuotaPart | null;
  level: Level;
  via: string;
  asOf: string;
  note: string; // the panel's note, for a nodata segment
};

// A window already past its reset reads empty, as buildCards and reading do.
const live = (w: Window, now: number): QuotaPart => ({ pct: w.resets_at && w.resets_at * 1000 < now ? 0 : Math.round(w.utilization * 100), resetsAt: w.resets_at });

function fullest(ws: Window[], now: number): QuotaPart | null {
  return ws.map((w) => live(w, now)).reduce<QuotaPart | null>((a, p) => (!a || p.pct > a.pct ? p : a), null);
}

// The panel's note for a card with no windows: by its code, else as Go wrote it.
const noteOf = (c: Card): string => (c.note ? codedText(c.noteCode, null, c.note) : t("usage.no_quota"));

export function quotaSegments(cards: Card[], now: number): QuotaSegment[] {
  const out: QuotaSegment[] = [];
  for (const { card } of ranked(cards, now)) {
    if (card.spend) continue;
    const five = fullest(card.windows.filter((w) => w.window === "five_hour"), now);
    const week = fullest(card.windows.filter((w) => w.window.startsWith("seven_day")), now);
    const base = { cli: card.id, name: card.name, via: card.via, asOf: card.asOf };
    if (five || week) {
      out.push({ ...base, state: "quota", fiveHour: five, week, level: level(Math.max(five?.pct ?? 0, week?.pct ?? 0)), note: "" });
    } else if (card.windows.length === 0 && card.noteCode === "usage.no_limits") {
      continue; // connected, and it exposes no limits: nothing to wait for
    } else {
      out.push({ ...base, state: "nodata", fiveHour: null, week: null, level: "ok", note: noteOf(card) });
    }
  }
  return out;
}

const part = (p: QuotaPart | null, unit: string): string | null => (p ? `${fmt.percent(p.pct / 100)} ${unit}` : null);

// What the segment says on the bar: "Codex 40% 5h · 12% wk", "Claude —".
export function quotaText(s: QuotaSegment): string {
  if (s.state === "nodata") return `${s.name} ${t("statusbar.quota.no_data")}`;
  const detail = [part(s.fiveHour, t("statusbar.quota.five_hour")), part(s.week, t("statusbar.quota.week"))].filter(Boolean).join(" · ");
  return `${s.name} ${detail}`;
}

const resets = (p: QuotaPart, now: number): string => (p.resetsAt ? ` (${t("statusbar.quota.resets_in", { time: until(p.resetsAt, now) })})` : "");

// The accessible name and tooltip: both percentages and countdowns, the level in
// words, where the number came from and when it was read.
export function quotaLabel(s: QuotaSegment, now: number): string {
  if (s.state === "nodata") return `${t("statusbar.quota.label_none", { name: s.name })}. ${s.note}`;
  const detail = [
    s.fiveHour && `${part(s.fiveHour, t("statusbar.quota.five_hour"))}${resets(s.fiveHour, now)}`,
    s.week && `${part(s.week, t("statusbar.quota.week"))}${resets(s.week, now)}`,
  ]
    .filter(Boolean)
    .join(" · ");
  const head = s.level === "ok" ? t("statusbar.quota.label", { name: s.name, detail }) : t("statusbar.quota.label_level", { name: s.name, detail, level: t(s.level === "at" ? "statusbar.quota.at" : "statusbar.quota.near") });
  const asOf = s.asOf && Number.isFinite(Date.parse(s.asOf)) ? t("usage.as_of", { when: fmt.dateTime(s.asOf) }) : "";
  const source = [s.via && t("usage.connected_via", { via: s.via }), asOf].filter(Boolean).join(" · ");
  return source ? `${head}. ${source}` : head;
}
