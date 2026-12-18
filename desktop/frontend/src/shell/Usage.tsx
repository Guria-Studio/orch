import { useEffect, useRef, useState, type ReactNode } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { projectBase } from "../api";
import type { CLISpend, CLIUsage } from "../models";
import { arc, clusterRings, concentric, ringColor, ringsLegend, until, type Concentric, type Win } from "./usageRings";
import { budgetPct, cliName, costText, formatBudget, formatUSD, mergeSpend, sharesNote, spendErrorText, spendRing, spendState, spendTitle, tokenLine, type Spend, type SpendRing } from "./usageSpend";
import { ranked, summary, summaryLabel, type Ranked } from "./usageSummary";
import { usePopover } from "./usePopover";
import { AgentLogo } from "./AgentPicker";
import { codedText } from "../coded";
import { fmt, t, useT } from "../i18n";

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
  noteCode?: string; // says note for the page to translate (desktop/usage.go)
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
        noteCode: windows.length ? "" : (c.noteCode ?? ""),
        live: c.live ?? "",
        paused: o?.disabled ? (o.reason ?? "") : null,
      };
    });
}

// A quota window's name; a model after the week ("Week · opus") stays as is.
export function windowLabel(w: string): string {
  if (w === "five_hour") return t("usage.window.five_hour");
  if (w === "seven_day") return t("usage.window.week");
  if (w === "session") return t("usage.window.session");
  if (w.startsWith("seven_day_")) return `${t("usage.window.week")} · ${w.slice("seven_day_".length).replace(/_/g, " ")}`;
  return w.replace(/_/g, " ");
}

// How old a reading is: "just now", "3m ago", "3h ago", "2d ago" (es "hace
// 3 min", pt "há 3 h"); "" if unknown. A time ahead of now reads "just now".
export function ago(iso: string, now: number): string {
  const at = Date.parse(iso);
  if (!iso || Number.isNaN(at)) return "";
  if (now - at < 60_000) return t("usage.just_now");
  return fmt.relative(at, now);
}

// A card's note by its code, else as Go wrote it, else "No quota data."
export const cardNote = (c: Pick<Card, "note" | "noteCode">): string => (c.note ? codedText(c.noteCode, null, c.note) : t("usage.no_quota"));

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
  const t = useT();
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
              fetch(`${projectBase({ project_id: id })}/api/quota`)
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
  const rows = ranked(cards, now);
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
    <section aria-label={t("usage.panel_label")} className="mx-2 mb-2 flex max-h-[45%] min-h-0 shrink-0 flex-col rounded-lg border border-line bg-white/[0.03]">
      <div className="relative flex shrink-0 items-center pr-1">
        <button type="button" onClick={toggle} aria-expanded={!collapsed} className="flex min-h-7 flex-1 items-center gap-1 self-stretch px-2 py-[3px] text-xs font-semibold text-muted-fg/80 hover:text-fg">
          {collapsed ? <ChevronRight className="size-3.5" /> : <ChevronDown className="size-3.5" />}
          {/* Folded, the summary ring carries it: the label stays only as the button's name. */}
          <span className={collapsed ? "sr-only" : undefined}>{t("usage.title")}</span>
        </button>
        {collapsed && <SummaryRing cards={cards} now={now} />}
      </div>
      {!collapsed && (
        <ul className="min-h-0 space-y-1.5 overflow-y-auto px-2 pb-2">
          {rows.map((r) => (
            <CardRow key={r.card.id} card={r.card} dim={r.dim} now={now} cardIds={cards.map((x) => x.id)} />
          ))}
        </ul>
      )}
    </section>
  );
}

