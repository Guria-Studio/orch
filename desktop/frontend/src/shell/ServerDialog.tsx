import { useEffect, useRef, useState } from "react";
import { causeOf, errorText } from "../coded";
import { toastError } from "../toasts";
import { useT } from "../i18n";
import { useModal } from "./useModal";

// The add-a-server dialog (C12): an ssh target and an optional display name.
// onAdd rejects with a coded error and the dialog stays open: a target that is
// not a valid ssh alias or user@host is said under the field, to correct it;
// any other failure is a toast. It closes through onClose once the add went
// through.
const FIELD_CODES = new Set(["remote.bad_target"]);

export function ServerDialog({ onAdd, onClose }: { onAdd: (target: string, name: string) => Promise<unknown>; onClose: () => void }) {
  const t = useT();
  const [target, setTarget] = useState("");
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [working, setWorking] = useState(false);
  // Not while it is being added: that cannot be interrupted.
  const { box } = useModal(() => !working && onClose());
  const first = useRef<HTMLInputElement>(null);
  useEffect(() => first.current?.focus(), []);

  const submit = async () => {
    if (!target.trim() || working) return;
    setWorking(true);
    setError("");
    try {
      await onAdd(target.trim(), name.trim());
      onClose();
    } catch (e) {
      if (FIELD_CODES.has(causeOf(e)?.code ?? "")) setError(errorText(e));
      else toastError(e);
      setWorking(false);
    }
  };
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "Enter" && (e.target as HTMLElement).tagName === "INPUT") {
      void submit();
    }
  };
  const field = "rounded-md bg-white/5 px-2 py-1 text-[13px]";
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && !working && onClose()}>
      <div ref={box} role="dialog" aria-modal="true" aria-labelledby="server-dialog-title" onKeyDown={onKey} className="w-[420px] max-w-[92vw] rounded-xl border border-line-strong bg-card p-4 shadow-2xl">
        <h2 id="server-dialog-title" className="text-sm font-semibold">
          {t("remote.servers.add_title")}
        </h2>
        <p className="mt-1 text-xs text-muted-fg">{t("remote.servers.add_hint")}</p>
        <div className="mt-3 flex flex-col gap-2">
          <input
            ref={first}
            aria-label={t("remote.servers.target")}
            placeholder={t("remote.servers.target")}
            value={target}
            onChange={(e) => (setTarget(e.target.value), setError(""))}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? "server-dialog-target-error" : undefined}
            className={field}
          />
          {error && (
            <p id="server-dialog-target-error" role="alert" className="text-xs text-red-300">
              {error}
            </p>
          )}
          <p className="text-[11px] text-muted-fg">{t("remote.servers.target_examples")}</p>
          <input aria-label={t("remote.servers.name")} placeholder={t("remote.servers.name")} value={name} onChange={(e) => setName(e.target.value)} className={field} />
          <p className="text-[11px] text-muted-fg">{t("remote.servers.name_hint")}</p>
        </div>
        <div className="mt-4 flex justify-end gap-2">

          <button type="button" onClick={onClose} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
            {t("remote.servers.cancel")}
          </button>
          <button type="button" disabled={!target.trim() || working} onClick={() => void submit()} className="rounded-md bg-accent px-3 py-1.5 text-xs font-medium text-white disabled:opacity-50">
            {t("remote.servers.add")}
          </button>
        </div>
      </div>
    </div>
  );
}
