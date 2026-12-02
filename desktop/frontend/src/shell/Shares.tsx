import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";
import { Check, Copy, ExternalLink, LoaderCircle, Radio, X } from "lucide-react";
import { Clipboard, Events } from "@wailsio/runtime";
import { Browser, Tunnels } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Share, ShareCapability, ShareFacts } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import { activeShares, openableURL, pollDelay, shareErrorText, shareWarnings } from "../shares";
import { codedText, errorText } from "../coded";
import { useT, type MessageKey } from "../i18n";

// Sharing a local port on the internet (the browser tab's Share button): the
// list kept in step with the backend, the confirmation dialog, the install
// guide when cloudflared is missing, and the badge that keeps an open tunnel
// visible everywhere. The rules (nothing is exposed without the confirmation
// token) live in desktop/tunnels.go; this is only the page.

const errText = errorText;

async function copyText(text: string) {
  try {
    await Clipboard.SetText(text);
  } catch {
    await navigator.clipboard.writeText(text);
  }
}

// The shares, refreshed when the backend says they changed, quickly while one
// is coming up and slowly while one is open. With nothing exposed nothing polls.
export function useShares() {
  const [shares, setShares] = useState<Share[]>([]);
  const refresh = useCallback(async () => {
    try {
      setShares((await Tunnels.List()) ?? []);
    } catch {
      /* the next refresh tries again */
    }
  }, []);
  useEffect(() => {
    void refresh();
    const off = Events.On("shares-changed", () => void refresh());
    return () => off?.();
  }, [refresh]);
  const delay = pollDelay(shares);
  useEffect(() => {
    if (delay == null) return;
    const timer = setTimeout(() => void refresh(), delay);
    return () => clearTimeout(timer);
  }, [shares, delay, refresh]);
  return { shares, refresh };
}

function CopyButton({ text, label }: { text: string; label: string }) {
  const [done, setDone] = useState(false);
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={() => {
        void copyText(text).then(() => {
          setDone(true);
          setTimeout(() => setDone(false), 1200);
        });
      }}
      className="flex size-6 shrink-0 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg"
    >
      {done ? <Check className="size-3.5 text-emerald-400" /> : <Copy className="size-3.5" />}
    </button>
  );
}

const STATE_LABEL: Record<string, MessageKey> = { starting: "share.state.starting", live: "share.state.live", failed: "share.state.failed", stopped: "share.state.stopped" };

// One share: its port, state and URL, with copy, open and the stop button. A
// failed one says why and is dismissed with the same button.
export function ShareRow({ share, onStop, onError }: { share: Share; onStop: (id: string) => void; onError: (msg: string) => void }) {
  const t = useT();
  const error = shareErrorText(share);
  const url = openableURL(share);
  const failed = share.state === "failed";
  return (
    <li className="rounded-lg border border-red-500/40 bg-red-500/5 p-3">
      <div className="flex items-center gap-2">
        <span className="font-mono text-[13px]">localhost:{share.port}</span>
        <span className="truncate text-xs text-muted-fg">{share.process}</span>
        <span className={`ml-auto flex shrink-0 items-center gap-1 text-2xs ${failed ? "text-red-300" : "text-fg/70"}`}>
          {share.state === "starting" && <LoaderCircle className="size-3 animate-spin" />}
          {STATE_LABEL[share.state] ? t(STATE_LABEL[share.state]) : share.state}
        </span>
        <button
          type="button"
          onClick={() => onStop(share.id)}
          className="shrink-0 rounded-md border border-red-400/60 bg-red-500/15 px-2.5 py-1 text-xs font-medium text-red-200 hover:bg-red-500/30"
        >
          {failed ? t("share.dismiss") : t("share.stop")}
        </button>
      </div>
      {url && (
        <div className="mt-2 flex items-center gap-1">
          <span className="min-w-0 flex-1 select-text truncate rounded border border-line bg-bg/60 px-2 py-1 font-mono text-xs" title={url}>
            {url}
          </span>
          <CopyButton text={url} label={t("share.copy_url")} />
          <button
            type="button"
            aria-label={t("browser.open_external")}
            title={t("browser.open_external")}
            onClick={() => Browser.OpenExternal(url).catch((e) => onError(errText(e)))}
            className="flex size-6 shrink-0 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg"
          >
            <ExternalLink className="size-3.5" />
          </button>
        </div>
      )}
      {error && <p className={`mt-2 break-words text-xs ${failed ? "text-red-300" : "text-amber-300"}`}>{error}</p>}
    </li>
  );
}

