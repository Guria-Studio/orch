import { t } from "../../i18n";
import { spendLabel, spendSummary } from "../../statusBarSpend";
import type { UsageSnapshot } from "../../usageStore";
import type { FooterActions } from "../StatusBar";

const COLOR = { ok: "", near: "text-yellow-400", at: "text-red-400" } as const;

// What the footer says about spend: today's and this week's against the
// budget, in the level's colour with its words in the accessible name.
export function SpendItem({ spend, actions }: { spend: UsageSnapshot["spend"]; actions: FooterActions }) {
  const summary = spendSummary(spend);
  if (!summary) return null;
  const text = spendLabel(summary);
  const detail = summary.error ?? (summary.level === "ok" ? text : `${text}, ${t(summary.level === "at" ? "statusbar.quota.at" : "statusbar.quota.near")}`);
  const label = t("statusbar.spend.label", { detail });
  return (
    <button
      type="button"
      aria-label={label}
      title={summary.error ?? label}
      onClick={() => actions.revealUsage(summary.revealCli)}
      className={`shrink-0 rounded px-1 whitespace-nowrap hover:bg-white/[0.06] hover:text-fg ${COLOR[summary.level]}`}
    >
      {text}
    </button>
  );
}
