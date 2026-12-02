// The NSD vault's graph, as the window draws it: what a note looks like by its
// tipo, how the link graph is cut for the canvas, how a backend failure reads.
//
// Ported from the Onboard NSD site (github.com/Condor-Martech/onboard-nsd,
// used with its owners' permission): src/lib/ui/tipos.ts, nucleo.ts,
// graph-events.ts and the constants and label rules of
// src/components/graph-view.tsx. Pure, no DOM: the canvas lives in
// shell/VaultGraph.tsx.
import type { VaultGraph, VaultLink, VaultNode } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import { causeOf, codedText, type CodeParams } from "./coded";
import { t, type MessageKey } from "./i18n";

/** The one highlight colour (selection, pulse, focus). */
export const ACCENT = "#ffb454";

export type Shape = "filled" | "ring" | "hollow";
export type TipoMeta = { label: string; color: string; shape: Shape };
type TipoStyle = { key: MessageKey; color: string; shape: Shape };

// Cool, desaturated colours; amber is reserved for highlights. The shape says
// the tipo too, so it is not told by colour alone. The label is said in the
// current language when asked for (tipoMeta); the tipo itself is the vault's.
const TIPOS: Record<string, TipoStyle> = {
  projeto: { key: "vault.tipo.projeto", color: "#dfe3ff", shape: "ring" },
  modulo: { key: "vault.tipo.modulo", color: "#6c9bff", shape: "filled" },
  adr: { key: "vault.tipo.adr", color: "#b08cff", shape: "filled" },
  runbook: { key: "vault.tipo.runbook", color: "#4fd1c5", shape: "filled" },
  estado: { key: "vault.tipo.estado", color: "#ff8fab", shape: "filled" },
  arquivo: { key: "vault.tipo.arquivo", color: "#8a92a6", shape: "hollow" },
};
const NO_TIPO: TipoStyle = { key: "vault.tipo.none", color: "#586075", shape: "filled" };
export const TIPO_ORDER = ["projeto", "modulo", "adr", "runbook", "estado", "arquivo"];

/** A tipo's colour, shape and label; "" (or one the app does not know) is "No type". */
export function tipoMeta(tipo: string | null | undefined): TipoMeta {
  const { key, color, shape } = TIPOS[(tipo ?? "").trim().toLowerCase()] ?? NO_TIPO;
  return { label: t(key), color, shape };
}

/** The project of notes that have none: an id for filtering, shown through projectLabel. */
export const NO_PROJECT = "No project";
/** A project as the chips show it: its own name, or "No project" in the current language. */
export const projectLabel = (project: string): string => (project === NO_PROJECT ? t("vault.no_project") : project);
/** The hub note every project hangs from. */
export const NUCLEO_TITLE = "Núcleo de Soluções Digitais";
/** Above this many nodes the canvas animates less. */
export const BIG_GRAPH = 800;
export const PULSE_MS = 2600;
export const CENTER_RADIUS = 17;

type Plain = Pick<VaultGraph, "nodes" | "links">;
type Ref = string | { id?: string | number };

export const idOf = (x: Ref | number | undefined): string => (typeof x === "object" && x ? String(x.id ?? "") : String(x ?? ""));

const nodesOf = (g: Plain): VaultNode[] => g.nodes ?? [];
const linksOf = (g: Plain): VaultLink[] => g.links ?? [];

export function nucleoId(g: Plain): string | null {
  return nodesOf(g).find((n) => n.tipo === "projeto" && n.title === NUCLEO_TITLE)?.id ?? null;
}

// Every project hub touches the centre, so the networks all hang from it
// without anyone writing the link. Drawing only: the note keeps its links.
// Without a centre in the graph it is returned as it is.
export function linkToNucleo(g: Plain): Plain {
  const centro = nucleoId(g);
  if (!centro) return g;
  const nodes = nodesOf(g);
  const links = linksOf(g);
  const home = nodes.find((n) => n.id === centro)?.projeto;
  const linked = new Set(links.flatMap((l) => (l.source === centro ? [l.target] : l.target === centro ? [l.source] : [])));
  const added = nodes
    .filter((n) => n.tipo === "projeto" && n.id !== centro && n.projeto !== home && !linked.has(n.id))
    .map((n) => ({ source: n.id, target: centro, estrutural: true }));
  return { nodes, links: [...links, ...added] };
}

export type FNode = VaultNode & { centro?: boolean; fx?: number; fy?: number };
export type FLink = { source: string | FNode; target: string | FNode; estrutural?: boolean };

export const projectOf = (n: Pick<VaultNode, "projeto">): string => n.projeto || NO_PROJECT;

export function projectCounts(nodes: readonly VaultNode[]): [string, number][] {
  const m = new Map<string, number>();
  for (const n of nodes) m.set(projectOf(n), (m.get(projectOf(n)) ?? 0) + 1);
  return [...m.entries()].sort((a, b) => (a[0] === NO_PROJECT ? 1 : b[0] === NO_PROJECT ? -1 : a[0].localeCompare(b[0])));
}

// The canvas library mutates what it is given (positions, links swapped for
// objects), so this always clones.
export function buildGraphData(g: Plain, project: string | null): { nodes: FNode[]; links: FLink[]; center: string | null } {
  const centro = nucleoId(g);
  const full = linkToNucleo(g);
  const nodes: FNode[] = nodesOf(full)
    .filter((n) => !project || projectOf(n) === project)
    .map((n) => (n.id === centro ? { ...n, centro: true, fx: 0, fy: 0 } : { ...n }));
  const ids = new Set(nodes.map((n) => n.id));
  const links = linksOf(full)
    .filter((l) => ids.has(idOf(l.source)) && ids.has(idOf(l.target)))
    .map((l) => ({ ...l }));
  return { nodes, links, center: centro && ids.has(centro) ? centro : null };
}

