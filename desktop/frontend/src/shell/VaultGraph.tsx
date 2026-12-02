import { forwardRef, useCallback, useEffect, useImperativeHandle, useMemo, useRef, useState, type ComponentType, type KeyboardEvent, type Ref } from "react";
import ForceGraph2D, { type ForceGraphMethods, type ForceGraphProps, type LinkObject, type NodeObject } from "react-force-graph-2d";
import { ChevronDown, Maximize2, Minus, Plus } from "lucide-react";
import type { VaultGraph as Graph } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import {
  ACCENT,
  BIG_GRAPH,
  NO_TIPO,
  PULSE_MS,
  TIPOS,
  TIPO_ORDER,
  buildGraphData,
  cycle,
  idOf,
  neighborMap,
  nodeRadius,
  shouldLabel,
  tipoMeta,
  truncateTitle,
  type FLink,
  type FNode,
  type Shape,
} from "../vault";

// The vault's link graph on a canvas, a port of the Onboard NSD site's graph
// view (github.com/Condor-Martech/onboard-nsd, src/components/graph-view.tsx,
// used with its owners' permission) for this window: the same force numbers,
// colour and shape per tipo, size by degree, dimming around the hovered or
// selected note, the Núcleo pinned at the origin, amber pulse rings. Theme
// tokens are the app's; the amber highlight is the site's.

type GNode = NodeObject<FNode>;
type GLink = LinkObject<FNode, FLink>;
type Methods = ForceGraphMethods<GNode, GLink>;
const Canvas = ForceGraph2D as unknown as ComponentType<ForceGraphProps<GNode, GLink> & { ref?: Ref<Methods | undefined> }>;

export type GraphHandle = {
  zoomBy: (factor: number) => void;
  fit: () => void;
  /** Centres on a node; false when it has no position yet (it is done when the layout settles). */
  centerOn: (id: string, minZoom?: number) => boolean;
  pulse: (id: string) => void;
};

function rgba(hex: string, a: number): string {
  const n = parseInt(hex.slice(1), 16);
  return `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${a})`;
}

// The canvas does not resolve var(--x): with one in it the whole ctx.font is
// dropped. Read the family already resolved off the body, once.
let canvasFont: string | undefined;
const fontOfCanvas = () => (canvasFont ??= getComputedStyle(document.body).fontFamily || "ui-sans-serif, sans-serif");

function useReducedMotion(): boolean {
  const [reduced, setReduced] = useState(() => typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches);
  useEffect(() => {
    if (typeof matchMedia !== "function") return;
    const q = matchMedia("(prefers-reduced-motion: reduce)");
    const on = () => setReduced(q.matches);
    q.addEventListener("change", on);
    return () => q.removeEventListener("change", on);
  }, []);
  return reduced;
}

export const VaultCanvas = forwardRef<
  GraphHandle,
  { graph: Pick<Graph, "nodes" | "links">; project: string | null; selectedId: string | null; active: boolean; tipoCounts: Record<string, number>; onSelect: (id: string) => void; onWalk: (id: string) => void; onClear: () => void }
