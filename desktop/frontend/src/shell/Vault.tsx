import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { KeyRound, ListTree, LoaderCircle, Network, PanelRightClose, PanelRightOpen, RefreshCw, Search, ServerOff, Settings as SettingsIcon, ShieldX, Timer, X } from "lucide-react";
import { Vault as VaultService } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { VaultFacets, VaultGraph, VaultHit, VaultNote, VaultStatus } from "../models";
import type { Tab } from "../tabs";
import { OPEN_VAULT_SETTINGS_EVENT, PULSE_EVENT, problemOf, projectCounts, projectLabel, projectOf, tipoMeta, type VaultProblem } from "../vault";
import { fmt, t as say, useT } from "../i18n";
import { errorToast, toasts } from "../toasts";
import { normalizeText } from "../vaultMarkdown";
import { notePrompt } from "../vaultTask";
import { GraphSkeleton, Swatch, VaultCanvas, type GraphHandle } from "./VaultGraph";
import { VaultReader } from "./VaultReader";

// The vault tab: the NSD notes as a link graph (not the tasks' dependency
// graph, which is Tasks.tsx), after the Onboard NSD site's graph page
// (github.com/Condor-Martech/onboard-nsd, used with its owners' permission).
// The graph on the left, the note on the right; everything is read-only and
// the Go service owns the address and the token.

type Props = { tab: Extract<Tab, { kind: "vault" }>; active: boolean; onChat: (prompt: string) => Promise<void> };

// How long ago, in the current language: "just now", "3m ago", "hace 2 h"…
const agoText = (iso: string) => {
  const at = Date.parse(iso);
  if (!iso || Number.isNaN(at)) return "";
  return Date.now() - at < 60_000 ? say("vault.just_now") : fmt.relative(at);
};

function hostOf(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return "";
  }
}

