import { useCallback, useEffect, useMemo, useRef, useState, type ComponentProps, type MouseEvent, type ReactNode } from "react";
import ReactMarkdown, { defaultUrlTransform, type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { Browser } from "@wailsio/runtime";
import { AlertTriangle, ArchiveX, Bug, CalendarDays, CircleCheck, CircleQuestionMark, Flame, Info, Lightbulb, Link2Off, LoaderCircle, MessageSquareText, Pencil, Quote, RefreshCw, X, type LucideIcon } from "lucide-react";
import { Vault } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { VaultNode, VaultNote } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { problemOf, tipoMeta } from "../vault";
import { alvoDeLinkMarkdown, remarkCallouts, remarkWikilinks, removeLeadingH1, resolveTarget, titleOfId, WIKI_PREFIX } from "../vaultMarkdown";
import { Code } from "./Code";
import { Swatch } from "./VaultGraph";

// A note of the vault, read-only, after the Onboard NSD site's reader
// (github.com/Condor-Martech/onboard-nsd, src/components/note-reader.tsx,
// used with its owners' permission): wikilinks and relative links resolved
// against the note's own links, callouts, a metadata header, backlinks. Left
// out on purpose: mermaid diagrams (no renderer here: shown as code) and CSV
// tables. Raw HTML is never rendered.

const CALLOUT_ICONS: Record<string, LucideIcon> = {
  note: Pencil,
  info: Info,
  tip: Lightbulb,
  hint: Lightbulb,
  success: CircleCheck,
  check: CircleCheck,
  warning: AlertTriangle,
  caution: AlertTriangle,
  important: Flame,
  danger: Flame,
  error: Flame,
  failure: Flame,
  bug: Bug,
  question: CircleQuestionMark,
  faq: CircleQuestionMark,
  quote: Quote,
  cite: Quote,
};

const urlTransform = (url: string) => (url.startsWith(WIKI_PREFIX) ? url : defaultUrlTransform(url));

function when(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" });
}

type State = { id: string; note?: VaultNote; error?: string; notFound?: boolean };

export function VaultReader({ id, byId, onOpen, onClose, onChat }: { id: string; byId: Map<string, VaultNode>; onOpen: (id: string) => void; onClose: () => void; onChat: (note: VaultNote) => Promise<void> }) {
  const [res, setRes] = useState<State | null>(null);
  const [attempt, setAttempt] = useState(0);
  const scroller = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let live = true;
    setRes(null);
    Vault.Note(id).then(
      (note) => live && setRes({ id, note }),
      (err) => {
        if (!live) return;
        const text = problemOf(err).text;
        setRes({ id, error: text, notFound: /not found|not a note id/i.test(text) });
      },
    );
    return () => {
      live = false;
    };
  }, [id, attempt]);
  useEffect(() => scroller.current?.scrollTo({ top: 0 }), [id]);

  const note = res?.id === id ? res.note : undefined;
  const failed = res?.id === id ? res : undefined;

  return (
    <aside aria-label="Note" className="relative flex h-full min-h-0 flex-col border-l border-line bg-bg" data-testid="vault-reader">
      <div className="flex shrink-0 items-center gap-2 border-b border-line px-3 py-2">
        <span className="min-w-0 flex-1 truncate font-mono text-2xs text-muted-fg" title={id}>
          {id}
        </span>
        {note && <ChatButton note={note} onChat={onChat} />}
        <button type="button" aria-label="Close note (Esc)" title="Close note (Esc)" onClick={onClose} className="flex size-7 items-center justify-center rounded-md text-muted-fg hover:bg-white/8 hover:text-fg">
          <X className="size-4" />
        </button>
      </div>
      <div ref={scroller} className="min-h-0 flex-1 overflow-y-auto select-text">
        <article className="px-5 pt-5 pb-14">
          {failed?.error ? (
            <div role="alert" className="mt-10 flex flex-col items-center gap-3 text-center">
              <Link2Off className="size-6 text-muted-fg" />
              <h2 className="text-sm font-medium">{failed.notFound ? "This note no longer exists" : "The note could not be opened"}</h2>
              <p className="max-w-xs text-xs text-muted-fg">{failed.notFound ? "It may have been renamed or removed from the vault." : failed.error}</p>
              {!failed.notFound && (
                <button type="button" onClick={() => setAttempt((a) => a + 1)} className="flex items-center gap-1.5 rounded-md border border-line-strong px-2.5 py-1 text-xs hover:bg-muted">
                  <RefreshCw className="size-3.5" /> Retry
                </button>
              )}
            </div>
          ) : !note ? (
            <ReaderSkeleton />
          ) : (
            <>
              <Header note={note} />
              {note.estado === "arquivado" && (
                <div role="note" className="my-4 flex items-start gap-2.5 rounded-lg border border-[#ffb454]/30 bg-[#ffb454]/10 px-3 py-2.5 text-xs text-[#ffb454]">
                  <ArchiveX className="mt-0.5 size-4 shrink-0" />
                  <div>
                    <strong className="font-semibold">Archived note: not a source of truth.</strong>
                    <p className="mt-0.5 text-[#ffb454]/80">Use it as history only; check the active note before acting.</p>
                  </div>
                </div>
              )}
              <Body note={note} onOpen={onOpen} />
              {note.truncated && (
                <p role="note" className="mt-4 rounded-md border border-line bg-card/60 px-3 py-2 text-xs text-muted-fg">
                  This note is long: only its first part is shown here.
                </p>
              )}
              <Backlinks note={note} byId={byId} onOpen={onOpen} />
            </>
          )}
        </article>
      </div>
    </aside>
  );
}

