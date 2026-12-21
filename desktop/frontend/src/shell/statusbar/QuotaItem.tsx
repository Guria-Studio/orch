import { quotaLabel, quotaSegments, quotaText } from "../../statusBarQuota";
import type { Card } from "../Usage";
import type { FooterActions } from "../StatusBar";

const COLOR = { ok: "", near: "text-yellow-400", at: "text-red-400" } as const;

// One button per CLI, fullest first: "Codex 40% 5h · 12% wk". Compact keeps the
// fullest and says how many it left out.
export function QuotaItem({ cards, now, compact, actions }: { cards: Card[]; now: number; compact: boolean; actions: FooterActions }) {
  const all = quotaSegments(cards, now);
  if (all.length === 0) return null;
  const shown = compact ? all.slice(0, 1) : all;
  const hidden = all.length - shown.length;
  return (
    <>
      {shown.map((s) => {
        const label = quotaLabel(s, now);
        return (
          <button key={s.cli} type="button" aria-label={label} title={label} onClick={() => actions.revealUsage(s.cli)} className={`shrink-0 rounded px-1 whitespace-nowrap hover:bg-white/[0.06] hover:text-fg ${COLOR[s.level]}`}>
            {quotaText(s)}
          </button>
        );
      })}
      {hidden > 0 && <span className="shrink-0 px-1 text-muted-fg">+{hidden}</span>}
    </>
  );
}
