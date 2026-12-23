import { useEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent } from "react";
import { Events } from "@wailsio/runtime";
import { Findings } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { FindingNotice, FindingsEvent } from "../models";
import { findingsQueue, onFindingsEvent, sentToast, wasRedacted, type FindingsStore } from "../findings";
import { useT } from "../i18n";
import { toastError, toasts } from "../toasts";

// The question before an agent's report about orch is filed (findings.ts,
// desktop/findings.go): the issue's title and body exactly as `orch findings`
// previews them and Send files them, the repository, and that the issue is
// public under the person's gh login (a server's, for a server's folder).
// Send files it (`orch findings send`), Dismiss drops it; Later, Escape or a
// click outside leaves it queued, not asked about again this session. One
// report at a time. "Send the next ones automatically", unchecked, turns the
// app's automatic sending on when Send goes through, and sends the rest
// waiting here too, except those a secret was redacted from, which stay up to
// be read. Later has the focus, so Enter files nothing.
export function FindingsDialog({ store = findingsQueue }: { store?: FindingsStore }) {
  const t = useT();
  const queue = useSyncExternalStore(store.subscribe, store.snapshot);
  const [auto, setAuto] = useState(false);
  const [busy, setBusy] = useState<"" | "send" | "dismiss">("");
  const later = useRef<HTMLButtonElement>(null);
  useEffect(() => Events.On("findings", (e: { data: FindingsEvent }) => onFindingsEvent(e.data, store)), [store]);
  const head = queue[0];
  useEffect(() => {
    if (head) later.current?.focus();
  }, [head]);
  if (!head) return null;

  const at = (n: FindingNotice) => [n.serverId ?? "", n.projectId, n.id] as const;
  const leave = () => {
    if (!busy) store.drop(head.key);
  };
  const send = async () => {
    setBusy("send");
    try {
      toasts.push(sentToast(head, await Findings.Send(...at(head))));
    } catch (err) {
      toastError(err);
      setBusy("");
      return;
    }
    store.drop(head.key);
    if (auto) {
      try {
        await Findings.SetAutoSend(true);
        // The rest waiting are "the next ones" too: sent as the app would.
        for (const n of store.snapshot().filter((n) => !wasRedacted(n))) {
          toasts.push(sentToast(n, await Findings.Send(...at(n))));
          store.drop(n.key);
        }
      } catch (err) {
        toastError(err);
      }
    }
    setBusy("");
  };
  const dismiss = async () => {
    setBusy("dismiss");
    try {
      await Findings.Dismiss(...at(head));
      store.drop(head.key);
    } catch (err) {
      toastError(err);
    }
    setBusy("");
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      leave();
    }
  };
  const project = head.projectName || head.projectId;
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && leave()}>
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="finding-title"
        aria-describedby="finding-public"
        onKeyDown={onKeyDown}
        className="flex max-h-[88vh] w-[620px] max-w-[94vw] flex-col rounded-xl border border-line-strong bg-card p-4 shadow-2xl"
      >
        <div className="flex items-baseline justify-between gap-3">
          <h2 id="finding-title" className="text-sm font-semibold">
            {t("findings.dialog.title")}
          </h2>
          {queue.length > 1 && <span className="shrink-0 text-xs text-muted-fg">{t("findings.dialog.position", { index: "1", count: String(queue.length) })}</span>}
        </div>
        <p className="mt-1 text-xs text-muted-fg">
          {head.server ? t("findings.dialog.from_server", { project, server: head.server }) : t("findings.dialog.from", { project })}
        </p>
        <p id="finding-public" className="mt-3 rounded-md border border-amber-600/50 bg-amber-600/10 p-2 text-xs text-fg">
          {head.server ? t("findings.dialog.public_server", { repo: head.repo, server: head.server }) : t("findings.dialog.public", { repo: head.repo })}
        </p>
        <div className="mt-3 min-h-0 space-y-2 overflow-auto text-xs">
          <p className="text-muted-fg">{t("findings.dialog.issue_title")}</p>
          <p className="rounded-md border border-line bg-bg p-2 font-medium break-words text-fg select-text">{head.title}</p>
          <p className="text-muted-fg">{t("findings.dialog.issue_body")}</p>
          <pre className="max-h-72 overflow-auto rounded-md border border-line bg-bg p-2 font-mono text-[11px] whitespace-pre-wrap break-words text-fg select-text">{head.body}</pre>
        </div>
        <label className="mt-3 flex items-start gap-2 text-xs">
          <input type="checkbox" checked={auto} disabled={!!busy} onChange={(e) => setAuto(e.target.checked)} aria-describedby="finding-auto-hint" className="mt-0.5 accent-accent" />
          {t("findings.dialog.auto")}
        </label>
        <p id="finding-auto-hint" className="mt-0.5 pl-5 text-xs text-muted-fg">
          {t("findings.dialog.auto_hint")}
        </p>
        <div className="mt-4 flex justify-end gap-2">
          <button ref={later} type="button" disabled={!!busy} onClick={leave} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8 disabled:opacity-60">
            {t("findings.dialog.later")}
          </button>
          <button type="button" disabled={!!busy} onClick={() => void dismiss()} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8 disabled:opacity-60">
            {t("findings.dialog.dismiss")}
          </button>
          <button type="button" disabled={!!busy} onClick={() => void send()} className="rounded-md bg-accent px-3 py-1.5 text-xs font-medium text-white hover:bg-accent/90 disabled:opacity-60">
            {busy === "send" ? t("findings.dialog.sending") : t("findings.dialog.send")}
          </button>
        </div>
      </div>
    </div>
  );
}
