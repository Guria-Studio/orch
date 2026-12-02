import { useEffect, useState } from "react";

// How full each CLI's subscription is, as the CLI itself last reported it to
// orch (/api/quota: claude's 5-hour and weekly windows today). One ring per
// backend in the sidebar's footer; the fullest window fills it.

export type Window = { window: string; utilization: number; resets_at: number };
export type Quota = { backend: string; windows: Window[]; seen_at: string; disabled: boolean; reason?: string };

// The newest report per backend across projects; a window whose reset has
// passed since it was reported is empty again.
export function mergeQuotas(lists: Quota[][], now: number): Quota[] {
  const latest = new Map<string, Quota>();
  for (const q of lists.flat()) {
    const prev = latest.get(q.backend);
    if (!prev || (Date.parse(q.seen_at) || 0) > (Date.parse(prev.seen_at) || 0)) latest.set(q.backend, { ...q, disabled: q.disabled || !!prev?.disabled });
    else if (q.disabled) prev.disabled = true;
  }
  return [...latest.values()]
    .map((q) => ({ ...q, windows: q.windows.map((w) => (w.resets_at && w.resets_at * 1000 < now ? { ...w, utilization: 0 } : w)) }))
    .sort((a, b) => a.backend.localeCompare(b.backend));
}

const LABEL: Record<string, string> = { five_hour: "5h", seven_day: "week", seven_day_opus: "week · opus", seven_day_sonnet: "week · sonnet" };

function until(resetsAt: number, now: number): string {
  const s = Math.max(0, resetsAt - now / 1000);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`;
}

// ponytail: polls every minute; the report only moves when orch dispatches.
export function Usage({ projectIds }: { projectIds: string[] }) {
  const [quotas, setQuotas] = useState<Quota[]>([]);
  const ids = projectIds.join("\n");
  useEffect(() => {
    let cancelled = false;
    const read = async () => {
      const lists = await Promise.all(
        ids
          .split("\n")
          .filter(Boolean)
          .map((id) =>
            fetch(`/p/${encodeURIComponent(id)}/api/quota`)
              .then((r) => (r.ok ? (r.json() as Promise<{ providers?: Quota[] }>) : null))
              .then((b) => b?.providers ?? [])
              .catch(() => [] as Quota[]),
          ),
      );
      if (!cancelled) setQuotas(mergeQuotas(lists, Date.now()));
    };
    void read();
    const timer = window.setInterval(read, 60_000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [ids]);

  if (quotas.length === 0) return null;
  const now = Date.now();
  return (
    <div className="flex items-center gap-2.5">
      {quotas.map((q) => {
        const top = q.windows.reduce<Window | null>((a, w) => (!a || w.utilization > a.utilization ? w : a), null);
        const pct = Math.round((top?.utilization ?? 0) * 100);
        const lines = [
          q.backend + (q.disabled ? ` · off${q.reason ? `: ${q.reason}` : ""}` : ""),
          ...q.windows.map((w) => `${LABEL[w.window] ?? w.window.replace(/_/g, " ")}: ${Math.round(w.utilization * 100)}%${w.resets_at ? ` · resets in ${until(w.resets_at, now)}` : ""}`),
          q.seen_at ? `as of ${new Date(q.seen_at).toLocaleString()}` : "",
        ].filter(Boolean);
        return (
          <div key={q.backend} title={lines.join("\n")} aria-label={lines.join(", ")} className={`flex items-center gap-1 ${q.disabled ? "opacity-40" : ""}`}>
            <Ring pct={top ? pct : -1} letter={q.backend[0]?.toUpperCase() ?? "?"} />
            <span className="text-[10px] tabular-nums text-muted-fg">{top ? `${pct}%` : "—"}</span>
          </div>
        );
      })}
    </div>
  );
}

// A 20px ring: green, then amber from 70%, red from 90%; -1 is unknown.
function Ring({ pct, letter }: { pct: number; letter: string }) {
  const r = 8;
  const c = 2 * Math.PI * r;
  const color = pct >= 90 ? "#ef4444" : pct >= 70 ? "#eab308" : "#22c55e";
  return (
    <svg width="20" height="20" viewBox="0 0 20 20" className="shrink-0" aria-hidden>
      <circle cx="10" cy="10" r={r} fill="none" stroke="currentColor" strokeWidth="2" className="text-line-strong" />
      {pct > 0 && (
        <circle cx="10" cy="10" r={r} fill="none" stroke={color} strokeWidth="2" strokeLinecap="round" strokeDasharray={`${(Math.min(pct, 100) / 100) * c} ${c}`} transform="rotate(-90 10 10)" />
      )}
      <text x="10" y="10" textAnchor="middle" dominantBaseline="central" fontSize="8" fontWeight="600" fill="currentColor" className="text-fg/70">
        {letter}
      </text>
    </svg>
  );
}