export function VaultView({ tab, active, onChat }: Props) {
  const t = useT();
  const [graph, setGraph] = useState<VaultGraph | null>(null);
  const [status, setStatus] = useState<VaultStatus | null>(null);
  const [facets, setFacets] = useState<VaultFacets | null>(null);
  const [problem, setProblem] = useState<VaultProblem | null>(null); // why nothing is shown, or why a refresh failed
  const [loading, setLoading] = useState(true);
  const [project, setProject] = useState<string | null>(null);
  const [selected, setSelected] = useState<string | null>(null);
  const [note, setNote] = useState<string | null>(null); // the note the reader shows
  const [readerOpen, setReaderOpen] = useState(false);
  const [listOpen, setListOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [searchOpen, setSearchOpen] = useState(false);
  const canvas = useRef<GraphHandle>(null);
  const [focusReq, setFocusReq] = useState<{ ids: string[]; n: number } | null>(null);
  const counter = useRef(0);

  const nodes = useMemo(() => graph?.nodes ?? [], [graph]);
  const byId = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes]);

  const load = useCallback(async (refresh: boolean) => {
    setLoading(true);
    try {
      const st = await VaultService.Status();
      setStatus(st);
      if (!st.configured) {
        setGraph(null);
        setProblem({ kind: "unconfigured", text: say("vault.not_set_up") });
        return;
      }
      const g = await VaultService.Graph(refresh);
      setGraph(g);
      setProblem(null);
      void VaultService.Status().then(setStatus, () => {});
      void VaultService.Facets().then(setFacets, () => {});
    } catch (err) {
      setProblem(problemOf(err)); // the graph on screen, if any, stays
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => void load(false), [load]);

  const openNote = useCallback(
    (id: string) => {
      const n = byId.get(id);
      if (n && project && projectOf(n) !== project) setProject(null);
      setSelected(id);
      setNote(id);
      setReaderOpen(true);
    },
    [byId, project],
  );
  const select = useCallback(
    (id: string) => {
      const n = byId.get(id);
      if (n && project && projectOf(n) !== project) setProject(null);
      setSelected(id);
    },
    [byId, project],
  );

  // What the tab was opened with (a task's link, a citation, a pre-filled search).
  useEffect(() => {
    if (tab.query !== undefined) {
      setQuery(tab.query);
      setSearchOpen(!!tab.query);
    }
    if (tab.note) {
      setSelected(tab.note);
      setNote(tab.note);
      setReaderOpen(true);
    }
    if (tab.focus?.length) setFocusReq({ ids: tab.focus, n: ++counter.current });
  }, [tab]);

  // Once the graph is there: highlight, centre and pulse what was asked for.
  useEffect(() => {
    if (!focusReq || !graph) return;
    const ids = focusReq.ids.filter((id) => byId.has(id));
    if (ids.length === 0) return;
    if (project) {
      const hidden = ids.some((id) => projectOf(byId.get(id)!) !== project);
      if (hidden) {
        setProject(null);
        return; // runs again with the whole graph
      }
    }
    setSelected(ids[0]);
    const timer = setTimeout(() => ids.forEach((id) => canvas.current?.pulse(id)), 60);
    setFocusReq(null);
    return () => clearTimeout(timer);
  }, [focusReq, graph, byId, project]);

  // Anything in the window can make a note pulse (PULSE_EVENT, see vault.ts).
  useEffect(() => {
    const on = (e: Event) => {
      const id = (e as CustomEvent<{ id: string }>).detail?.id;
      if (id && byId.has(id)) setFocusReq({ ids: [id], n: ++counter.current });
    };
    window.addEventListener(PULSE_EVENT, on);
    return () => window.removeEventListener(PULSE_EVENT, on);
  }, [byId]);

  const chat = useCallback((n: VaultNote) => onChat(notePrompt(n)), [onChat]);

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      if (searchOpen) setSearchOpen(false); // the search results close first
      else if (readerOpen) setReaderOpen(false);
      else if (selected) setSelected(null);
      else return;
      e.preventDefault();
    } else if (e.key === "Enter" && selected && (e.target as HTMLElement).dataset?.nodes !== undefined) {
      openNote(selected); // on the canvas: Enter reads the selected note
      e.preventDefault();
    }
  };

  const projects = useMemo(() => projectCounts(nodes), [nodes]);
  const tipoCounts = useMemo(() => {
    const m: Record<string, number> = {};
    const fromFacets = facets?.tipos ?? [];
    if (fromFacets.length > 0) for (const f of fromFacets) m[f.name.trim().toLowerCase()] = f.count;
    else for (const n of nodes) m[(n.tipo ?? "").trim().toLowerCase()] = (m[(n.tipo ?? "").trim().toLowerCase()] ?? 0) + 1;
    return m;
  }, [facets, nodes]);

  const stale = !!graph?.stale;
  const empty = !!graph && nodes.length === 0;
  const blocked = !graph && !!problem; // nothing to draw: the problem takes the page
  const showReader = readerOpen && !!note && !blocked;

  return (
    <div className="absolute inset-0 flex flex-col bg-bg" onKeyDown={onKeyDown} data-testid="vault">
      <div className="flex shrink-0 items-center gap-2 border-b border-line px-3 py-2">
        <Network className="size-4 shrink-0 text-accent-soft" aria-hidden />
        <h1 className="mr-1 shrink-0 text-[13px] font-semibold">{t("vault.title")}</h1>
        <SearchBox
          query={query}
          onQuery={setQuery}
          open={searchOpen}
          onOpen={setSearchOpen}
          disabled={!graph}
          onPick={(id) => {
            setSearchOpen(false);
            openNote(id);
          }}
          nodeTitle={(id) => byId.get(id)?.title ?? id}
        />
        <div className="ml-auto flex shrink-0 items-center gap-1">
          {stale && (
            <span title={graph?.fetchedAt ? t("vault.stale_title_from", { ago: agoText(graph.fetchedAt) }) : t("vault.stale_title")} className="rounded-md border border-[#ffb454]/30 bg-[#ffb454]/10 px-2 py-0.5 text-2xs font-medium text-[#ffb454]">
              {t("vault.stale")}
              {graph?.fetchedAt ? ` · ${agoText(graph.fetchedAt)}` : ""}
            </span>
          )}
          <ConnectionState status={status} graph={graph} problem={problem} loading={loading} />
          <ToolButton label={t("vault.notes_list_toggle")} on={listOpen} disabled={!graph} onClick={() => setListOpen((o) => !o)}>
            <ListTree className="size-4" />
          </ToolButton>
          <ToolButton label={showReader ? t("vault.hide_note") : t("vault.show_note")} on={showReader} disabled={!note || blocked} onClick={() => setReaderOpen((o) => !o)}>
            {showReader ? <PanelRightClose className="size-4" /> : <PanelRightOpen className="size-4" />}
          </ToolButton>
          <ToolButton label={t("vault.refresh")} disabled={loading} onClick={() => void load(true)}>
            <RefreshCw className={`size-4 ${loading ? "animate-spin" : ""}`} />
          </ToolButton>
        </div>
      </div>

      {graph && projects.length > 1 && (
        <div role="group" aria-label={t("vault.filter_project")} className="flex shrink-0 items-center gap-1.5 overflow-x-auto border-b border-line px-3 py-1.5 [scrollbar-width:none]">
          <Chip on={project === null} onClick={() => setProject(null)}>
            {t("vault.all")} <span className="ml-1 tabular-nums opacity-60">{nodes.length}</span>
          </Chip>
          {projects.map(([name, n]) => (
            <Chip key={name} on={project === name} onClick={() => setProject(project === name ? null : name)}>
              {projectLabel(name)} <span className="ml-1 tabular-nums opacity-60">{n}</span>
            </Chip>
          ))}
        </div>
      )}

      {stale && !problem && (
        <div role="status" className="flex shrink-0 items-center gap-3 border-b border-[#ffb454]/25 bg-[#ffb454]/8 px-3 py-1.5 text-xs text-[#ffb454]">
          <span className="min-w-0 flex-1 truncate">{graph?.fetchedAt ? t("vault.stale_bar_from", { ago: agoText(graph.fetchedAt) }) : t("vault.stale_bar")}</span>
          <button type="button" onClick={() => void load(true)} disabled={loading} className="shrink-0 underline-offset-2 hover:underline disabled:opacity-50">
            {t("common.retry")}
          </button>
        </div>
      )}
      {graph && problem && !blocked && <SoftProblem problem={problem} onRetry={() => void load(true)} onDismiss={() => setProblem(null)} busy={loading} />}

      <div className="relative flex min-h-0 flex-1">
        {listOpen && graph && (
          <NoteList
            nodes={nodes}
            project={project}
            query={query}
            selected={selected}
            onPick={openNote}
            onClose={() => setListOpen(false)}
          />
        )}
        <div className="relative min-w-0 flex-1">
          {blocked ? (
            <ProblemPage problem={problem!} onRetry={() => void load(true)} busy={loading} />
          ) : !graph ? (
            <GraphSkeleton />
          ) : empty ? (
            <div className="absolute inset-0 grid place-items-center p-6 text-center">
              <div className="max-w-xs space-y-2">
                <Network className="mx-auto size-7 text-muted-fg" />
                <h2 className="text-sm font-medium">{t("vault.empty_title")}</h2>
                <p className="text-xs text-muted-fg">{t("vault.empty_body")}</p>
                <button type="button" onClick={() => void load(true)} className="mt-1 inline-flex items-center gap-1.5 rounded-md border border-line-strong px-2.5 py-1 text-xs hover:bg-muted">
                  <RefreshCw className="size-3.5" /> {t("common.refresh")}
                </button>
              </div>
            </div>
          ) : (
            <VaultCanvas ref={canvas} graph={graph} project={project} selectedId={selected} active={active} tipoCounts={tipoCounts} onSelect={openNote} onWalk={select} onClear={() => setSelected(null)} />
          )}
        </div>
        {showReader && (
          <div className="relative w-[min(46%,30rem)] min-w-80 shrink-0">
            <VaultReader id={note!} byId={byId} onOpen={openNote} onClose={() => setReaderOpen(false)} onChat={chat} />
          </div>
        )}
      </div>
    </div>
  );
}

