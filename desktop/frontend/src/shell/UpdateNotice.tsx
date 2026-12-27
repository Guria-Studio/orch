import { useState } from "react";
import { X } from "lucide-react";
import { Browser } from "@wailsio/runtime";
import { useT } from "../i18n";
import { UPDATE_DISMISSED_KEY, UPDATE_TOLD_KEY, updateNotice, updateStore, useUpdates } from "../updates";

// The status bar's update notices. UpdateNotice: a link to the release page of
// a newer app (opened in the system browser) and an × that hides that version;
// after an update, which version orch is now. UpdateReady: a version already
// downloaded and verified, which quitting installs; it is not dismissed.

export function UpdateNotice() {
  const t = useT();
  const { status: update } = useUpdates();
  const [dismissed, setDismissed] = useState<string | null>(() => localStorage.getItem(UPDATE_DISMISSED_KEY));
  const [told, setTold] = useState<string | null>(() => localStorage.getItem(UPDATE_TOLD_KEY));
  const updated = update?.updatedTo && update.updatedTo !== told ? update.updatedTo : null;
  // UpdateReady says it once the newer app is downloaded.
  const notice = update?.phase === "ready" || update?.phase === "restarting" ? null : updateNotice(update, dismissed);
  const dismiss = (key: string, version: string, set: (v: string) => void) => {
    localStorage.setItem(key, version);
    set(version);
  };
  const close = (onClick: () => void) => (
    <button type="button" aria-label={t("shell.update.dismiss")} className="rounded p-0.5 hover:bg-white/8" onClick={onClick}>
      <X className="size-3" />
    </button>
  );
  if (!updated && !notice) return null;
  return (
    <span className="flex items-center gap-1">
      {updated && (
        <>
          <span>{t("shell.update.updated", { version: updated })}</span>
          {close(() => dismiss(UPDATE_TOLD_KEY, updated, setTold))}
        </>
      )}
      {notice && (
        <>
          <button type="button" className="text-accent hover:underline" title={notice.url} onClick={() => void Browser.OpenURL(notice.url)}>
            {t("shell.update.available", { version: notice.latest })}
          </button>
          {close(() => dismiss(UPDATE_DISMISSED_KEY, notice.latest, setDismissed))}
        </>
      )}
    </span>
  );
}

export function UpdateReady() {
  const t = useT();
  const { status } = useUpdates();
  if (status?.phase === "restarting") return <span className="shrink-0 whitespace-nowrap">{t("shell.update.restarting")}</span>;
  if (status?.phase !== "ready") return null;
  return (
    <button type="button" title={t(status.atQuit ? "shell.update.ready_title" : "shell.update.ready_manual_title")} className="shrink-0 whitespace-nowrap font-medium text-accent hover:underline" onClick={updateStore.ask}>
      {t("shell.update.ready", { version: status.version ?? "" })}
    </button>
  );
}