>(function VaultCanvas({ graph, project, selectedId, active, tipoCounts, onSelect, onWalk, onClear }, handle) {
  const [size, setSize] = useState({ w: 0, h: 0 });
  const [pulsing, setPulsing] = useState(false);
  const [legend, setLegend] = useState<boolean | null>(null); // null follows the width; a click is the person's choice
  const legendOpen = legend ?? size.w >= 640;
  const reduced = useReducedMotion();
  const box = useRef<HTMLDivElement>(null);
  const fg = useRef<Methods | undefined>(undefined);
  const hover = useRef<string | null>(null);
  const sel = useRef<string | null>(selectedId);
  const pulses = useRef(new Map<string, number>());
  const fitted = useRef(false);
  const pendingCenter = useRef<{ id: string; zoom: number } | null>(null);
  const anchor = useRef<string | null>(null);
  const pulseTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  const data = useMemo(() => buildGraphData(graph, project), [graph, project]);
  const neighbors = useMemo(() => neighborMap(data.links), [data]);
  const big = data.nodes.length > BIG_GRAPH;
  // The canvas redraws only when asked (not every frame) for a big graph, and
  // for people who asked for less motion; a pulse turns the loop back on.
  const lazy = big || reduced;

  const live = useRef({ neighbors, big, data, reduced, lazy });
  useEffect(() => {
    live.current = { neighbors, big, data, reduced, lazy };
  });

  const redraw = useCallback(() => {
    const g = fg.current;
    if (g && live.current.lazy) g.zoom(g.zoom(), 0);
  }, []);

  const centerOn = useCallback((id: string, minZoom = 0): boolean => {
    const g = fg.current;
    const n = live.current.data.nodes.find((x) => x.id === id) as GNode | undefined;
    if (!g || !n || n.x === undefined || n.y === undefined) {
      pendingCenter.current = { id, zoom: minZoom };
      return false;
    }
    const ms = live.current.reduced ? 0 : 650;
    g.centerAt(n.x, n.y, ms);
    if (minZoom && g.zoom() < minZoom) g.zoom(minZoom, ms);
    return true;
  }, []);

  const pulse = useCallback(
    (id: string) => {
      if (!live.current.data.nodes.some((n) => n.id === id)) return;
      pulses.current.set(id, performance.now());
      setPulsing(true);
      clearTimeout(pulseTimer.current);
      pulseTimer.current = setTimeout(() => {
        pulses.current.clear();
        setPulsing(false);
      }, PULSE_MS + 100);
      centerOn(id);
    },
    [centerOn],
  );

  const zoomBy = useCallback((f: number) => fg.current?.zoom(fg.current.zoom() * f, live.current.reduced ? 0 : 250), []);
  const fit = useCallback(() => fg.current?.zoomToFit(live.current.reduced ? 0 : 500, 80), []);
  useImperativeHandle(handle, () => ({ zoomBy, fit, centerOn, pulse }), [zoomBy, fit, centerOn, pulse]);
  useEffect(() => () => clearTimeout(pulseTimer.current), []);

  // an outside selection (a search hit, the reader, a citation): highlight and centre
  useEffect(() => {
    sel.current = selectedId;
    if (selectedId) centerOn(selectedId, 1.3);
    redraw();
  }, [selectedId, centerOn, redraw, data]);

  useEffect(() => {
    const g = fg.current;
    if (!g) return;
    if (!active) g.pauseAnimation();
    else g.resumeAnimation();
  }, [active, data]);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setSize({ w: Math.floor(e.contentRect.width), h: Math.floor(e.contentRect.height) }));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  useEffect(() => {
    fitted.current = false; // a new cut of the data is framed again once it settles
  }, [data]);

  // The d3 forces, tuned as the site tunes them: a bounded repulsion, short
  // links inside a project and long ones from a project hub to the Núcleo (the
  // networks orbit the centre instead of piling on it), a soft pull to the
  // origin that keeps loose islands near.
  const configure = useCallback((g: Methods | undefined) => {
    fg.current = g;
    if (!g) return;
    const charge = g.d3Force("charge");
    charge?.strength(-130);
    charge?.distanceMax?.(260);
    g.d3Force("link")?.distance((l: GLink) => (l.estrutural ? 130 : 40));
    let nodes: GNode[] = [];
    const gravity = Object.assign(
      (alpha: number) => {
        for (const n of nodes) {
          n.vx = (n.vx ?? 0) - (n.x ?? 0) * 0.03 * alpha;
          n.vy = (n.vy ?? 0) - (n.y ?? 0) * 0.03 * alpha;
        }
      },
      { initialize: (ns: GNode[]) => (nodes = ns) },
    );
    g.d3Force("gravity", gravity);
  }, []);

  const paintNode = useCallback((n: GNode, ctx: CanvasRenderingContext2D, scale: number) => {
    const { x = 0, y = 0 } = n;
    const { neighbors: nb, big: isBig, reduced: calm } = live.current;
    const focus = hover.current ?? sel.current;
    const near = focus ? nb.get(focus) : undefined;
    const isNear = !!focus && (n.id === focus || !!near?.has(n.id));
    const dim = !!focus && !isNear;
    const archived = n.estado === "arquivado";
    const alpha = (archived ? 0.4 : 1) * (dim ? 0.14 : 1);
    const { color, shape } = tipoMeta(n.tipo);
    const r = nodeRadius(n.degree, !!n.centro);
    const hub = n.tipo === "projeto";
    const centro = !!n.centro;
    const selected = n.id === sel.current;

    ctx.save();
    if (centro && !dim) {
      // the Núcleo's halo: two amber rings, one dashed, so "this is the centre" reads from afar
      ctx.strokeStyle = rgba(ACCENT, 0.6 * alpha);
      ctx.lineWidth = 1.6 / scale;
      ctx.beginPath();
      ctx.arc(x, y, r + 5, 0, 2 * Math.PI);
      ctx.stroke();
      ctx.setLineDash([3 / scale, 5 / scale]);
      ctx.strokeStyle = rgba(ACCENT, 0.3 * alpha);
      ctx.beginPath();
      ctx.arc(x, y, r + 11, 0, 2 * Math.PI);
      ctx.stroke();
      ctx.setLineDash([]);
    }
    // soft glow (a radial gradient is far cheaper than shadowBlur)
    if (!dim && (!isBig || isNear || n.degree > 6)) {
      const g = ctx.createRadialGradient(x, y, r * 0.4, x, y, r * 3.4);
      g.addColorStop(0, rgba(color, 0.34 * alpha * (isNear && focus ? 1.4 : 1)));
      g.addColorStop(1, rgba(color, 0));
      ctx.fillStyle = g;
      ctx.beginPath();
      ctx.arc(x, y, r * 3.4, 0, 2 * Math.PI);
      ctx.fill();
    }
    if (shape === "hollow") {
      // only the outline: reads as "archive" even where the greys are not told apart
      ctx.strokeStyle = rgba(color, alpha);
      ctx.lineWidth = Math.max(r * 0.38, 1.2 / scale);
      ctx.beginPath();
      ctx.arc(x, y, r * 0.8, 0, 2 * Math.PI);
      ctx.stroke();
    } else {
      ctx.fillStyle = rgba(color, alpha);
      ctx.beginPath();
      ctx.arc(x, y, r, 0, 2 * Math.PI);
      ctx.fill();
    }
    if (shape === "ring" && !centro) {
      ctx.strokeStyle = rgba(color, 0.55 * alpha);
      ctx.lineWidth = 1.2 / scale;
      ctx.beginPath();
      ctx.arc(x, y, r + 3, 0, 2 * Math.PI);
      ctx.stroke();
    }
    if (!dim && shape !== "hollow") {
      ctx.fillStyle = `rgba(255,255,255,${0.35 * alpha})`; // a speck of light
      ctx.beginPath();
      ctx.arc(x - r * 0.25, y - r * 0.25, r * 0.38, 0, 2 * Math.PI);
      ctx.fill();
    }
    if (selected) {
      ctx.strokeStyle = ACCENT;
      ctx.lineWidth = 1.8 / scale;
      ctx.shadowColor = ACCENT;
      ctx.shadowBlur = 14;
      ctx.beginPath();
      ctx.arc(x, y, r + 3.2 / Math.max(scale, 0.8), 0, 2 * Math.PI);
      ctx.stroke();
      ctx.shadowBlur = 0;
    }

    const started = pulses.current.get(n.id);
    if (started !== undefined) {
      const dt = performance.now() - started;
      if (calm) {
        // less motion: one still ring that fades, no expansion
        ctx.strokeStyle = rgba(ACCENT, Math.max(0, 1 - dt / PULSE_MS) * 0.9);
        ctx.lineWidth = 2.2 / scale;
        ctx.beginPath();
        ctx.arc(x, y, r + 8, 0, 2 * Math.PI);
        ctx.stroke();
      } else {
        for (let k = 0; k < 3; k++) {
          const t = (dt - k * 420) / (PULSE_MS - 900);
          if (t < 0 || t > 1) continue;
          ctx.strokeStyle = rgba(ACCENT, (1 - t) * 0.9);
          ctx.lineWidth = (2.2 * (1 - t) + 0.5) / scale;
          ctx.beginPath();
          ctx.arc(x, y, r + 2 + t * 46, 0, 2 * Math.PI);
          ctx.stroke();
        }
        ctx.fillStyle = rgba(ACCENT, Math.max(0, 1 - dt / 1500) * 0.55);
        ctx.beginPath();
        ctx.arc(x, y, r * 1.5, 0, 2 * Math.PI);
        ctx.fill();
      }
    }

    // names: only at a readable zoom (see shouldLabel)
    const label = shouldLabel({
      centro,
      hub,
      hasFocus: !!focus,
      focus: n.id === focus,
      neighbor: isNear,
      fewNeighbors: (near?.size ?? 0) <= 9,
      pulsing: started !== undefined,
      degree: n.degree,
      scale,
    });
    if (label && !dim) {
      const px = Math.max((centro ? 13 : hub ? 12 : 10) / scale, 2.6);
      ctx.font = `${centro || hub ? 600 : 500} ${px}px ${fontOfCanvas()}`;
      ctx.textAlign = "center";
      ctx.textBaseline = "top";
      const text = truncateTitle(n.title);
      const emphasis = n.id === focus || selected;
      const dy = (centro ? 14 : hub ? 6 : 2.5) / scale; // the Núcleo's and hubs' names clear their rings
      const w = ctx.measureText(text).width;
      ctx.fillStyle = "rgba(10,10,10,0.72)";
      ctx.beginPath();
      ctx.roundRect(x - w / 2 - px * 0.4, y + r + dy, w + px * 0.8, px * 1.4, px * 0.4);
      ctx.fill();
      ctx.fillStyle = emphasis || centro ? ACCENT : `rgba(240,240,240,${archived ? 0.6 : 0.92})`;
      ctx.fillText(text, x, y + r + dy + px * 0.15);
    }
    ctx.restore();
  }, []);

  const paintArea = useCallback((n: GNode, color: string, ctx: CanvasRenderingContext2D) => {
    ctx.fillStyle = color;
    ctx.beginPath();
    ctx.arc(n.x ?? 0, n.y ?? 0, nodeRadius(n.degree, !!n.centro) + 3, 0, 2 * Math.PI);
    ctx.fill();
  }, []);

  const focusOf = () => hover.current ?? sel.current;
  const touchesFocus = useCallback((l: GLink) => {
    const f = hover.current ?? sel.current;
    return !!f && (idOf(l.source) === f || idOf(l.target) === f);
  }, []);
  const linkColor = useCallback(
    (l: GLink) => (touchesFocus(l) ? "rgba(255,180,84,0.75)" : focusOf() ? "rgba(150,160,205,0.05)" : l.estrutural ? "rgba(255,180,84,0.3)" : "rgba(150,165,220,0.2)"),
    [touchesFocus],
  );
  const particles = useCallback(
    (l: GLink) => {
      if (reduced) return 0;
      if (!big) return 1;
      const a = live.current.data.nodes.find((n) => n.id === idOf(l.source));
      return a && a.degree >= 10 ? 1 : 0;
    },
    [big, reduced],
  );

  const onHover = useCallback(
    (n: GNode | null) => {
      hover.current = n ? n.id : null;
      if (box.current) box.current.style.cursor = n ? "pointer" : "grab";
      redraw();
    },
    [redraw],
  );

  const onStop = useCallback(() => {
    const g = fg.current;
    if (!g) return;
    if (!fitted.current) {
      fitted.current = true;
      g.zoomToFit(live.current.reduced ? 0 : 600, 80);
      const p = pendingCenter.current ?? (sel.current ? { id: sel.current, zoom: 1.3 } : null);
      pendingCenter.current = null;
      if (p) setTimeout(() => centerOn(p.id, p.zoom), live.current.reduced ? 0 : 700);
    } else if (pendingCenter.current) {
      const p = pendingCenter.current;
      pendingCenter.current = null;
      centerOn(p.id, p.zoom);
    }
  }, [centerOn]);

  // Arrow keys walk the notes next to the selected one (all of them, from none).
  const onKey = (e: KeyboardEvent) => {
    if ((e.target as HTMLElement).closest("button")) return;
    const walk = (dir: 1 | -1) => {
      const degree = (id: string) => data.nodes.find((n) => n.id === id)?.degree ?? 0;
      const listFor = (id: string | null) => (id ? [...(neighbors.get(id) ?? [])] : data.nodes.map((n) => n.id)).sort((a, b) => degree(b) - degree(a));
      // the notes around an anchor are cycled; a selection made any other way becomes the anchor
      let list = listFor(anchor.current);
      if (!selectedId || !anchor.current || !list.includes(selectedId)) {
        anchor.current = selectedId;
        list = listFor(selectedId);
      }
      const next = cycle(list, selectedId && list.includes(selectedId) ? selectedId : null, dir);
      if (next) onWalk(next); // moves the selection only: a request per key press is too many
    };
    if (e.key === "+" || e.key === "=") zoomBy(1.5);
    else if (e.key === "-" || e.key === "_") zoomBy(1 / 1.5);
    else if (e.key === "0") fit();
    else if (e.key === "ArrowRight" || e.key === "ArrowDown") walk(1);
    else if (e.key === "ArrowLeft" || e.key === "ArrowUp") walk(-1);
    else return;
    e.preventDefault();
  };

  const selectedTitle = data.nodes.find((n) => n.id === selectedId)?.title;
  const legendRows = [...TIPO_ORDER.map((t) => ({ key: t, ...TIPOS[t] })), { key: "", ...NO_TIPO }].filter((r) => (tipoCounts[r.key] ?? 0) > 0);

  return (
    <div
      ref={box}
      tabIndex={0}
      role="group"
      aria-label={`Document graph, ${data.nodes.length} notes and ${data.links.length} links. Arrow keys move between linked notes, plus and minus zoom, 0 fits the graph. The notes list has the same notes as text.`}
      onKeyDown={onKey}
      className="absolute inset-0 cursor-grab overflow-hidden outline-none focus-visible:ring-1 focus-visible:ring-accent/60 focus-visible:ring-inset"
      style={{ background: "radial-gradient(ellipse at 50% 42%, #14121f 0%, #0a0a0a 62%)" }}
      data-nodes={data.nodes.length}
    >
      <p className="sr-only" aria-live="polite">
        {selectedTitle ? `Selected: ${selectedTitle}` : ""}
      </p>
      {size.w > 0 && data.nodes.length > 0 && (
        <Canvas
          ref={configure as unknown as Ref<Methods | undefined>}
          width={size.w}
          height={size.h}
          graphData={data as unknown as ForceGraphProps<GNode, GLink>["graphData"]}
          backgroundColor="rgba(0,0,0,0)"
          nodeId="id"
          nodeRelSize={4}
          nodeCanvasObject={paintNode}
          nodeCanvasObjectMode={() => "replace"}
          nodePointerAreaPaint={paintArea}
          nodeLabel={() => ""}
          linkColor={linkColor}
          linkWidth={(l: GLink) => (touchesFocus(l) ? 1.5 : l.estrutural ? 1 : 0.7)}
          linkLineDash={(l: GLink) => (l.estrutural ? [4, 4] : null)}
          linkDirectionalParticles={particles}
          linkDirectionalParticleSpeed={0.0034}
          linkDirectionalParticleWidth={(l: GLink) => (touchesFocus(l) ? 2.4 : 1.5)}
          linkDirectionalParticleColor={(l: GLink) => (touchesFocus(l) ? ACCENT : focusOf() ? "rgba(200,210,255,0.1)" : "rgba(205,215,255,0.8)")}
          onNodeHover={onHover}
          onNodeClick={(n: GNode) => onSelect(n.id)}
          onBackgroundClick={onClear}
          onEngineStop={onStop}
          warmupTicks={reduced ? 300 : 40}
          cooldownTicks={reduced ? 0 : 160}
          d3AlphaDecay={0.03}
          d3VelocityDecay={0.32}
          minZoom={0.25}
          maxZoom={8}
          autoPauseRedraw={lazy ? !pulsing : false}
        />
      )}

      <div className="absolute bottom-3 left-3 max-w-[calc(100%-1.5rem)] rounded-xl border border-line bg-bg/80 backdrop-blur" role="region" aria-label="Legend: shape and colour by note type">
        <button
          type="button"
          onClick={() => setLegend(!legendOpen)}
          aria-expanded={legendOpen}
          className="flex w-full items-center gap-1.5 rounded-xl px-3 py-1.5 text-3xs font-semibold tracking-[0.12em] text-muted-fg uppercase hover:text-fg"
        >
          Legend <ChevronDown className={`ml-auto size-3.5 transition-transform ${legendOpen ? "rotate-180" : ""}`} aria-hidden />
        </button>
        {legendOpen && (
          <div className="px-3 pb-2.5">
            <ul className="grid grid-cols-2 gap-x-4 gap-y-1.5 text-xs text-muted-fg sm:grid-cols-3">
              {legendRows.map((m) => (
                <li key={m.label} className="flex items-center gap-1.5">
                  <Swatch color={m.color} shape={m.shape} />
                  {m.label}
                  <span className="tabular-nums opacity-50">{tipoCounts[m.key]}</span>
                </li>
              ))}
            </ul>
            <p className="mt-2 flex items-center gap-1.5 border-t border-line pt-2 text-xs text-muted-fg">
              <span className="size-2 rounded-full ring-2 ring-[#ffb454]/70" aria-hidden /> selected · size = links · faded = archived
            </p>
            <p className="mt-1.5 flex items-center gap-1.5 text-xs text-muted-fg">
              <span className="inline-block w-4 border-t border-dashed border-[#ffb454]/60" aria-hidden /> project hub tied to the Núcleo (centre)
            </p>
          </div>
        )}
      </div>

      <div className="absolute right-3 bottom-3 flex items-center gap-2">
        <span className="rounded-lg border border-line bg-bg/80 px-2.5 py-1.5 font-mono text-3xs text-muted-fg tabular-nums backdrop-blur max-sm:hidden">
          {data.nodes.length} notes · {data.links.length} links
        </span>
        <div className="flex rounded-lg border border-line bg-bg/80 backdrop-blur">
          <ZoomButton label="Zoom in (+)" onClick={() => zoomBy(1.5)}>
            <Plus className="size-4" />
          </ZoomButton>
          <ZoomButton label="Zoom out (-)" onClick={() => zoomBy(1 / 1.5)}>
            <Minus className="size-4" />
          </ZoomButton>
          <ZoomButton label="Fit all (0)" onClick={fit}>
            <Maximize2 className="size-4" />
          </ZoomButton>
        </div>
      </div>
    </div>
  );
});