// "Sharing (N)": the always-visible list of what is open to the internet.
export function SharingStrip({ shares, onStop, onError }: { shares: Share[]; onStop: (id: string) => void; onError: (msg: string) => void }) {
  const t = useT();
  if (!shares.length) return null;
  const n = activeShares(shares).length;
  return (
    <section aria-label={t("share.sharing")}>
      <h3 className="mb-2 flex items-center gap-1.5 text-[11px] font-medium uppercase tracking-wide text-red-300">
        <Radio className="size-3" /> {t("share.sharing_count", { count: n })}
      </h3>
      <ul className="space-y-2">
        {shares.map((s) => (
          <ShareRow key={s.id} share={s} onStop={onStop} onError={onError} />
        ))}
      </ul>
    </section>
  );
}

// The sidebar's badge: shown while a port is open to the internet, whatever
// tab is on screen. It opens the same rows, with their stop buttons.
export function ShareBadge() {
  const t = useT();
  const { shares, refresh } = useShares();
  const [open, setOpen] = useState(false);
  const [error, setError] = useState("");
  const n = activeShares(shares).length;
  useEffect(() => {
    if (!shares.length) setOpen(false);
  }, [shares.length]);
  if (!shares.length) return null;
  const stop = (id: string) => {
    Tunnels.Stop(id)
      .catch((e) => setError(errText(e)))
      .finally(() => void refresh());
  };
  return (
    <div className="relative ml-auto">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-expanded={open}
        title={t("share.badge_title", { count: n })}
        className="flex items-center gap-1.5 rounded-md px-2 py-1 text-2xs font-medium text-red-300 hover:bg-white/8"
      >
        <span className="size-1.5 animate-pulse rounded-full bg-red-400" />
        {t("share.sharing_count", { count: n })}
      </button>
      {open && (
        <div className="absolute bottom-full right-0 z-40 mb-1 w-72 rounded-lg border border-line-strong bg-sidebar p-2 shadow-xl shadow-black/50">
          {error && <p className="mb-2 text-xs text-red-400">{error}</p>}
          <ul className="space-y-2">
            {shares.map((s) => (
              <ShareRow key={s.id} share={s} onStop={stop} onError={setError} />
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

export type ShareDialogState = { kind: "confirm"; facts: ShareFacts } | { kind: "install"; cap: ShareCapability };

const modal = "fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]";
const panel = "w-[34rem] max-w-[calc(100vw-2rem)] rounded-xl border border-line-strong bg-card p-5 shadow-2xl shadow-black/60";
const ghost = "rounded-md border border-line-strong px-3 py-1.5 text-sm hover:bg-white/10";

// Keeps Tab inside the dialog.
function trapTab(e: KeyboardEvent<HTMLElement>) {
  if (e.key !== "Tab") return;
  const items = [...e.currentTarget.querySelectorAll<HTMLElement>("button:not([disabled]), a[href], summary")];
  if (!items.length) return;
  const first = items[0];
  const last = items[items.length - 1];
  if (e.shiftKey && document.activeElement === first) {
    e.preventDefault();
    last.focus();
  } else if (!e.shiftKey && document.activeElement === last) {
    e.preventDefault();
    first.focus();
  }
}

export function ShareDialog({ state, shares, onClose, onChanged, onStop }: { state: ShareDialogState; shares: Share[]; onClose: () => void; onChanged: () => void; onStop: (id: string) => void }) {
  return (
    <div
      className={modal}
      role="presentation"
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
      onKeyDown={(e) => {
        if (e.key === "Escape") onClose();
        trapTab(e);
      }}
    >
      {state.kind === "confirm" ? <Confirm facts={state.facts} shares={shares} onClose={onClose} onChanged={onChanged} onStop={onStop} /> : <Install cap={state.cap} onClose={onClose} />}
    </div>
  );
}

function Confirm({ facts, shares, onClose, onChanged, onStop }: { facts: ShareFacts; shares: Share[]; onClose: () => void; onChanged: () => void; onStop: (id: string) => void }) {
  const t = useT();
  const [phase, setPhase] = useState<"confirm" | "creating" | "result">("confirm");
  const [shareId, setShareId] = useState("");
  const [error, setError] = useState("");
  const cancel = useRef<HTMLButtonElement>(null);
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => cancel.current?.focus(), []);
  useEffect(() => {
    if (phase === "result") close.current?.focus();
  }, [phase]);

  const create = async () => {
    setPhase("creating");
    setError("");
    try {
      const s = await Tunnels.Share(facts.root, facts.port, facts.token);
      setShareId(s.id);
      setPhase("result");
    } catch (err) {
      setError(errText(err));
      setPhase("confirm");
    } finally {
      onChanged();
    }
  };

  const share = shares.find((s) => s.id === shareId);
  if (phase === "result" && !share) {
    // Stopped from here or elsewhere: nothing left to show.
    return (
      <div role="dialog" aria-modal="true" aria-labelledby="share-title" className={panel}>
        <h2 id="share-title" className="mb-3 text-base font-semibold">
          {t("share.no_longer", { port: facts.port })}
        </h2>
        <div className="flex justify-end">
          <button ref={close} type="button" onClick={onClose} className={ghost}>
            {t("common.close")}
          </button>
        </div>
      </div>
    );
  }

  if (phase === "result" && share) {
    return (
      <div role="dialog" aria-modal="true" aria-labelledby="share-title" className={panel}>
        <h2 id="share-title" className="mb-3 text-base font-semibold">
          {t("share.sharing_port", { port: share.port })}
        </h2>
        <ul className="mb-4">
          <ShareRow share={share} onStop={onStop} onError={setError} />
        </ul>
        {error && <p className="mb-3 text-xs text-red-400">{error}</p>}
        <p className="mb-4 text-xs text-muted-fg">{t("share.result_note")}</p>
        <div className="flex justify-end">
          <button ref={close} type="button" onClick={onClose} className={ghost}>
            {t("common.close")}
          </button>
        </div>
      </div>
    );
  }

  const busy = phase === "creating";
  return (
    <div role="alertdialog" aria-modal="true" aria-labelledby="share-title" aria-describedby="share-warnings" className={panel}>
      <div className="mb-3 flex items-start gap-3">
        <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-red-500/15 text-red-300">
          <Radio className="size-5" />
        </div>
        <div className="min-w-0 flex-1">
          <h2 id="share-title" className="text-base font-semibold tracking-tight">
            {t("share.confirm_title", { port: facts.port })}
          </h2>
          <p className="truncate text-2xs text-muted-fg">{t("share.process", { process: facts.process })}</p>
        </div>
        <button type="button" aria-label={t("common.cancel")} onClick={onClose} className="rounded p-1 text-muted-fg hover:bg-white/10 hover:text-fg">
          <X className="size-4" />
        </button>
      </div>
      <ul id="share-warnings" className="mb-3 list-disc space-y-1.5 pl-5 text-[13px] text-fg/90">
        {shareWarnings(facts).map((w) => (
          <li key={w}>{w}</li>
        ))}
      </ul>
      <p className="mb-1 text-2xs text-muted-fg">{t("share.will_run")}</p>
      <pre className="mb-4 select-text overflow-x-auto rounded-lg border border-line bg-bg/60 px-2.5 py-2 font-mono text-2xs">{facts.command}</pre>
      {error && <p role="alert" className="mb-3 break-words text-xs text-red-400">{error}</p>}
      <div className="flex justify-end gap-2">
        <button ref={cancel} type="button" onClick={onClose} className={ghost}>
          {t("common.cancel")}
        </button>
        <button
          type="button"
          disabled={busy}
          onClick={() => void create()}
          className="flex items-center gap-1.5 rounded-md bg-red-500/90 px-3 py-1.5 text-sm font-medium text-white hover:bg-red-500 disabled:opacity-60"
        >
          {busy && <LoaderCircle className="size-3.5 animate-spin" />}
          {t("share.create")}
        </button>
      </div>
    </div>
  );
}

// cloudflared is missing (or a config file blocks quick tunnels): the guide,
// and nothing else. orch installs nothing.
function Install({ cap, onClose }: { cap: ShareCapability; onClose: () => void }) {
  const t = useT();
  const [introBefore, introAfter = ""] = t("share.install.intro").split("{cloudflared}");
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => close.current?.focus(), []);
  const guides = [...(cap.guides ?? [])].sort((a, b) => Number(b.id === cap.recommendedGuide) - Number(a.id === cap.recommendedGuide));
  return (
    <div role="dialog" aria-modal="true" aria-labelledby="share-title" className={`${panel} max-h-[85vh] overflow-y-auto`}>
      <div className="mb-3 flex items-start gap-3">
        <h2 id="share-title" className="min-w-0 flex-1 text-base font-semibold tracking-tight">
          {cap.reason === "binary_missing" ? t("share.install.missing_title") : t("share.install.blocked_title")}
        </h2>
        <button type="button" aria-label={t("common.close")} onClick={onClose} className="rounded p-1 text-muted-fg hover:bg-white/10 hover:text-fg">
          <X className="size-4" />
        </button>
      </div>
      {cap.reason === "binary_missing" ? (
        <>
          <p className="mb-3 text-[13px] text-fg/85">
            {introBefore}
            <span className="font-mono">cloudflared</span>
            {introAfter}
          </p>
          <div className="space-y-2">
            {guides.map((g, i) => (
              <details key={g.id} open={i === 0} className="rounded-lg border border-line bg-bg/40 px-3 py-2">
                <summary className="cursor-pointer text-[13px] font-medium">{g.label}</summary>
                <ol className="mt-2 space-y-2">
                  {(g.steps ?? []).map((s) => (
                    <li key={s.title}>
                      <p className="mb-1 text-2xs text-muted-fg">{s.title}</p>
                      <div className="flex items-start gap-1">
                        <pre className="min-w-0 flex-1 select-text overflow-x-auto rounded border border-line bg-bg/60 px-2 py-1.5 font-mono text-2xs">{s.command}</pre>
                        <CopyButton text={s.command} label={t("share.install.copy_command")} />
                      </div>
                    </li>
                  ))}
                </ol>
              </details>
            ))}
          </div>
          {cap.docsUrl && (
            <button type="button" onClick={() => void Browser.OpenExternal(cap.docsUrl).catch(() => {})} className="mt-3 text-xs text-muted-fg underline hover:text-fg">
              {t("share.install.docs")}
            </button>
          )}
        </>
      ) : (
        <p className="mb-3 break-words text-[13px] text-fg/85">{cap.blockerPath ? codedText("share.config_blocked", { path: cap.blockerPath }, cap.blocker) : cap.blocker}</p>
      )}
      <div className="mt-4 flex justify-end">
        <button ref={close} type="button" onClick={onClose} className={ghost}>
          {t("common.close")}
        </button>
      </div>
    </div>
  );
}