function ToolButton({ label, onClick, children, on, disabled }: { label: string; onClick: () => void; children: React.ReactNode; on?: boolean; disabled?: boolean }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      aria-pressed={on}
      disabled={disabled}
      onClick={onClick}
      className={`flex size-7 items-center justify-center rounded-md text-muted-fg transition-colors hover:bg-white/8 hover:text-fg disabled:opacity-40 disabled:hover:bg-transparent ${on ? "bg-white/10 text-fg" : ""}`}
    >
      {children}
    </button>
  );
}

function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={on}
      className={`shrink-0 rounded-full border px-2.5 py-0.5 text-xs whitespace-nowrap transition-colors ${on ? "border-accent/60 bg-accent/15 text-accent-soft" : "border-line text-muted-fg hover:border-line-strong hover:text-fg"}`}
    >
      {children}
    </button>
  );
}

function ConnectionState({ status, graph, problem, loading }: { status: VaultStatus | null; graph: VaultGraph | null; problem: VaultProblem | null; loading: boolean }) {
  const t = useT();
  const host = hostOf(status?.url ?? "");
  let dot = "bg-neutral-500";
  let text = t("vault.conn.connecting");
  if (graph && !graph.stale && !problem) {
    dot = "bg-emerald-500";
    text = host ? t("vault.conn.connected_host", { host }) : t("vault.conn.connected");
  } else if (graph?.stale) {
    dot = "bg-[#ffb454]";
    text = t("vault.conn.offline");
  } else if (problem) {
    dot = problem.kind === "unconfigured" ? "bg-neutral-500" : "bg-red-500";
    text =
      problem.kind === "unconfigured"
        ? t("vault.conn.not_set_up")
        : problem.kind === "token" || problem.kind === "forbidden"
          ? t("vault.conn.refused")
          : problem.kind === "rate"
            ? t("vault.conn.rate")
            : t("vault.conn.not_connected");
  } else if (!loading) {
    text = t("vault.conn.not_connected");
  }
  return (
    <span className="mr-1 flex items-center gap-1.5 text-2xs text-muted-fg max-md:hidden" role="status" aria-live="polite">
      <span className={`size-1.5 rounded-full ${dot} ${loading ? "animate-pulse" : ""}`} aria-hidden />
      <span className="max-w-48 truncate" title={status?.indexedAt ? t("vault.conn.indexed", { ago: agoText(status.indexedAt) }) : undefined}>
        {text}
      </span>
    </span>
  );
}

