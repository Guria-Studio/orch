// The folded usage panel's ring model: pure, so it is tested without a DOM.
// A CLI is one icon of up to two concentric rings, one per quota window (5 hours
// inside, week outside), and the numbers live in the tooltip and aria-label.

export type Win = { window: string; utilization: number; resets_at: number };

export type RingKind = "five_hour" | "seven_day" | "other";
export type Ring = { kind: RingKind; pct: number; color: string; resetsAt: number };

// quota: has windows. nodata: connected, but the CLI exposes no limits. absent: not detected.
export type ClusterState = "quota" | "nodata" | "absent";

// Green, then amber from 70%, red from 90%.
export const ringColor = (pct: number) => (pct >= 90 ? "#ef4444" : pct >= 70 ? "#eab308" : "#22c55e");

// The stroke-dasharray of a ring's filled arc: pct of the circumference.
export function arc(pct: number, r: number): string {
  const c = 2 * Math.PI * r;
  return `${(Math.min(Math.max(pct, 0), 100) / 100) * c} ${c}`;
}

const pctOf = (w: Win) => Math.round(w.utilization * 100);

export function clusterRings(ws: Win[]): Ring[] {
  const ring = (kind: RingKind, w: Win): Ring => ({ kind, pct: pctOf(w), color: ringColor(pctOf(w)), resetsAt: w.resets_at });
  const f = ws.find((w) => w.window === "five_hour");
  const d = ws.find((w) => w.window === "seven_day");
  const out = [f && ring("five_hour", f), d && ring("seven_day", d)].filter((r): r is Ring => !!r);
  if (out.length) return out;
  const top = ws.reduce<Win | null>((a, w) => (!a || w.utilization > a.utilization ? w : a), null);
  return top ? [ring("other", top)] : [];
}

export function clusterState(c: { detected: boolean; windows: Win[] }): ClusterState {
  return !c.detected ? "absent" : c.windows.length ? "quota" : "nodata";
}

// One CLI as concentric rings: the week on the outer ring, the 5-hour window
// on the inner one, a gap between them. The outer ring is also the thicker
// one, so the two read apart by radius and stroke, not only by color. A CLI
// with a single window gets one full-size ring in the outer slot; one with no
// data gets a placeholder (faint with a dot if connected, dashed if not
// detected). A window whose reset has passed reads empty, as in buildCards.
export type ConcentricRing = Ring & { r: number; stroke: number; dash: string; filled: boolean };
export type Concentric = {
  size: number;
  mid: number;
  gap: number;
  state: ClusterState;
  outer: ConcentricRing | null;
  inner: ConcentricRing | null;
  placeholder: { r: number; stroke: number; dashed: boolean; dot: number } | null;
};

const half = (n: number) => Math.round(n * 2) / 2;

export function concentric(c: { detected: boolean; windows: Win[] }, size: number, now: number): Concentric {
  const outerStroke = half(size * 0.11);
  const innerStroke = half(size * 0.09);
  const gap = half(size * 0.07);
  const mid = size / 2;
  const outerR = mid - outerStroke / 2;
  const innerR = outerR - outerStroke / 2 - gap - innerStroke / 2;
  const state = clusterState(c);
  const live = c.windows.map((w) => (w.resets_at && w.resets_at * 1000 < now ? { ...w, utilization: 0 } : w));
  const rings = c.detected ? clusterRings(live) : [];
  const place = (ring: Ring, r: number, stroke: number): ConcentricRing => ({ ...ring, r, stroke, dash: arc(ring.pct, r), filled: ring.pct > 0 });
  const two = rings.length === 2;
  return {
    size,
    mid,
    gap,
    state,
    outer: rings.length ? place(two ? rings[1] : rings[0], outerR, outerStroke) : null,
    inner: two ? place(rings[0], innerR, innerStroke) : null,
    placeholder: rings.length ? null : { r: outerR, stroke: outerStroke, dashed: state === "absent", dot: state === "absent" ? 0 : half(size * 0.07) },
  };
}

export const RINGS_LEGEND = "inner: 5 hours · outer: week";

// The tooltip / accessible name with the ring legend on its own line, only
// when both rings are drawn: on a single ring "inner/outer" would mislead.
export function clusterLabel(name: string, detected: boolean, ws: Win[], now: number): string {
  const title = clusterTitle(name, detected, ws, now);
  return detected && clusterRings(ws).length === 2 ? `${title}\n${RINGS_LEGEND}` : title;
}

export function until(resetsAt: number, now: number): string {
  const s = Math.max(0, resetsAt - now / 1000);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`;
}

const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const two = (n: number) => String(n).padStart(2, "0");

// "resets in 2h 0m" within a day, else "resets Fri 10:00" (local time).
function resetNote(resetsAt: number, now: number): string {
  if (!resetsAt) return "";
  if (resetsAt * 1000 - now < 86400_000) return ` (resets in ${until(resetsAt, now)})`;
  const d = new Date(resetsAt * 1000);
  return ` (resets ${DAYS[d.getDay()]} ${two(d.getHours())}:${two(d.getMinutes())})`;
}

const KIND_LABEL: Record<RingKind, string> = { five_hour: "5h", seven_day: "Week", other: "" };

// The tooltip / accessible name: "Codex · 5h 34% (resets in 2h) · Week 61% (resets Fri 10:00)".
export function clusterTitle(name: string, detected: boolean, ws: Win[], now: number): string {
  if (!detected) return `${name} · not detected`;
  const rings = clusterRings(ws);
  if (rings.length === 0) return `${name} · connected, no quota data`;
  const parts = rings.map((r) => `${KIND_LABEL[r.kind] ? `${KIND_LABEL[r.kind]} ` : ""}${r.pct}%${resetNote(r.resetsAt, now)}`);
  return [name, ...parts].join(" · ");
}