// The folded panel: one ring whatever the number of CLIs, the CLI closest
// to its limit (usageSummary.summary) with its mark inside and "+N" for the
// others. A click (or Enter) opens the list of every CLI, fullest first; the
// focus goes to the list and Escape brings it back to the ring.
function SummaryRing({ cards, now }: { cards: Card[]; now: number }) {
  const t = useT();
  const { open, setOpen, ref } = usePopover();
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    list.current?.focus();
    const esc = (e: KeyboardEvent) => e.key === "Escape" && button.current?.focus();
    window.addEventListener("keydown", esc, true);
    return () => window.removeEventListener("keydown", esc, true);
  }, [open]);
  const s = summary(cards, now);
  if (!s) return null;
  const label = summaryLabel(s);
  const size = 22;
  const stroke = 2.5;
  const r = size / 2 - stroke / 2;
  const pct = s.top.pct ?? 0;
  return (
    <div ref={ref} className="flex items-center">
      <button
        ref={button}
        type="button"
        aria-label={label}
        title={label}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="flex items-center gap-1 rounded-md px-1 py-0.5 text-muted-fg hover:bg-white/[0.06] hover:text-fg aria-expanded:bg-white/10 aria-expanded:text-fg"
      >
        <span className="relative inline-flex shrink-0 items-center justify-center" style={{ width: size, height: size }}>
          <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="absolute inset-0" aria-hidden>
            <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="currentColor" strokeWidth={stroke} className="text-line-strong" />
            <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke={pct > 0 ? ringColor(pct) : "none"} strokeWidth={stroke} strokeLinecap="round" strokeDasharray={arc(pct, r)} transform={`rotate(-90 ${size / 2} ${size / 2})`} />
          </svg>
          <span aria-hidden className={s.top.dim ? "opacity-60" : undefined}>
            <AgentLogo id={s.top.card.id} className="size-[11px]" />
          </span>
        </span>
        {s.others > 0 && (
          <span aria-hidden className="rounded-full bg-white/[0.08] px-1 text-[10px] leading-[14px] font-semibold tabular-nums">
            +{s.others}
          </span>
        )}
      </button>
      {open && (
        <div ref={list} role="dialog" aria-label={t("usage.panel_label")} tabIndex={-1} className="absolute right-0 bottom-full left-0 z-40 mb-1 rounded-lg border border-line-strong bg-sidebar p-1 shadow-xl shadow-black/40 outline-none">
          <ul className="max-h-80 overflow-y-auto">
            {ranked(cards, now).map((row) => (
              <SummaryRow key={row.card.id} row={row} now={now} />
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

// One CLI in the summary's list: its mark, name, number and reset.
function SummaryRow({ row, now }: { row: Ranked; now: number }) {
  const t = useT();
  const { card, reading: r } = row;
  let value: string;
  let reset = "";
  if (r.kind === "quota") {
    value = fmt.percent(r.pct / 100);
    if (r.resetsAt && r.resetsAt * 1000 > now) reset = t("usage.resets_in", { time: until(r.resetsAt, now) });
  } else if (r.kind === "spend" && card.spend) {
    const week = costText(card.spend.week, card.spend.costKnown);
    if (r.state === "error") value = t("usage.summary.unreadable");
    else if (r.state === "nodata") value = t("usage.summary.no_data");
    else if (r.state === "shared") value = sharesNote(card.spend)?.text ?? t("usage.summary.no_data");
    else if (r.pct !== null) value = `${fmt.percent(r.pct / 100)} · ${week}`;
    else value = t("usage.summary.week_cost", { cost: week });
  } else value = t("usage.summary.no_data");
  return (
    <li data-cli={card.id} className={`flex items-center gap-2 rounded-md px-2 py-1 text-xs ${row.dim ? "opacity-50" : ""}`}>
      <span aria-hidden className="inline-flex">
        <AgentLogo id={card.id} className="size-3.5" />
      </span>
      <span className="min-w-0 flex-1 truncate font-medium">
        {card.name}
        {card.paused !== null && <span className="ml-1 text-[10px] font-normal text-yellow-400">{t("usage.paused")}</span>}
      </span>
      <span className="flex max-w-[55%] shrink-0 flex-col items-end tabular-nums">
        <span className="max-w-full truncate font-medium" title={value} style={row.pct !== null ? { color: ringColor(row.pct) } : undefined}>
          {value}
        </span>
        {reset && <span className="text-[10px] text-muted-fg">{reset}</span>}
      </span>
    </li>
  );
}

// One CLI's rings (geometry in usageRings.concentric), its mark in the middle.
// Each ring has a faint track and an arc from the top, green, amber from 70%,
// red from 90%. No data is a faint ring; not detected, a dashed one. Nothing
// animates.
function RingsIcon({ g, center }: { g: Concentric; center: ReactNode }) {
  const { size, mid, placeholder: p } = g;
  return (
    <Centered size={size} center={center}>
      <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="shrink-0" aria-hidden>
        {p && <circle cx={mid} cy={mid} r={p.r} fill="none" stroke="currentColor" strokeWidth={p.stroke} strokeDasharray={p.dashed ? "2 3" : undefined} className="text-line-strong" />}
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
    </Centered>
  );
}

// A ring icon with the CLI's mark in its middle.
function Centered({ size, center, children }: { size: number; center: ReactNode; children: ReactNode }) {
  return (
    <span className="relative inline-flex shrink-0 items-center justify-center" style={{ width: size, height: size }}>
      <span className="absolute inset-0">{children}</span>
      <span aria-hidden className="relative inline-flex">
        {center}
      </span>
    </span>
  );
}

// A spend CLI's ring (geometry in usageSpend.spendRing): the week against its
// budget, an empty ring without one, a faint ring for a CLI that only uses
// another's subscription or has no usage, a red one for one that could not be
// read. Its middle is the CLI's mark, as on a quota card: the card says in
// words that it is spend. (The folded rings used to put spendRing's "$", "↗"
// or "!" there instead, which at 22px read as stray glyphs.)
function SpendIcon({ g, center }: { g: SpendRing; center: ReactNode }) {
  const { size, mid, ring, placeholder: p } = g;
  return (
    <Centered size={size} center={center}>
      <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} className="shrink-0" aria-hidden>
        {p && <circle cx={mid} cy={mid} r={p.r} fill="none" stroke="currentColor" strokeWidth={p.stroke} className={g.state === "error" ? "text-red-400/70" : "text-line-strong"} />}
        {ring && <circle cx={mid} cy={mid} r={ring.r} fill="none" stroke="currentColor" strokeWidth={ring.stroke} className="text-line-strong" />}
        {ring?.filled && <circle cx={mid} cy={mid} r={ring.r} fill="none" stroke={ring.color} strokeWidth={ring.stroke} strokeLinecap="round" strokeDasharray={ring.dash} transform={`rotate(-90 ${mid} ${mid})`} />}
      </svg>
    </Centered>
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
  const t = useT();
  const error = spendErrorText(s);
  const state = spendState(s);
  const note = sharesNote(s);
  const pct = budgetPct(s);
  const fresh = ago(s.lastAt, now);
  const priced = state === "budget" || state === "spend";
  const row = (label: string, totals: Spend["today"]) => (
    <div key={label} className="mt-0.5 text-[11px] tabular-nums">
      <div className="flex items-baseline gap-1.5">
        <span className="text-muted-fg">{label}</span>
        {priced && <span className="font-medium">{costText(totals, s.costKnown)}</span>}
      </div>
      <div className="truncate text-[10px] text-muted-fg">{tokenLine(totals)}</div>
    </div>
  );
  return (
    <>
      {(s.estimated || s.partial) && priced && (
        <div className="mt-0.5 flex gap-1">
          {s.estimated && <Tag>{t("usage.spend.tag_estimated")}</Tag>}
          {s.partial && <Tag>{t("usage.spend.tag_partial")}</Tag>}
        </div>
      )}
      {state === "error" && <p className="text-[11px] leading-snug text-red-400/90 select-text">{t("usage.spend.unreadable", { error })}</p>}
      {state === "nodata" && <p className="text-[11px] leading-snug text-muted-fg">{t("usage.spend.no_usage")}</p>}
      {note && (
        <p className={`text-[11px] leading-snug ${priced ? "text-muted-fg/80" : "text-muted-fg"}`}>
          {note.text}
          {note.ids
            .filter((id) => cardIds.includes(id))
            .map((id) => (
              <button key={id} type="button" onClick={() => showCard(id)} className="ml-1 text-accent-soft underline-offset-2 hover:underline">
                {t("usage.spend.see", { name: cliName(id) })}
              </button>
            ))}
        </p>
      )}
      {priced && [row(t("usage.spend.today"), s.today), row(t("usage.spend.week"), s.week)]}
      {state === "shared" && s.week.tokensIn + s.week.tokensOut + s.week.tokensCache > 0 && row(t("usage.spend.week"), s.week)}
      {priced && pct !== null && s.budget && (
        <div className="mt-1 text-[11px] tabular-nums">
          <div className="text-muted-fg">
            {t("usage.spend.of_budget", { spent: formatUSD(s.week.cost), budget: formatBudget(s.budget.weekly) })}
          </div>
          <div className="mt-0.5 h-1 overflow-hidden rounded-full bg-line-strong">
            <div className="h-full rounded-full" style={{ width: `${Math.min(100, pct)}%`, background: pct >= 90 ? "#ef4444" : pct >= 70 ? "#eab308" : "#22c55e" }} />
          </div>
        </div>
      )}
      {priced && (!s.costKnown || s.unpricedModels.length > 0) && (
        <p className="mt-0.5 text-[10px] leading-snug text-muted-fg select-text">{s.unpricedModels.length ? t("usage.spend.unpriced_models", { models: s.unpricedModels.join(", ") }) : t("usage.spend.unpriced")}</p>
      )}
      {s.error && state !== "error" && <p className="mt-0.5 text-[10px] leading-snug text-red-400/90 select-text">{t("usage.spend.unreadable_some", { error })}</p>}
      {fresh && <div className="mt-0.5 text-[10px] text-muted-fg/70">{t("usage.spend.last_activity", { ago: fresh })}</div>}
    </>
  );
}

function CardRow({ card, dim = false, now, cardIds }: { card: Card; dim?: boolean; now: number; cardIds: string[] }) {
  const t = useT();
  const asOf = card.asOf && Number.isFinite(Date.parse(card.asOf)) ? fmt.dateTime(card.asOf) : "";
  const fresh = ago(card.asOf, now);
  const legend = clusterRings(card.windows).length === 2 ? ringsLegend() : "";
  const logo = <AgentLogo id={card.id} className="size-3.5" />;
  const title = card.spend
    ? spendTitle(card.name, card.spend)
    : [card.name, t("usage.connected_via", { via: card.via }), asOf && t("usage.as_of", { when: asOf }), legend].filter(Boolean).join("\n");
  return (
    <li id={`usage-card-${card.id}`} tabIndex={-1} className={`flex gap-2.5 rounded-md bg-white/[0.04] p-2 outline-none focus:ring-1 focus:ring-accent/60 ${card.paused !== null || dim ? "opacity-60" : ""}`} title={title}>
      {card.spend ? <SpendIcon g={spendRing(card.spend, 44)} center={logo} /> : <RingsIcon g={concentric({ detected: true, windows: card.windows }, 44, now)} center={logo} />}
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline gap-1.5">
          <span className="truncate text-[13px] font-semibold">{card.name}</span>
          {card.paused !== null && <span className="text-[10px] text-yellow-400">{card.paused ? t("usage.paused_reason", { reason: card.paused }) : t("usage.paused")}</span>}
        </div>
        {card.spend ? (
          <SpendBody s={card.spend} now={now} cardIds={cardIds} />
        ) : card.windows.length === 0 ? (
          <>
            <p className="text-[11px] leading-snug text-muted-fg">{card.live === "unavailable" ? t("usage.live_unavailable") : cardNote(card)}</p>
            {card.live === "off" && (
              <button type="button" onClick={() => window.dispatchEvent(new Event(OPEN_USAGE_SETTINGS_EVENT))} className="mt-1 rounded border border-line px-1.5 py-0.5 text-[11px] font-medium hover:bg-white/[0.06]">
                {t("usage.enable_live")}
              </button>
            )}
          </>
        ) : (
          <>
            {sortWindows(card.windows).map((w) => (
              <div key={w.window} className="mt-0.5 text-[11px] tabular-nums">
                <div className="flex items-baseline gap-1.5">
                  <span className="text-muted-fg">{windowLabel(w.window)}</span>
                  <span className="font-medium">{fmt.percent(Math.round(w.utilization * 100) / 100)}</span>
                  {w.resets_at ? <span className="ml-auto truncate text-muted-fg">{t("usage.resets_in", { time: until(w.resets_at, now) })}</span> : null}
                </div>
                <div className="mt-0.5 h-1 overflow-hidden rounded-full bg-line-strong">
                  <div className="h-full rounded-full" style={{ width: `${Math.min(100, Math.round(w.utilization * 100))}%`, background: w.utilization >= 0.9 ? "#ef4444" : w.utilization >= 0.7 ? "#eab308" : "#22c55e" }} />
                </div>
              </div>
            ))}
            {fresh && <div className="mt-0.5 text-[10px] text-muted-fg/70">{t("usage.updated", { ago: fresh })}</div>}
          </>
        )}
      </div>
    </li>
  );
}
