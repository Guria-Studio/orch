import { useEffect, useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { CLISpend, CLIUsage } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { clusterLabel, clusterRings, concentric, RINGS_LEGEND, until, type Concentric, type Win } from "./usageRings";
import { budgetPct, cliName, costText, formatBudget, formatUSD, mergeSpend, sharesNote, spendRing, spendState, spendTitle, tokenLine, type Spend, type SpendRing } from "./usageSpend";

export { until };

// The usage panel: one card per connected AI CLI with how full its plan is.
// Where the numbers come from, per CLI, is in desktop/usage.go: codex's are
// read from its session log, claude's and muse's are the last ones orch saw
// while dispatching (/api/quota), the others expose none and say so.

export type Window = Win;
export type Quota = { backend: string; windows: Window[]; seen_at: string; disabled: boolean; reason?: string };

// Settings tells the panel to reread after a ring is switched on or off.
export const USAGE_PREFS_EVENT = "orch:usage-prefs";
// The Claude card's "Enable live usage" asks the app to open Settings > Usage.
export const OPEN_USAGE_SETTINGS_EVENT = "orch:open-usage-settings";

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

export type Card = {
  id: string;
  name: string;
  via: string;
  windows: Window[];
  asOf: string;
  note: string;
  live: string; // Claude's opt-in live read: "" n/a, "off", "ok", "unavailable"
  paused: string | null; // orch's `provider disable`, with its reason ("" if none)
  spend?: Spend; // a pay-per-token CLI's spend (usageSpend.ts): shown instead of quota
};

// The card of a spend CLI that the quota read did not list.
const spendCard = (s: Spend): Card => ({ id: s.cli, name: cliName(s.cli), via: "", windows: [], asOf: "", note: "", live: "", paused: null });

// One card per CLI that is detected and not switched off. Its windows are the
// newer of what the CLI left on disk (local) and what orch last saw (orch);
// a window already past its reset reads empty.
export function buildCards(local: CLIUsage[], orch: Quota[], now: number): Card[] {
  const byBackend = new Map(orch.map((q) => [q.backend, q]));
  return local
    .filter((c) => c.detected && !c.off)
    .map((c) => {
      const fromDisk: Window[] = (c.windows ?? []).map((w) => ({ window: w.window, utilization: w.utilization, resets_at: w.resets_at }));
      const o = byBackend.get(c.id);
      const useOrch = !!o && o.windows.length > 0 && (fromDisk.length === 0 || (Date.parse(o.seen_at) || 0) > (Date.parse(c.asOf) || 0));
      const windows = (useOrch ? o.windows : fromDisk).map((w) => (w.resets_at && w.resets_at * 1000 < now ? { ...w, utilization: 0 } : w));
      return {
        id: c.id,
        name: c.name,
        via: c.via,
        windows,
        asOf: useOrch ? o.seen_at : c.asOf,
        note: windows.length ? "" : c.note,
        live: c.live ?? "",
        paused: o?.disabled ? (o.reason ?? "") : null,
      };
    });
}

const LABEL: Record<string, string> = { five_hour: "5 hours", seven_day: "Week", seven_day_opus: "Week · opus", seven_day_sonnet: "Week · sonnet", session: "Session" };

export const windowLabel = (w: string) => LABEL[w] ?? w.replace(/_/g, " ");

// How old a reading is: "just now", "3m ago", "3h ago", "2d ago"; "" if unknown.
export function ago(iso: string, now: number): string {
  const t = Date.parse(iso);
  if (!iso || Number.isNaN(t)) return "";
  const s = Math.max(0, (now - t) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

// 5 hours and Week first, any other window after.
const ORDER = ["five_hour", "seven_day"];
const sortWindows = (ws: Window[]) => [...ws].sort((a, b) => (ORDER.indexOf(a.window) + 1 || 99) - (ORDER.indexOf(b.window) + 1 || 99));

const COLLAPSED_KEY = "orch.usage.collapsed";
const readCollapsed = () => {
  try {
    return localStorage.getItem(COLLAPSED_KEY) === "1";
  } catch {
    return false;
  }
};

// ponytail: rereads every minute; the numbers only move when a CLI runs.
// Each source is read on its own, so one failing leaves the others.
export function Usage({ projectIds }: { projectIds: string[] }) {
  const [cards, setCards] = useState<Card[]>([]);
  const [collapsed, setCollapsed] = useState(readCollapsed);
  const ids = projectIds.join("\n");
  useEffect(() => {
    let cancelled = false;
    const read = async () => {
      const [local, spend, lists] = await Promise.all([
        Projects.CLIUsage().then((l) => l ?? [], () => [] as CLIUsage[]),
        Projects.UsageSpend().then((l) => l ?? [], () => [] as CLISpend[]),
        Promise.all(
          ids
            .split("\n")
            .filter(Boolean)
            .map((id) =>
              fetch(`/p/${encodeURIComponent(id)}/api/quota`)
                .then((r) => (r.ok ? (r.json() as Promise<{ providers?: Quota[] }>) : null))
                .then((b) => b?.providers ?? [])
                .catch(() => [] as Quota[]),
            ),
        ),
      ]);
      if (!cancelled) setCards(mergeSpend(buildCards(local, mergeQuotas(lists, Date.now()), Date.now()), spend, spendCard));
    };
    void read();
    const timer = window.setInterval(read, 60_000);
    const again = () => void read();
    window.addEventListener(USAGE_PREFS_EVENT, again);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
      window.removeEventListener(USAGE_PREFS_EVENT, again);
    };
  }, [ids]);

  if (cards.length === 0) return null;
  const now = Date.now();
  const toggle = () => {
    const next = !collapsed;
    setCollapsed(next);
    try {
      localStorage.setItem(COLLAPSED_KEY, next ? "1" : "0");
    } catch {
      /* private window: just not remembered */
    }
  };
  return (
    <section aria-label="CLI usage" className="mx-2 mb-2 flex max-h-[45%] min-h-0 shrink-0 flex-col rounded-lg border border-line bg-white/[0.03]">
      <button type="button" onClick={toggle} aria-expanded={!collapsed} className="flex h-7 shrink-0 items-center gap-1 px-2 text-xs font-semibold text-muted-fg/80 hover:text-fg">
        {collapsed ? <ChevronRight className="size-3.5" /> : <ChevronDown className="size-3.5" />}
        Usage
        {collapsed && <MiniRings cards={cards} now={now} />}
      </button>
      {!collapsed && (
        <ul className="min-h-0 space-y-1.5 overflow-y-auto px-2 pb-2">
          {cards.map((c) => (
            <CardRow key={c.id} card={c} now={now} cardIds={cards.map((x) => x.id)} />
          ))}
        </ul>
      )}
    </section>
  );
}

// The folded panel: no text, one icon per CLI. The icon is two concentric
// rings, the 5-hour window inside and the week around it; the numbers are in
// the tooltip and the accessible name, with a line saying which ring is which.
function MiniRings({ cards, now }: { cards: Card[]; now: number }) {
  return (
    <span className="ml-auto flex items-center gap-2">
      {cards.map((c) => {
        const label = c.spend ? spendTitle(c.name, c.spend) : clusterLabel(c.name, true, c.windows, now);
        return (
          <span key={c.id} role="img" aria-label={label} title={label} className="flex items-center">
            {c.spend ? <SpendIcon g={spendRing(c.spend, 22)} /> : <RingsIcon g={concentric({ detected: true, windows: c.windows }, 22, now)} />}
          </span>
        );
      })}
    </span>
  );
}

// One CLI's rings (geometry in usageRings.concentric). Each ring has a faint
// track and an arc from the top, green, amber from 70%, red from 90%. No data
// is a faint ring with a dot; not detected, a dashed one. Nothing animates.
function RingsIcon({ g }: { g: Concentric }) {
  const { size, mid, placeholder: p } = g;
  return (
    <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="shrink-0" aria-hidden>
      {p && <circle cx={mid} cy={mid} r={p.r} fill="none" stroke="currentColor" strokeWidth={p.stroke} strokeDasharray={p.dashed ? "2 3" : undefined} className="text-line-strong" />}
      {p && p.dot > 0 && <circle cx={mid} cy={mid} r={p.dot} fill="currentColor" className="text-muted-fg" />}
      {(["outer", "inner"] as const).map((slot) => {
        const r = g[slot];
        if (!r) return null;
        return (
          <g key={slot}>
            <circle cx={mid} cy={mid} r={r.r} fill="none" stroke="currentColor" strokeWidth={r.stroke} className="text-line-strong" />
            {r.filled && <circle cx={mid} cy={mid} r={r.r} fill="none" stroke={r.color} strokeWidth={r.stroke} strokeLinecap="round" strokeDasharray={r.dash} transform={`rotate(-90 ${mid} ${mid})`} />}
          </g>
        );
      })}
    </svg>
  );
}

// A spend CLI's ring (geometry in usageSpend.spendRing): the week against its
// budget, an empty ring without one, a "$" in both so it never reads as quota.
// A CLI that only uses another's subscription has a faint ring with "↗"; one
// that could not be read, "!"; no login and no usage, the faint ring and dot.
function SpendIcon({ g }: { g: SpendRing }) {
  const { size, mid, ring, placeholder: p } = g;
  return (
    <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="shrink-0" aria-hidden>
      {p && <circle cx={mid} cy={mid} r={p.r} fill="none" stroke="currentColor" strokeWidth={p.stroke} className="text-line-strong" />}
      {p && p.dot > 0 && <circle cx={mid} cy={mid} r={p.dot} fill="currentColor" className="text-muted-fg" />}
      {ring && <circle cx={mid} cy={mid} r={ring.r} fill="none" stroke="currentColor" strokeWidth={ring.stroke} className="text-line-strong" />}
      {ring?.filled && <circle cx={mid} cy={mid} r={ring.r} fill="none" stroke={ring.color} strokeWidth={ring.stroke} strokeLinecap="round" strokeDasharray={ring.dash} transform={`rotate(-90 ${mid} ${mid})`} />}
      {g.mark && (
        <text x={mid} y={mid} textAnchor="middle" dominantBaseline="central" fontSize={Math.round(size * 0.42)} fontWeight={600} fill={g.markColor || "currentColor"} className={g.markColor ? undefined : "text-muted-fg"}>
          {g.mark}
        </text>
      )}
    </svg>
  );
}

// Takes the focus (and the eye) to another CLI's card: a shared subscription's.
const showCard = (id: string) => {
  const el = document.getElementById(`usage-card-${id}`);
  el?.scrollIntoView({ block: "nearest", behavior: "smooth" });
  el?.focus({ preventScroll: true });
};

const Tag = ({ children }: { children: string }) => <span className="rounded border border-line-strong px-1 text-[9px] leading-[14px] text-muted-fg uppercase">{children}</span>;

// A spend CLI's card: today and the trailing week (cost and tokens), the
// budget bar, its flags, a shared subscription and how old the last message is.
function SpendBody({ s, now, cardIds }: { s: Spend; now: number; cardIds: string[] }) {
  const state = spendState(s);
  const note = sharesNote(s);
  const pct = budgetPct(s);
  const fresh = ago(s.lastAt, now);
  const priced = state === "budget" || state === "spend";
  const row = (label: string, t: Spend["today"]) => (
    <div key={label} className="mt-0.5 text-[11px] tabular-nums">
      <div className="flex items-baseline gap-1.5">
        <span className="text-muted-fg">{label}</span>
        {priced && <span className="font-medium">{costText(t, s.costKnown)}</span>}
      </div>
      <div className="truncate text-[10px] text-muted-fg">{tokenLine(t)}</div>
    </div>
  );
  return (
    <>
      {(s.estimated || s.partial) && priced && (
        <div className="mt-0.5 flex gap-1">
          {s.estimated && <Tag>estimated</Tag>}
          {s.partial && <Tag>partial</Tag>}
        </div>
      )}
      {state === "error" && <p className="text-[11px] leading-snug text-red-400/90 select-text">Couldn't read usage: {s.error}</p>}
      {state === "nodata" && <p className="text-[11px] leading-snug text-muted-fg">No usage this week.</p>}
      {note && (
        <p className={`text-[11px] leading-snug ${priced ? "text-muted-fg/80" : "text-muted-fg"}`}>
          {note.text}
          {note.ids
            .filter((id) => cardIds.includes(id))
            .map((id) => (
              <button key={id} type="button" onClick={() => showCard(id)} className="ml-1 text-accent-soft underline-offset-2 hover:underline">
                see {cliName(id)}
              </button>
            ))}
        </p>
      )}
      {priced && [row("Today", s.today), row("Week (7 days)", s.week)]}
      {state === "shared" && s.week.tokensIn + s.week.tokensOut + s.week.tokensCache > 0 && row("Week (7 days)", s.week)}
      {priced && pct !== null && s.budget && (
        <div className="mt-1 text-[11px] tabular-nums">
          <div className="text-muted-fg">
            {formatUSD(s.week.cost)} of {formatBudget(s.budget.weekly)} this week
          </div>
          <div className="mt-0.5 h-1 overflow-hidden rounded-full bg-line-strong">
            <div className="h-full rounded-full" style={{ width: `${Math.min(100, pct)}%`, background: pct >= 90 ? "#ef4444" : pct >= 70 ? "#eab308" : "#22c55e" }} />
          </div>
        </div>
      )}
      {priced && (!s.costKnown || s.unpricedModels.length > 0) && (
        <p className="mt-0.5 text-[10px] leading-snug text-muted-fg select-text">Tokens not priced{s.unpricedModels.length ? `: ${s.unpricedModels.join(", ")}` : ""}</p>
      )}
      {s.error && state !== "error" && <p className="mt-0.5 text-[10px] leading-snug text-red-400/90 select-text">Couldn't read all usage: {s.error}</p>}
      {fresh && <div className="mt-0.5 text-[10px] text-muted-fg/70">last activity {fresh}</div>}
    </>
  );
}

function CardRow({ card, now, cardIds }: { card: Card; now: number; cardIds: string[] }) {
  const asOf = card.asOf ? new Date(card.asOf).toLocaleString() : "";
  const fresh = ago(card.asOf, now);
  const legend = clusterRings(card.windows).length === 2 ? RINGS_LEGEND : "";
  const title = card.spend ? spendTitle(card.name, card.spend) : [card.name, `connected via ${card.via}`, asOf && `as of ${asOf}`, legend].filter(Boolean).join("\n");
  return (
    <li id={`usage-card-${card.id}`} tabIndex={-1} className={`flex gap-2.5 rounded-md bg-white/[0.04] p-2 outline-none focus:ring-1 focus:ring-accent/60 ${card.paused !== null ? "opacity-60" : ""}`} title={title}>
      {card.spend ? <SpendIcon g={spendRing(card.spend, 44)} /> : <RingsIcon g={concentric({ detected: true, windows: card.windows }, 44, now)} />}
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline gap-1.5">
          <span className="truncate text-[13px] font-semibold">{card.name}</span>
          {card.paused !== null && <span className="text-[10px] text-yellow-400">paused{card.paused ? `: ${card.paused}` : ""}</span>}
        </div>
        {card.spend ? (
          <SpendBody s={card.spend} now={now} cardIds={cardIds} />
        ) : card.windows.length === 0 ? (
          <>
            <p className="text-[11px] leading-snug text-muted-fg">{card.live === "unavailable" ? "Live usage unavailable. Sign in with `claude`, then it retries." : card.note || "No quota data."}</p>
            {card.live === "off" && (
              <button type="button" onClick={() => window.dispatchEvent(new Event(OPEN_USAGE_SETTINGS_EVENT))} className="mt-1 rounded border border-line px-1.5 py-0.5 text-[11px] font-medium hover:bg-white/[0.06]">
                Enable live usage
              </button>
            )}
          </>
        ) : (
          <>
            {sortWindows(card.windows).map((w) => (
              <div key={w.window} className="mt-0.5 text-[11px] tabular-nums">
                <div className="flex items-baseline gap-1.5">
                  <span className="text-muted-fg">{windowLabel(w.window)}</span>
                  <span className="font-medium">{Math.round(w.utilization * 100)}%</span>
                  {w.resets_at ? <span className="ml-auto truncate text-muted-fg">resets in {until(w.resets_at, now)}</span> : null}
                </div>
                <div className="mt-0.5 h-1 overflow-hidden rounded-full bg-line-strong">
                  <div className="h-full rounded-full" style={{ width: `${Math.min(100, Math.round(w.utilization * 100))}%`, background: w.utilization >= 0.9 ? "#ef4444" : w.utilization >= 0.7 ? "#eab308" : "#22c55e" }} />
                </div>
              </div>
            ))}
            {fresh && <div className="mt-0.5 text-[10px] text-muted-fg/70">updated {fresh}</div>}
          </>
        )}
      </div>
    </li>
  );
}
