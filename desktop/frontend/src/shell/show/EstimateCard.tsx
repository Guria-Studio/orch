import { useMemo, type ReactNode } from "react";
import { Play, SlidersHorizontal } from "lucide-react";
import { fmt, useT, type MessageKey } from "../../i18n";
import { readEstimate } from "../../show";
import type { BodyProps } from "./bodies";
import { useShowActions } from "./actions";

const CONFIDENCE: Record<string, MessageKey> = {
  none: "show.estimate.confidence.none",
  low: "show.estimate.confidence.low",
  medium: "show.estimate.confidence.medium",
  high: "show.estimate.confidence.high",
};

// The Estimate component (PRD FR-15..FR-17): `orch estimate`'s figures for
// the agent's selector — tasks, cost and wall time, the cost per provider
// (each value written, the bar only beside it), the confidence as a word with
// the past attempts it rests on, and the backlog a run skips. No range (D8).
// Run opens the project's run panel, which asks before anything starts (D9);
// it is off while a run is going or the server is offline, and says why.
// Adjust puts a follow-up in the composer and sends nothing.
export function EstimateCard({ shown }: BodyProps) {
  const t = useT();
  const actions = useShowActions();
  const { estimate: e, running, only, max_tasks } = useMemo(() => readEstimate(shown.data), [shown.data]);
  const providers = Object.entries(e.cost_by_backend).sort(([a, x], [b, y]) => y - x || a.localeCompare(b));
  const top = providers.length ? Math.max(...providers.map(([, v]) => v)) : 0;
  const nothing = e.tasks.length === 0;
  const why = running ? t("show.run.going") : actions.blocked;
  const runOff = !!why || nothing || !actions.root;
  const selector = [only && t("show.estimate.only", { glob: only }), max_tasks && t("show.estimate.max_tasks", { count: fmt.number(max_tasks) })].filter(Boolean).join(" · ");
  const btn = "inline-flex items-center gap-1.5 rounded-md border px-3 py-1 text-xs font-medium disabled:cursor-not-allowed disabled:opacity-60";
  return (
    <div className="space-y-2.5">
      {selector && <div className="text-2xs text-muted-fg">{selector}</div>}
      {nothing ? (
        <div className="text-xs text-muted-fg">{t("show.estimate.nothing")}</div>
      ) : (
        <dl className="grid grid-cols-3 gap-2">
          <Figure label={t("show.estimate.tasks_label")}>{t("show.estimate.tasks", { count: fmt.number(e.tasks.length) })}</Figure>
          <Figure label={t("show.estimate.cost")}>{fmt.usd(e.cost_usd)}</Figure>
          <Figure label={t("show.estimate.wall")} note={t("show.estimate.slots", { count: fmt.number(e.slots) })}>
            {fmt.duration(e.wall_s * 1000) ?? "—"}
          </Figure>
        </dl>
      )}
      {providers.length > 0 && (
        <div>
          <div id={`${shown.id}-providers`} className="mb-1 text-2xs text-muted-fg">
            {t("show.estimate.by_provider")}
          </div>
          <ul aria-labelledby={`${shown.id}-providers`} className="space-y-1">
            {providers.map(([name, cost]) => (
              <li key={name} className="grid grid-cols-[minmax(5rem,auto)_1fr_auto] items-center gap-2 text-xs">
                <span className="truncate">{name}</span>
                <span aria-hidden className="h-1.5 rounded-full bg-muted">
                  <span className="block h-full rounded-full bg-accent" style={{ width: `${top > 0 ? Math.max(2, (cost / top) * 100) : 0}%` }} />
                </span>
                <span className="text-right tabular-nums">{fmt.usd(cost)}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
      <div className="text-2xs text-muted-fg">
        {t("show.estimate.confidence", { level: t(CONFIDENCE[e.confidence] ?? "show.estimate.confidence.none") })}
        {e.past_attempts > 0 && <> · {t("show.estimate.past", { count: fmt.number(e.past_attempts) })}</>}
      </div>
      {e.backlog.length > 0 && (
        <div className="text-2xs text-muted-fg">{t("show.estimate.backlog", { count: fmt.number(e.backlog.length), ids: e.backlog.join(", ") })}</div>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          disabled={runOff}
          title={why || undefined}
          aria-describedby={why ? `${shown.id}-why` : undefined}
          onClick={() => !runOff && actions.runRequest(actions.root)}
          className={`${btn} border-accent bg-accent/10 hover:bg-accent/20 disabled:hover:bg-accent/10`}
        >
          <Play aria-hidden className="size-3.5" />
          {t("show.run")}
        </button>
        <button type="button" onClick={() => actions.draft(t("show.adjust.draft"))} className={`${btn} border-line-strong hover:bg-muted`}>
          <SlidersHorizontal aria-hidden className="size-3.5" />
          {t("show.adjust")}
        </button>
        {why && (
          <span id={`${shown.id}-why`} className="text-2xs text-muted-fg">
            {why}
          </span>
        )}
      </div>
    </div>
  );
}

function Figure({ label, note, children }: { label: string; note?: string; children: ReactNode }) {
  return (
    <div className="rounded-md border border-line px-2.5 py-1.5">
      <dt className="text-2xs text-muted-fg">{label}</dt>
      <dd className="text-sm font-medium tabular-nums">{children}</dd>
      {note && <dd className="text-2xs text-muted-fg">{note}</dd>}
    </div>
  );
}
