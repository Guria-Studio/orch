import { copyOrSay } from "../clipboard";
import { useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { Check, ChevronDown, ChevronRight, CircleAlert, CircleCheck, Copy, Info, TriangleAlert, X } from "lucide-react";
import { useT } from "../i18n";
import { detailText, hasDetail, paramsOf, toasts, type Toast, type ToastKind, type ToastStore } from "../toasts";

// The window's system messages (src/toasts.ts), drawn once at the app's root:
// a compact stack in the bottom-right corner, above the status bar. An error
// is announced at once (assertive) and stays until dismissed: it floats for a
// while and then folds into the status bar's item (NoticesItem), which opens
// the list of them here. A card in the list is not announced again. The rest
// are polite and go by themselves. "Details" opens what the translated text
// hides: the Go side's code, English message and params, with a copy button.

const ICON: Record<ToastKind, { Icon: typeof Info; tone: string; stripe: string }> = {
  error: { Icon: CircleAlert, tone: "text-red-400", stripe: "bg-red-500/80" },
  warning: { Icon: TriangleAlert, tone: "text-amber-300", stripe: "bg-amber-400/80" },
  info: { Icon: Info, tone: "text-accent-soft", stripe: "bg-accent/80" },
  success: { Icon: CircleCheck, tone: "text-emerald-400", stripe: "bg-emerald-500/80" },
};

const ITEM = "[data-notices-item]";
const item = () => document.querySelector<HTMLElement>(ITEM);

export function Toaster({ store = toasts, children }: { store?: ToastStore; children?: ReactNode }) {
  const t = useT();
  const { visible, waiting, folded, open } = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot);
  return (
    <section
      data-notices
      aria-label={t("toast.region")}
      className="pointer-events-none fixed right-3 bottom-[calc(var(--statusbar-h)+0.5rem)] z-[60] flex w-[360px] max-w-[calc(100vw-1.5rem)] flex-col items-stretch gap-2"
    >
      {children}
      {open && <NoticeList store={store} folded={folded} />}
      {visible.map((toast) => (
        <ToastCard key={toast.id} toast={toast} onDismiss={() => store.dismiss(toast.id)} onHold={(on) => store.hold(toast.id, on)} />
      ))}
      {waiting > 0 && <p className="pointer-events-auto self-end rounded-md bg-sidebar/90 px-2 py-0.5 text-2xs text-muted-fg shadow">{t("toast.waiting", { count: waiting })}</p>}
    </section>
  );
}

// The folded notices. Escape and a press outside close it, and the focus goes
// back to the status bar's item unless the press took it somewhere else.
function NoticeList({ store, folded }: { store: ToastStore; folded: readonly Toast[] }) {
  const t = useT();
  const closeAll = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    closeAll.current?.focus({ preventScroll: true });
    const key = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing) return;
      e.preventDefault();
      e.stopPropagation();
      store.setOpen(false);
      item()?.focus();
    };
    const press = (e: MouseEvent) => {
      if ((e.target as Element).closest("[data-notices]")) return;
      store.setOpen(false);
      // After the press has moved the focus.
      setTimeout(() => document.activeElement === document.body && item()?.focus());
    };
    document.addEventListener("keydown", key, true);
    document.addEventListener("mousedown", press);
    return () => {
      document.removeEventListener("keydown", key, true);
      document.removeEventListener("mousedown", press);
    };
  }, [store]);
  const title = t("toast.notices", { count: folded.length });
  return (
    <div role="group" aria-label={title} className="pointer-events-auto flex max-h-[60vh] flex-col rounded-lg border border-line-strong bg-card shadow-xl shadow-black/60">
      <div className="flex items-center justify-between gap-2 border-b border-line py-1 pr-1.5 pl-3">
        <span className="text-xs text-muted-fg">{title}</span>
        <button ref={closeAll} type="button" onClick={() => (store.dismissFolded(), item()?.focus())} className="rounded px-1.5 py-0.5 text-2xs text-muted-fg hover:bg-white/10 hover:text-fg">
          {t("toast.close_all")}
        </button>
      </div>
      <div className="flex min-h-0 flex-col gap-2 overflow-y-auto p-2 *:shrink-0">
        {folded.map((toast) => (
          <ToastCard
            key={toast.id}
            toast={toast}
            listed
            onDismiss={() => {
              store.dismiss(toast.id);
              closeAll.current?.focus({ preventScroll: true });
            }}
          />
        ))}
      </div>
    </div>
  );
}

