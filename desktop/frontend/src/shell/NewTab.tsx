import { useEffect, useRef, useState, type FormEvent } from "react";
import { ArrowLeft, ArrowRight, Globe, MessageSquarePlus, Plus, RotateCw, Sparkles, SquareTerminal } from "lucide-react";
import { ChatService } from "../../bindings/github.com/Guria-Studio/orch/desktop";

// What the "+" menu opens: a conversation with an agent, or a browser tab.
export type NewTabChoice = { kind: "chat"; agent?: string } | { kind: "browser"; url?: string } | { kind: "terminal" };

// Turns what was typed into a URL: a bare host gets https (http for
// localhost), anything else stays as typed.
export function toURL(text: string): string {
  const t = text.trim();
  if (!t) return "";
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(t)) return t;
  if (/^(localhost|127\.0\.0\.1|\[::1\])(:\d+)?(\/|$)/i.test(t)) return `http://${t}`;
  return `https://${t}`;
}
const looksLikeURL = (t: string) => /^[a-z][a-z0-9+.-]*:\/\//i.test(t) || /^[^\s/]+\.[^\s/]+|^localhost(:\d+)?/i.test(t.trim());

// The "+" after the tabs, after Orca's: a search box, quick actions, then the
// agents the folder can talk to. Typing a URL and Enter opens it in a tab.
export function NewTabMenu({ root, onPick }: { root: string; onPick: (c: NewTabChoice) => void }) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [agents, setAgents] = useState<string[]>([]);
  // The menu is fixed at the button: the tab strip scrolls sideways, and an
  // overflow box clips anything absolute inside it.
  const [at, setAt] = useState({ top: 0, left: 0 });
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    setQ("");
    if (root) void ChatService.Agents(root).then((ids) => setAgents(ids ?? []), () => setAgents([]));
    const away = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    window.addEventListener("mousedown", away);
    window.addEventListener("keydown", esc);
    return () => {
      window.removeEventListener("mousedown", away);
      window.removeEventListener("keydown", esc);
    };
  }, [open, root]);

  const pick = (c: NewTabChoice) => {
    setOpen(false);
    onPick(c);
  };
  const shown = agents.filter((a) => a.toLowerCase().includes(q.trim().toLowerCase()));
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (looksLikeURL(q)) pick({ kind: "browser", url: toURL(q) });
    else if (shown[0]) pick({ kind: "chat", agent: shown[0] });
  };
  const row = "flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-[13px] hover:bg-white/5";

  return (
    <div ref={box} className="relative shrink-0 self-center" style={{ ["--wails-draggable" as string]: "no-drag" }}>
      <button type="button" aria-label="New tab" title="New tab" onClick={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          setAt({ top: r.bottom + 4, left: Math.min(r.left, window.innerWidth - 296) });
          setOpen((o) => !o);
        }} className="flex size-6 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
        <Plus className="size-3.5" />
      </button>
      {open && (
        <div style={{ top: at.top, left: at.left }} className="fixed z-50 w-72 rounded-lg border border-line-strong bg-sidebar p-1 shadow-xl shadow-black/50">
          <form onSubmit={submit}>
            <input
              autoFocus
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder="Search agents, or a URL"
              aria-label="Search agents, or a URL"
              className="w-full rounded bg-transparent px-2 py-1.5 text-[13px] outline-none placeholder:text-muted-fg"
            />
          </form>
          <div className="my-1 flex gap-1 border-y border-line px-1 py-1">
            <button type="button" title="Terminal" aria-label="Terminal" disabled={!root} onClick={() => pick({ kind: "terminal" })} className="flex size-7 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg disabled:opacity-40">
              <SquareTerminal className="size-4" />
            </button>
            <button type="button" title="Browser" aria-label="Browser" onClick={() => pick({ kind: "browser", url: looksLikeURL(q) ? toURL(q) : "" })} className="flex size-7 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
              <Globe className="size-4" />
            </button>
            <button type="button" title="New conversation" aria-label="New conversation" onClick={() => pick({ kind: "chat" })} className="flex size-7 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
              <MessageSquarePlus className="size-4" />
            </button>
          </div>
          <ul className="max-h-72 overflow-y-auto">
            {shown.map((a) => (
              <li key={a}>
                <button type="button" className={row} onClick={() => pick({ kind: "chat", agent: a })}>
                  <Sparkles className="size-3.5 text-accent-soft" /> <span className="truncate font-mono">{a}</span>
                </button>
              </li>
            ))}
            {shown.length === 0 && <li className="px-2 py-1.5 text-xs text-muted-fg">{root ? (q ? "No agent matches. Enter opens it as a URL." : "No agents configured.") : "Add a folder to talk to an agent."}</li>}
          </ul>
        </div>
      )}
    </div>
  );
}

// A page inside the window. ponytail: an iframe, so sites that forbid framing
// (X-Frame-Options / CSP frame-ancestors) stay blank; localhost dev servers and
// orch's own dashboard work. A native child webview if that ever matters.
export function BrowserView({ url, onNavigate }: { url: string; onNavigate: (url: string) => void }) {
  const [text, setText] = useState(url);
  const [nonce, setNonce] = useState(0);
  const frame = useRef<HTMLIFrameElement>(null);
  useEffect(() => setText(url), [url]);
  const go = (e: FormEvent) => {
    e.preventDefault();
    const next = toURL(text);
    if (next === url) setNonce((n) => n + 1);
    else if (next) onNavigate(next);
  };
  // Back/forward reach the frame's history only while it is same-origin.
  const history = (step: number) => {
    try {
      frame.current?.contentWindow?.history.go(step);
    } catch {
      // cross-origin: the frame keeps its history to itself
    }
  };
  const nav = "flex size-6 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg";
  return (
    <div className="flex h-full flex-col">
      <form onSubmit={go} className="flex shrink-0 items-center gap-1 border-b border-line px-2 py-1.5">
        <button type="button" aria-label="Back" className={nav} onClick={() => history(-1)}>
          <ArrowLeft className="size-3.5" />
        </button>
        <button type="button" aria-label="Forward" className={nav} onClick={() => history(1)}>
          <ArrowRight className="size-3.5" />
        </button>
        <button type="button" aria-label="Reload" className={nav} onClick={() => setNonce((n) => n + 1)}>
          <RotateCw className="size-3.5" />
        </button>
        <input
          autoFocus={!url}
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="Type a URL: localhost:5173, example.com"
          aria-label="URL"
          className="min-w-0 flex-1 rounded-md border border-line-strong bg-card px-2.5 py-1 font-mono text-xs outline-none select-text focus:border-accent"
        />
      </form>
      {url ? (
        <iframe key={nonce} ref={frame} src={url} title={url} className="min-h-0 flex-1 bg-white" />
      ) : (
        <div className="flex flex-1 items-center justify-center text-sm text-muted-fg">Type an address above.</div>
      )}
    </div>
  );
}
