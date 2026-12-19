import { fmt, t } from "../../i18n";
import { level } from "../../statusBar";
import type { Card } from "../Usage";
import type { FooterActions } from "../StatusBar";

const COLOR = { ok: "", near: "text-yellow-400", at: "text-red-400" } as const;

// The first card that reports a window, as the footer says it:
// "Codex 40% 5h · 12% wk". A placeholder for F15.2's segments; the props are final.
export function QuotaItem({ cards, now, compact, actions }: { cards: Card[]; now: number; compact: boolean; actions: FooterActions }) {
  void now;
  void compact;
  const card = cards.find((c) => c.windows.length > 0);
  if (!card) return null;
  const five = card.windows.find((w) => w.window === "five_hour");
  const week = card.windows.find((w) => w.window === "seven_day");
  if (!five && !week) return null;
  const pct = (w?: { utilization: number }) => (w ? Math.round(w.utilization * 100) : null);
  const f = pct(five);
  const k = pct(week);
  const part = (v: number | null, unit: string) => (v === null ? null : `${fmt.percent(v / 100)} ${unit}`);
  const text = [part(f, t("statusbar.quota.five_hour")), part(k, t("statusbar.quota.week"))].filter(Boolean).join(" · ");
  const worst = level(Math.max(f ?? 0, k ?? 0));
  const detail = text;
  const label = worst === "ok" ? t("statusbar.quota.label", { name: card.name, detail }) : t("statusbar.quota.label_level", { name: card.name, detail, level: t(worst === "at" ? "statusbar.quota.at" : "statusbar.quota.near") });
  return (
    <button type="button" aria-label={label} title={label} onClick={() => actions.revealUsage(card.id)} className={`shrink-0 rounded px-1 whitespace-nowrap hover:bg-white/[0.06] hover:text-fg ${COLOR[worst]}`}>
      {card.name} {text}
    </button>
  );
}