/** The status bar's way to the folded notices; nothing while there are none. */
export function NoticesItem({ store = toasts }: { store?: ToastStore }) {
  const t = useT();
  const { folded, open } = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot);
  if (!folded.length) return null;
  return (
    <button type="button" data-notices data-notices-item aria-expanded={open} onClick={() => store.setOpen(!open)} className="flex shrink-0 items-center gap-1.5 rounded px-1.5 whitespace-nowrap hover:bg-white/10 hover:text-fg aria-expanded:bg-white/10 aria-expanded:text-fg">
      <CircleAlert aria-hidden className="size-3.5 text-red-400" />
      {t("toast.notices", { count: folded.length })}
    </button>
  );
}

// listed: in the folded list, where it is not news to announce.
function ToastCard({ toast, listed, onDismiss, onHold }: { toast: Toast; listed?: boolean; onDismiss: () => void; onHold?: (on: boolean) => void }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const { Icon, tone, stripe } = ICON[toast.kind];
  const error = toast.kind === "error";
  const details = hasDetail(toast);
  // Held while either is on it.
  const on = useRef({ pointer: false, focus: false });
  const hold = (what: "pointer" | "focus", to: boolean) => {
    on.current[what] = to;
    onHold?.(on.current.pointer || on.current.focus);
  };
  return (
    <div
      role={listed ? undefined : error ? "alert" : "status"}
      aria-live={listed ? undefined : error ? "assertive" : "polite"}
      aria-atomic={listed ? undefined : true}
      onPointerEnter={() => hold("pointer", true)}
      onPointerLeave={() => hold("pointer", false)}
      onFocus={() => hold("focus", true)}
      onBlur={(e) => !e.currentTarget.contains(e.relatedTarget) && hold("focus", false)}
      className="pointer-events-auto relative overflow-hidden rounded-lg border border-line-strong bg-sidebar shadow-xl shadow-black/50"
    >
      <span aria-hidden className={`absolute inset-y-0 left-0 w-0.5 ${stripe}`} />
      <div className="flex items-start gap-2 py-2 pr-1.5 pl-3">
        <Icon aria-hidden className={`mt-px size-4 shrink-0 ${tone}`} strokeWidth={1.75} />
        <div className="min-w-0 flex-1">
          <p className="text-xs leading-snug break-words text-fg/90 select-text">
            {toast.text}
            {toast.count > 1 && (
              <span title={t("toast.repeated", { count: toast.count })} className="ml-1.5 rounded bg-white/10 px-1 font-mono text-3xs text-muted-fg">
                ×{toast.count}
              </span>
            )}
          </p>
          {details && (
            <button type="button" aria-expanded={open} onClick={() => setOpen((v) => !v)} className="mt-1 flex items-center gap-0.5 text-2xs text-muted-fg hover:text-fg">
              {open ? <ChevronDown className="size-3" /> : <ChevronRight className="size-3" />}
              {open ? t("toast.hide_details") : t("toast.details")}
            </button>
          )}
          {details && open && <Details toast={toast} />}
        </div>
        <button type="button" aria-label={t("toast.dismiss")} title={t("toast.dismiss")} onClick={onDismiss} className="flex size-6 shrink-0 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
          <X className="size-3.5" />
        </button>
      </div>
    </div>
  );
}

function Details({ toast }: { toast: Toast }) {
  const t = useT();
  const [copied, setCopied] = useState(false);
  const params = paramsOf(toast.params);
  const copy = () => {
    void copyOrSay(detailText(toast)).then((ok) => ok && setCopied(true));
  };
  const row = "grid grid-cols-[4.5rem_1fr] gap-x-2";
  return (
    <div className="mt-1.5 rounded-md border border-line bg-bg/70 p-2 font-mono text-3xs leading-relaxed text-fg/80 select-text">
      <dl className="space-y-0.5">
        {toast.code && (
          <div className={row}>
            <dt className="text-muted-fg">{t("toast.code")}</dt>
            <dd className="break-all">{toast.code}</dd>
          </div>
        )}
        {toast.detail && (
          <div className={row}>
            <dt className="text-muted-fg">{t("toast.message")}</dt>
            <dd className="max-h-48 overflow-auto break-words whitespace-pre-wrap">{toast.detail}</dd>
          </div>
        )}
        {params.length > 0 && (
          <div className={row}>
            <dt className="text-muted-fg">{t("toast.params")}</dt>
            <dd>
              {params.map(([k, v]) => (
                <div key={k} className="break-all">
                  {k}={v}
                </div>
              ))}
            </dd>
          </div>
        )}
      </dl>
      <button type="button" onClick={copy} className="mt-1.5 flex items-center gap-1 rounded border border-line-strong px-1.5 py-0.5 font-sans text-2xs text-muted-fg hover:bg-white/8 hover:text-fg">
        {copied ? <Check className="size-3" /> : <Copy className="size-3" />}
        {copied ? t("common.copied") : t("toast.copy_details")}
      </button>
    </div>
  );
}