// ---- search --------------------------------------------------------------

function SearchBox({ query, onQuery, open, onOpen, onPick, disabled, nodeTitle }: { query: string; onQuery: (q: string) => void; open: boolean; onOpen: (o: boolean) => void; onPick: (id: string) => void; disabled: boolean; nodeTitle: (id: string) => string }) {
  const t = useT();
  const [hits, setHits] = useState<VaultHit[]>([]);
  const [failed, setFailed] = useState(false); // the last search failed: said in a toast
  const [busy, setBusy] = useState(false);
  const [at, setAt] = useState(-1);
  const box = useRef<HTMLDivElement>(null);
  const seq = useRef(0);
  const q = query.trim();

  useEffect(() => {
    setAt(-1);
    if (q.length < 2 || disabled) {
      setHits([]);
      setFailed(false);
      setBusy(false);
      return;
    }
    const mine = ++seq.current;
    setBusy(true);
    const timer = setTimeout(() => {
      VaultService.Search(q, 8).then(
        (r) => {
          if (mine !== seq.current) return;
          setHits(r ?? []);
          setFailed(false);
          setBusy(false);
        },
        (err) => {
          if (mine !== seq.current) return;
          setHits([]);
          setFailed(true);
          toasts.push({ ...errorToast(err), text: problemOf(err).text });
          setBusy(false);
        },
      );
    }, 250);
    return () => clearTimeout(timer);
  }, [q, disabled]);

  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && onOpen(false);
    window.addEventListener("mousedown", away);
    return () => window.removeEventListener("mousedown", away);
  }, [open, onOpen]);

  const listId = "vault-search-hits";
  const shown = open && q.length >= 2;

  return (
    <div ref={box} className="relative min-w-0 max-w-md flex-1">
      <Search className="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-fg" aria-hidden />
      <input
        role="combobox"
        aria-expanded={shown}
        aria-controls={listId}
        aria-activedescendant={at >= 0 ? `vault-hit-${at}` : undefined}
        aria-autocomplete="list"
        aria-label={t("vault.search.label")}
        disabled={disabled}
        value={query}
        placeholder={t("vault.search.placeholder")}
        onFocus={() => onOpen(true)}
        onChange={(e) => {
          onQuery(e.target.value);
          onOpen(true);
        }}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown" && hits.length) {
            setAt((i) => (i + 1) % hits.length);
            e.preventDefault();
          } else if (e.key === "ArrowUp" && hits.length) {
            setAt((i) => (i <= 0 ? hits.length : i) - 1);
            e.preventDefault();
          } else if (e.key === "Enter") {
            const hit = hits[at >= 0 ? at : 0];
            if (hit) onPick(hit.id);
            e.preventDefault();
          }
        }}
        className="h-7 w-full rounded-md border border-line bg-card pr-7 pl-7 text-[13px] outline-none placeholder:text-muted-fg focus:border-accent/60 disabled:opacity-50"
      />
      {query && (
        <button type="button" aria-label={t("vault.search.clear")} onClick={() => onQuery("")} className="absolute top-1/2 right-1.5 flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-fg hover:text-fg">
          {busy ? <LoaderCircle className="size-3.5 animate-spin" /> : <X className="size-3.5" />}
        </button>
      )}
      {shown && (
        <ul id={listId} role="listbox" aria-label={t("vault.search.results")} className="absolute top-full right-0 left-0 z-20 mt-1 max-h-80 overflow-y-auto rounded-lg border border-line-strong bg-sidebar p-1 shadow-xl shadow-black/50">
          {hits.map((h, i) => (
            <li key={h.id} id={`vault-hit-${i}`} role="option" aria-selected={i === at}>
              <button type="button" tabIndex={-1} onMouseEnter={() => setAt(i)} onClick={() => onPick(h.id)} className={`flex w-full flex-col gap-0.5 rounded px-2 py-1.5 text-left ${i === at ? "bg-white/8" : "hover:bg-white/5"}`}>
                <span className="truncate text-[13px] font-medium">{h.title || nodeTitle(h.id)}</span>
                {h.snippet && <span className="line-clamp-2 text-2xs text-muted-fg">{h.snippet}</span>}
              </button>
            </li>
          ))}
          {hits.length === 0 && <li className="px-2 py-1.5 text-xs text-muted-fg">{busy ? t("vault.search.searching") : failed ? "—" : t("vault.search.no_match")}
</li>}
        </ul>
      )}
    </div>
  );
}