function ZoomButton({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return (
    <button type="button" aria-label={label} title={label} onClick={onClick} className="flex size-8 items-center justify-center text-muted-fg first:rounded-l-lg last:rounded-r-lg hover:bg-white/8 hover:text-fg">
      {children}
    </button>
  );
}

// The legend's dot, in the same shape as the node on the canvas.
export function Swatch({ color, shape }: { color: string; shape: Shape }) {
  return (
    <span
      aria-hidden
      className={`size-2.5 shrink-0 rounded-full ${shape === "ring" ? "outline-1 outline-offset-2" : ""}`}
      style={shape === "hollow" ? { border: `2px solid ${color}` } : { background: color, outlineColor: `${color}8c`, boxShadow: `0 0 8px ${color}99` }}
    />
  );
}

// What shows while the graph is being read: a ring of dots breathing.
export function GraphSkeleton() {
  return (
    <div className="absolute inset-0 grid place-items-center" aria-busy="true" aria-label="Loading the graph" role="status">
      <div className="relative size-40">
        {[0, 1, 2, 3, 4, 5, 6].map((i) => (
          <span
            key={i}
            className="absolute size-2.5 animate-pulse rounded-full bg-accent-soft/50 motion-reduce:animate-none"
            style={{ left: `${50 + 38 * Math.cos(i * 0.9)}%`, top: `${50 + 38 * Math.sin(i * 0.9 + 1)}%`, animationDelay: `${i * 160}ms` }}
          />
        ))}
      </div>
    </div>
  );
}