export function neighborMap(links: readonly { source: Ref; target: Ref }[]): Map<string, Set<string>> {
  const m = new Map<string, Set<string>>();
  const add = (a: string, b: string) => {
    let s = m.get(a);
    if (!s) m.set(a, (s = new Set()));
    s.add(b);
  };
  for (const l of links) {
    const a = idOf(l.source);
    const b = idOf(l.target);
    add(a, b);
    add(b, a);
  }
  return m;
}

export const nodeRadius = (degree: number, center: boolean): number => (center ? CENTER_RADIUS : 3 + Math.sqrt(Math.max(0, degree)) * 1.9);

export function truncateTitle(title: string, max = 34): string {
  return title.length > max ? title.slice(0, max - 1) + "…" : title;
}

// Which nodes carry a name on the canvas: the centre, project hubs, the
// focused node and its neighbours, a pulsing one; the rest only once zoomed
// in far enough to read.
export function shouldLabel(p: { centro: boolean; hub: boolean; hasFocus: boolean; focus: boolean; neighbor: boolean; fewNeighbors: boolean; pulsing: boolean; degree: number; scale: number }): boolean {
  return (
    p.centro ||
    p.hub ||
    (p.hasFocus && (p.focus || (p.neighbor && (p.fewNeighbors || p.scale > 2.4)))) ||
    p.pulsing ||
    p.scale > 3.2 ||
    (p.degree >= 12 && p.scale > 1.1) ||
    (p.degree >= 6 && p.scale > 2)
  );
}

// ---- what the backend says when it fails -----------------------------------

export type VaultProblem = { kind: "unconfigured" | "token" | "forbidden" | "rate" | "network" | "other"; text: string; waitSeconds?: number };

const cap = (text: string) => (text.length > 240 ? text.slice(0, 239) + "…" : text);

// The Go service speaks in one sentence per failure with no token and no
// piece of the response; this tells which, and caps whatever it did not
// expect so a body could never be shown.
export function classifyVaultError(message: string): VaultProblem {
  const text = message.trim();
  if (!text) return { kind: "other", text: t("vault.unreadable") };
  if (/not configured/i.test(text)) return { kind: "unconfigured", text };
  if (/\(401\)/.test(text)) return { kind: "token", text };
  if (/\(403\)/.test(text)) return { kind: "forbidden", text };
  if (/\(429\)/.test(text)) {
    const m = /in (\d+) seconds?/.exec(text);
    return { kind: "rate", text, waitSeconds: m ? Number(m[1]) : 0 };
  }
  if (/network error|did not answer in time|could not reach/i.test(text)) return { kind: "network", text };
  return { kind: "other", text: cap(text) };
}

// A vault reason (desktop/vault.go's vault.* codes) in the current language,
// else as sent; a wait in seconds is also the plural's count.
export function vaultReason(code: string | null | undefined, params: CodeParams, fallback: string): string {
  return codedText(code, params?.seconds ? { ...params, count: params.seconds } : params, fallback);
}

const KIND_OF_CODE: Record<string, VaultProblem["kind"]> = {
  "vault.not_configured": "unconfigured",
  "vault.unauthorized": "token",
  "vault.forbidden": "forbidden",
  "vault.rate_limited": "rate",
  "vault.rate_limited_for": "rate",
  "vault.timeout": "network",
  "vault.unreachable": "network",
};

// A thrown failure: by its code when it has one (said in the current
// language), else by its English sentence.
export function problemOf(err: unknown): VaultProblem {
  const message = String((err as Error | null)?.message ?? err ?? "");
  const c = causeOf(err);
  if (!c) return classifyVaultError(message);
  const kind = KIND_OF_CODE[c.code] ?? "other";
  const text = cap(vaultReason(c.code, c.params, message.trim()) || t("vault.unreadable"));
  return kind === "rate" ? { kind, text, waitSeconds: Number(c.params?.seconds ?? 0) || 0 } : { kind, text };
}

/** The canvas's accessible name: what is drawn and how to move in it. */
export const graphLabel = (notes: number, links: number): string =>
  t("vault.graph.label", { notes: t("vault.count.notes", { count: notes }), links: t("vault.count.links", { count: links }) });

// ---- events between the vault tab and the rest of the window ---------------

/** Makes a node pulse in the vault tab (amber rings) and centres it. */
export const PULSE_EVENT = "orch:vault-pulse";
/** Opens (or updates) the vault tab: detail is VaultOpen. */
export const OPEN_VAULT_EVENT = "orch:open-vault";
/** Opens Settings on its NSD vault section. */
export const OPEN_VAULT_SETTINGS_EVENT = "orch:open-vault-settings";

export type VaultOpen = { focus?: string[]; note?: string; query?: string };

export function pulseNode(id: string): void {
  if (typeof window !== "undefined") window.dispatchEvent(new CustomEvent<{ id: string }>(PULSE_EVENT, { detail: { id } }));
}

export function openVault(detail: VaultOpen = {}): void {
  if (typeof window !== "undefined") window.dispatchEvent(new CustomEvent<VaultOpen>(OPEN_VAULT_EVENT, { detail }));
}

/** The item after (dir 1) or before (dir -1) current, wrapping; from nothing, the first (or the last). */
export function cycle(list: readonly string[], current: string | null, dir: 1 | -1): string | null {
  if (list.length === 0) return null;
  const i = current === null ? -1 : list.indexOf(current);
  if (i < 0) return dir === 1 ? list[0] : list[list.length - 1];
  return list[(i + dir + list.length) % list.length];
}