// ---- the graph as text: the way in for a keyboard or a screen reader -------

function NoteList({ nodes, project, query, selected, onPick, onClose }: { nodes: VaultGraph["nodes"]; project: string | null; query: string; selected: string | null; onPick: (id: string) => void; onClose: () => void }) {
  const t = useT();
  const q = normalizeText(query);
  const rows = useMemo(
    () =>
      (nodes ?? [])
        .filter((n) => (!project || projectOf(n) === project) && (!q || normalizeText(n.title).includes(q)))
        .sort((a, b) => b.degree - a.degree || a.title.localeCompare(b.title))
        .slice(0, 300),
    [nodes, project, q],
  );
  return (
    <nav aria-label={t("vault.list.label")} className="flex w-64 shrink-0 flex-col border-r border-line bg-sidebar/50">
      <div className="flex items-center justify-between px-3 py-2 text-3xs font-semibold tracking-[0.12em] text-muted-fg uppercase">
        {t("vault.list.count", { count: rows.length })}
        <button type="button" aria-label={t("vault.list.close")} onClick={onClose} className="flex size-5 items-center justify-center rounded hover:text-fg">
          <X className="size-3.5" />
        </button>
      </div>
      <ul className="min-h-0 flex-1 overflow-y-auto p-1">
        {rows.map((n) => {
          const tipo = tipoMeta(n.tipo);
          return (
            <li key={n.id}>
              <button type="button" onClick={() => onPick(n.id)} aria-current={n.id === selected} className={`flex w-full items-center gap-2 rounded px-2 py-1 text-left text-[13px] hover:bg-white/6 ${n.id === selected ? "bg-white/10" : ""}`}>
                <Swatch color={tipo.color} shape={tipo.shape} />
                <span className={`min-w-0 flex-1 truncate ${n.estado === "arquivado" ? "opacity-50" : ""}`}>{n.title}</span>
                <span className="shrink-0 text-2xs text-muted-fg tabular-nums" title={t("vault.count.links", { count: n.degree })}>
                  {n.degree}
                </span>
              </button>
            </li>
          );
        })}
        {rows.length === 0 && <li className="px-2 py-2 text-xs text-muted-fg">{nodes?.length ? t("vault.search.no_match") : t("vault.list.empty")}</li>}
      </ul>
    </nav>
  );
}

