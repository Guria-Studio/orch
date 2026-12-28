import { copyOrSay } from "../clipboard";
import { useState, useSyncExternalStore, type ReactNode } from "react";
import { Check, ChevronDown, ChevronRight, CircleAlert, CircleCheck, Copy, Info, TriangleAlert, X } from "lucide-react";
import { useT } from "../i18n";
import { detailText, hasDetail, paramsOf, toasts, type Toast, type ToastKind, type ToastStore } from "../toasts";

// The window's system messages (src/toasts.ts), drawn once at the app's root:
// a compact stack at the right, in a strip of its own above the status bar. It
// takes that room from the window rather than floating over it, so a message
// that stays never covers a button or a text box. An error
// is announced at once (assertive) and stays until dismissed; the rest are
// polite and go by themselves. "Details" opens what the translated text
// hides: the Go side's code, English message and params, with a copy button.

const ICON: Record<ToastKind, { Icon: typeof Info; tone: string; stripe: string }> = {
  error: { Icon: CircleAlert, tone: "text-red-400", stripe: "bg-red-500/80" },
  warning: { Icon: TriangleAlert, tone: "text-amber-300", stripe: "bg-amber-400/80" },
  info: { Icon: Info, tone: "text-accent-soft", stripe: "bg-accent/80" },
  success: { Icon: CircleCheck, tone: "text-emerald-400", stripe: "bg-emerald-500/80" },
};

export function Toaster({ store = toasts, children }: { store?: ToastStore; children?: ReactNode }) {
  const t = useT();
  const { visible, waiting } = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot);
  return (
    <section
      aria-label={t("toast.region")}
      // relative and z: still in front of a dialog's backdrop.
      className="pointer-events-none relative z-[60] flex max-h-[40%] w-[372px] max-w-full shrink-0 flex-col items-stretch gap-2 self-end overflow-y-auto px-1.5 py-1.5 empty:hidden *:shrink-0"
    >
      {children}
      {visible.map((toast) => (
        <ToastCard key={toast.id} toast={toast} onDismiss={() => store.dismiss(toast.id)} />
      ))}
      {waiting > 0 && <p className="pointer-events-auto self-end rounded-md bg-sidebar/90 px-2 py-0.5 text-2xs text-muted-fg shadow">{t("toast.waiting", { count: waiting })}</p>}
    </section>
  );
}

function ToastCard({ toast, onDismiss }: { toast: Toast; onDismiss: () => void }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const { Icon, tone, stripe } = ICON[toast.kind];
  const error = toast.kind === "error";
  const details = hasDetail(toast);
  return (
    <div
      role={error ? "alert" : "status"}
      aria-live={error ? "assertive" : "polite"}
      aria-atomic="true"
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
