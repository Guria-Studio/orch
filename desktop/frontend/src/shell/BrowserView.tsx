import { useEffect, useRef, useState, type FormEvent } from "react";
import { ArrowLeft, ArrowRight, ExternalLink, RotateCw, X } from "lucide-react";
import { Browser } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { appOrigin, isAllowedURL, parseBrowserInput } from "../browserUrl";
import { back, canBack, canForward, forward, historyOf, navigate } from "../browserHistory";
import type { Tab } from "../tabs";
import { BrowserStart } from "./BrowserStart";
import { toastError } from "../toasts";
import { useT } from "../i18n";

export type BrowserTab = Extract<Tab, { kind: "browser" }>;

// How long a frame may stay silent before the banner offers the system browser.
const SLOW_MS = 8000;

const isWeb = (url: string) => /^https?:\/\//i.test(url);

// The workspace preview browser: a page inside the window, an iframe, for the
// project's running app and its local files. It is not a general browser: only
// http(s), about:blank and the app's own file route load (browserUrl.ts), the
// frame has no top-navigation right, and a site that forbids framing stays
// blank (the banner then offers the system browser). Back and forward walk the
// tab's own list of addresses, kept on the tab (browserHistory.ts): once a page
// is cross-origin the frame's own history is out of reach, so a link followed
// inside the page is not an entry.
export function BrowserView({ tab, root, onChange }: { tab: BrowserTab; root: string; onChange: (next: BrowserTab) => void }) {
  const t = useT();
  const hist = historyOf(tab);
  const url = tab.url;
  const allowed = !!url && isAllowedURL(url, appOrigin());
  const [text, setText] = useState(url);
  const [nonce, setNonce] = useState(0);
  const [hint, setHint] = useState("");
  const [slow, setSlow] = useState(false);
  const [dismissed, setDismissed] = useState(false);
  useEffect(() => setText(url), [url]);
  // A tab with no address yet (the new-tab menu's, ⇧⌘L's) starts in its
  // address bar. Keyed on the tab, not on mount: going from one browser tab to
  // a new one keeps this view mounted.
  const address = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!url) address.current?.focus();
  }, [tab.id]);

  // Silent for SLOW_MS (no load event): a blocked frame often never says so.
  useEffect(() => {
    setSlow(false);
    setDismissed(false);
    if (!allowed || url === "about:blank") return;
    const timer = setTimeout(() => setSlow(true), SLOW_MS);
    return () => clearTimeout(timer);
  }, [url, nonce, allowed]);

  const visit = (next: string) => {
    setHint("");
    if (next === url) return setNonce((n) => n + 1);
    onChange({ ...tab, url: next, history: navigate(hist, next) });
    if (isWeb(next)) Browser.Remember(next).catch(() => {});
  };
  const go = (e: FormEvent) => {
    e.preventDefault();
    const r = parseBrowserInput(text);
    if (r.ok) visit(r.url);
    else setHint(r.hint);
  };
  const step = (h: typeof hist) => {
    setHint("");
    onChange({ ...tab, url: h.stack[h.index] ?? "", history: h });
  };
  const external = () => Browser.OpenExternal(url).catch((err) => toastError(err));

  const nav = "flex size-6 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg disabled:opacity-30 disabled:hover:bg-transparent disabled:hover:text-muted-fg";
  return (
    <div className="flex h-full flex-col">
      <form onSubmit={go} className="flex shrink-0 items-center gap-1 border-b border-line px-2 py-1.5">
        <button type="button" aria-label={t("browser.back")} title={t("browser.back")} disabled={!canBack(hist)} className={nav} onClick={() => step(back(hist))}>
          <ArrowLeft className="size-3.5" />
        </button>
        <button type="button" aria-label={t("browser.forward")} title={t("browser.forward")} disabled={!canForward(hist)} className={nav} onClick={() => step(forward(hist))}>
          <ArrowRight className="size-3.5" />
        </button>
        <button type="button" aria-label={t("browser.reload")} title={t("browser.reload")} disabled={!allowed} className={nav} onClick={() => setNonce((n) => n + 1)}>
          <RotateCw className="size-3.5" />
        </button>
        <input
          ref={address}
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder={t("browser.address_placeholder")}
          aria-label={t("browser.address")}
          className="min-w-0 flex-1 rounded-md border border-line-strong bg-card px-2.5 py-1 font-mono text-xs outline-none select-text focus:border-accent"
        />
        <button type="button" aria-label={t("browser.open_external")} title={t("browser.open_external")} disabled={!isWeb(url)} className={nav} onClick={() => void external()}>
          <ExternalLink className="size-3.5" />
        </button>
      </form>
      {hint && <p role="status" className="shrink-0 border-b border-line px-3 py-1.5 text-xs text-amber-300">{hint}</p>}
      {allowed && slow && !dismissed && (
        <div role="status" className="flex shrink-0 items-center gap-3 border-b border-line bg-card px-3 py-1.5 text-xs">
          <span className="min-w-0 flex-1 truncate text-muted-fg">{t("browser.no_embed")}</span>
          {isWeb(url) && (
            <button type="button" onClick={() => void external()} className="shrink-0 rounded border border-line-strong px-2 py-0.5 hover:bg-white/10">
              {t("browser.open_external")}
            </button>
          )}
          <button type="button" aria-label={t("browser.dismiss_notice")} onClick={() => setDismissed(true)} className="shrink-0 text-muted-fg hover:text-fg">
            <X className="size-3.5" />
          </button>
        </div>
      )}
      {!url ? (
        <BrowserStart root={root} onOpen={visit} />
      ) : allowed ? (
        <iframe
          key={nonce}
          src={url}
          title={url}
          // No allow-top-navigation: a page cannot navigate the window away.
          // A page of the project (the app's own origin) also gets no
          // allow-same-origin, so it is an opaque origin even if the header
          // the route sends (CSP sandbox) were ever stripped on the way.
          sandbox={isWeb(url) ? "allow-scripts allow-forms allow-same-origin allow-popups" : "allow-scripts"}
          referrerPolicy="no-referrer"
          onLoad={() => setSlow(false)}
          className="min-h-0 flex-1 bg-white"
        />
      ) : (
        <div className="flex flex-1 items-center justify-center p-6 text-sm text-muted-fg">{t("browser.not_allowed")}</div>
      )}
    </div>
  );
}