// ---- when it does not work -------------------------------------------------

function useCountdown(seconds: number, key: unknown): number {
  const [left, setLeft] = useState(seconds);
  useEffect(() => {
    setLeft(seconds);
    if (seconds <= 0) return;
    const timer = setInterval(() => setLeft((s) => Math.max(0, s - 1)), 1000);
    return () => clearInterval(timer);
  }, [seconds, key]);
  return left;
}

const openVaultSettings = () => window.dispatchEvent(new Event(OPEN_VAULT_SETTINGS_EVENT));

function ProblemPage({ problem, onRetry, busy }: { problem: VaultProblem; onRetry: () => void; busy: boolean }) {
  const t = useT();
  const left = useCountdown(problem.waitSeconds ?? 0, problem);
  const map = {
    unconfigured: { icon: <Network className="size-7" />, title: t("vault.problem.unconfigured_title"), body: t("vault.problem.unconfigured_body"), settings: true, retry: false },
    token: { icon: <KeyRound className="size-7" />, title: t("vault.problem.token_title"), body: problem.text, settings: true, retry: true },
    forbidden: { icon: <ShieldX className="size-7" />, title: t("vault.problem.forbidden_title"), body: problem.text, settings: true, retry: true },
    rate: { icon: <Timer className="size-7" />, title: t("vault.problem.rate_title"), body: left > 0 ? t("vault.problem.rate_body", { count: left }) : problem.text, settings: false, retry: true },
    network: { icon: <ServerOff className="size-7" />, title: t("vault.problem.network_title"), body: problem.text, settings: false, retry: true },
    other: { icon: <ServerOff className="size-7" />, title: t("vault.problem.other_title"), body: problem.text, settings: false, retry: true },
  }[problem.kind];
  return (
    <div className="absolute inset-0 grid place-items-center p-6 text-center" role="alert">
      <div className="flex max-w-sm flex-col items-center gap-3">
        <div className="grid size-14 place-items-center rounded-2xl border border-line bg-white/4 text-muted-fg">{map.icon}</div>
        <h2 className="text-[15px] font-semibold">{map.title}</h2>
        <p className="text-xs text-muted-fg">{map.body}</p>
        <div className="flex gap-2 pt-1">
          {map.settings && (
            <button type="button" onClick={openVaultSettings} className="flex items-center gap-1.5 rounded-md bg-accent px-3 py-1.5 text-xs font-medium text-white hover:bg-accent/90">
              <SettingsIcon className="size-3.5" /> {t("vault.open_settings_vault")}
            </button>
          )}
          {map.retry && (
            <button type="button" onClick={onRetry} disabled={busy || (problem.kind === "rate" && left > 0)} className="flex items-center gap-1.5 rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-muted disabled:opacity-50">
              <RefreshCw className={`size-3.5 ${busy ? "animate-spin" : ""}`} /> {t("common.retry")}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

// A refresh that failed while a graph is on screen: the graph stays, a bar says why.
function SoftProblem({ problem, onRetry, onDismiss, busy }: { problem: VaultProblem; onRetry: () => void; onDismiss: () => void; busy: boolean }) {
  const t = useT();
  const left = useCountdown(problem.waitSeconds ?? 0, problem);
  return (
    <div role="alert" className="flex shrink-0 items-center gap-3 border-b border-[#ffb454]/25 bg-[#ffb454]/8 px-3 py-1.5 text-xs text-[#ffb454]">
      <span className="min-w-0 flex-1 truncate" title={problem.text}>
        {problem.kind === "rate" && left > 0 ? t("vault.problem.soft_rate", { time: fmt.unit(left, "second") }) : problem.text}
      </span>
      {(problem.kind === "token" || problem.kind === "forbidden") && (
        <button type="button" onClick={openVaultSettings} className="shrink-0 underline-offset-2 hover:underline">
          {t("vault.open_settings")}
        </button>
      )}
      <button type="button" onClick={onRetry} disabled={busy || (problem.kind === "rate" && left > 0)} className="shrink-0 underline-offset-2 hover:underline disabled:opacity-50">
        {t("common.retry")}
      </button>
      <button type="button" aria-label={t("vault.dismiss")} onClick={onDismiss} className="shrink-0 hover:text-fg">
        <X className="size-3.5" />
      </button>
    </div>
  );
}