// "Chat about this": the window's own conversation, opened with the note. A
// refusal (no folder, no agent) is said right here.
function ChatButton({ note, onChat }: { note: VaultNote; onChat: (note: VaultNote) => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => setError(""), [note.id]);
  const go = async () => {
    setBusy(true);
    setError("");
    try {
      await onChat(note);
    } catch (err) {
      setError(String((err as Error)?.message ?? err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <button type="button" onClick={() => void go()} disabled={busy} className="flex shrink-0 items-center gap-1.5 rounded-md bg-accent px-2.5 py-1 text-xs font-medium text-white hover:bg-accent/90 disabled:opacity-60">
        {busy ? <LoaderCircle className="size-3.5 animate-spin" /> : <MessageSquareText className="size-3.5" />} Chat about this
      </button>
      {error && (
        <div role="alert" className="absolute top-12 right-3 left-3 z-10 rounded-md border border-red-500/30 bg-red-950/90 px-3 py-2 text-xs text-red-200 shadow-lg" onClick={() => setError("")}>
          {error}
        </div>
      )}
    </>
  );
}

function Header({ note }: { note: VaultNote }) {
  const t = tipoMeta(note.tipo);
  const archived = note.estado === "arquivado";
  return (
    <header className="mb-3">
      <div className="mb-3 flex flex-wrap items-center gap-1.5 text-2xs">
        {note.projeto && <span className="rounded-md border border-line bg-white/4 px-2 py-0.5 text-muted-fg">{note.projeto}</span>}
        {note.tipo && (
          <span className="flex items-center gap-1.5 rounded-md border border-line bg-white/4 px-2 py-0.5 text-muted-fg">
            <Swatch color={t.color} shape={t.shape} /> {t.label}
          </span>
        )}
        {note.estado && (
          <span className={`rounded-md border px-2 py-0.5 font-mono tracking-wide uppercase ${archived ? "border-[#ffb454]/30 bg-[#ffb454]/10 text-[#ffb454]" : "border-emerald-400/25 bg-emerald-400/10 text-emerald-300"}`}>{note.estado}</span>
        )}
        {note.atualizado && (
          <span className="ml-auto flex items-center gap-1 text-muted-fg">
            <CalendarDays className="size-3.5" /> Updated {when(note.atualizado)}
          </span>
        )}
      </div>
      <h1 className="text-xl leading-tight font-semibold tracking-tight">{note.title}</h1>
    </header>
  );
}

function Body({ note, onOpen }: { note: VaultNote; onOpen: (id: string) => void }) {
  const links = useMemo(() => note.links ?? [], [note.links]);
  const components = useMemo<Components>(() => {
    const go = (id: string) => (e: MouseEvent) => {
      e.preventDefault();
      onOpen(id);
    };
    const link = (id: string | null, children: ReactNode, target: string) =>
      id ? (
        <a href={`#${encodeURIComponent(id)}`} data-wikilink="ok" onClick={go(id)} className="cursor-pointer text-[#8fb4ff] no-underline decoration-[#8fb4ff]/40 hover:underline" title={id}>
          {children}
        </a>
      ) : (
        <span className="cursor-help border-b border-dashed border-muted-fg/50 text-muted-fg" title={`"${target || "anchor"}" is not among this note's links`}>
          {children}
        </span>
      );
    return {
      a({ href = "", children }) {
        if (href.startsWith(WIKI_PREFIX)) {
          const target = decodeURIComponent(href.slice(WIKI_PREFIX.length));
          return link(resolveTarget(target, links), children, target);
        }
        const md = alvoDeLinkMarkdown(href);
        if (md !== null) return link(resolveTarget(md, links), children, md);
        if (/^https?:\/\//i.test(href)) {
          return (
            <a href={href} onClick={(e) => (e.preventDefault(), void Browser.OpenURL(href))} className="cursor-pointer">
              {children}
            </a>
          );
        }
        return <span>{children}</span>; // an anchor or a path with nowhere to go
      },
      blockquote(props) {
        const p = props as ComponentProps<"blockquote"> & { "data-callout"?: string; "data-callout-title"?: string };
        const kind = p["data-callout"];
        if (!kind) return <blockquote>{p.children}</blockquote>;
        const Icon = CALLOUT_ICONS[kind] ?? Pencil;
        const tone = kind === "warning" || kind === "caution" || kind === "important" ? "#ffb454" : kind === "danger" || kind === "error" || kind === "bug" || kind === "failure" ? "#ff8fab" : kind === "success" || kind === "check" ? "#4fd1c5" : "#6c9bff";
        return (
          <aside role="note" className="not-prose my-3 rounded-lg border px-3 py-2 text-[13px]" style={{ borderColor: `${tone}40`, background: `${tone}12` }}>
            <div className="mb-1 flex items-center gap-1.5 text-xs font-semibold" style={{ color: tone }}>
              <Icon className="size-3.5" />
              {p["data-callout-title"]}
            </div>
            <div className="[&>*:first-child]:mt-0 [&>*:last-child]:mb-0">{p.children}</div>
          </aside>
        );
      },
      pre: ({ children }) => <>{children}</>,
      code({ className, children }) {
        const text = String(children ?? "");
        const lang = /language-([\w+-]+)/.exec(className ?? "")?.[1] ?? null;
        if (!lang && !text.includes("\n")) return <code className="rounded bg-muted px-1 py-0.5 font-mono text-[0.85em] text-fg">{children}</code>;
        return (
          <div className="not-prose my-3 overflow-x-auto rounded-lg border border-line bg-[#0d1117] p-3">
            {lang === "mermaid" && <div className="mb-1 text-3xs text-muted-fg">mermaid diagram, shown as code</div>}
            <Code code={text.replace(/\n$/, "")} lang={lang === "mermaid" ? null : lang} />
          </div>
        );
      },
      h1: ({ children }) => <h2>{children}</h2>, // the note's title is the page's h1
      table: ({ children }) => (
        <div className="not-prose my-3 overflow-x-auto">
          <table className="w-full border-collapse text-[13px] [&_td]:border [&_td]:border-line [&_td]:px-2 [&_td]:py-1 [&_th]:border [&_th]:border-line [&_th]:bg-muted/50 [&_th]:px-2 [&_th]:py-1 [&_th]:text-left">{children}</table>
        </div>
      ),
      img: ({ alt }) => <span className="text-muted-fg">[image{alt ? `: ${alt}` : ""}]</span>,
    };
  }, [links, onOpen]);
  const content = useMemo(() => removeLeadingH1(note.content, note.title), [note.content, note.title]);
  return (
    <div className="prose prose-sm prose-invert max-w-none prose-headings:font-semibold prose-pre:bg-transparent prose-pre:p-0 prose-code:before:content-none prose-code:after:content-none" data-testid="vault-note-body">
      <ReactMarkdown remarkPlugins={[remarkGfm, remarkWikilinks, remarkCallouts]} urlTransform={urlTransform} components={components}>
        {content}
      </ReactMarkdown>
    </div>
  );
}

function Backlinks({ note, byId, onOpen }: { note: VaultNote; byId: Map<string, VaultNode>; onOpen: (id: string) => void }) {
  const ids = note.backlinks ?? [];
  const label = useCallback((id: string) => byId.get(id)?.title ?? titleOfId(id), [byId]);
  return (
    <section aria-labelledby="vault-backlinks" className="mt-8 rounded-xl border border-line bg-white/2 p-1">
      <h2 id="vault-backlinks" className="flex items-center gap-2 px-3 pt-2.5 pb-1 text-3xs font-semibold tracking-[0.14em] text-muted-fg uppercase">
        Backlinks <span className="rounded-full bg-white/8 px-1.5 font-mono tabular-nums">{ids.length}</span>
      </h2>
      {ids.length === 0 ? (
        <p className="px-3 pt-1 pb-3 text-xs text-muted-fg">No note points here yet.</p>
      ) : (
        <ul className="p-1">
          {ids.map((id) => {
            const b = byId.get(id);
            const t = tipoMeta(b?.tipo);
            return (
              <li key={id}>
                <button type="button" onClick={() => onOpen(id)} className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-left text-[13px] hover:bg-white/6">
                  <Swatch color={t.color} shape={t.shape} />
                  <span className={`min-w-0 truncate ${b?.estado === "arquivado" ? "opacity-50" : ""}`}>{label(id)}</span>
                  {b?.projeto && <span className="ml-auto shrink-0 truncate text-2xs text-muted-fg">{b.projeto}</span>}
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

function ReaderSkeleton() {
  return (
    <div aria-busy="true" aria-label="Loading the note" role="status" className="space-y-3">
      <div className="h-4 w-40 animate-pulse rounded bg-muted" />
      <div className="h-7 w-3/4 animate-pulse rounded bg-muted" />
      <div className="space-y-2 pt-4">
        {[100, 92, 96, 70, 100, 88, 60].map((w, i) => (
          <div key={i} className="h-3 animate-pulse rounded bg-muted/70" style={{ width: `${w}%` }} />
        ))}
      </div>
    </div>
  );
}
