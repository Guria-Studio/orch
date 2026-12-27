import { useEffect, useState } from "react";
import { X } from "lucide-react";
import { Browser } from "@wailsio/runtime";
import { Updates } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { UpdateStatus } from "../models";
import { useT } from "../i18n";
import { UPDATE_CHECK_MS, UPDATE_DISMISSED_KEY, UPDATE_TOLD_KEY, updateNotice } from "../updates";

// The status bar's new-release notice: a link to the release page of a newer
// app (opened in the system browser) and an × that hides that version; after
// an update, which version orch is now. Settings > General > Updates turns
// the check off.
export function UpdateNotice() {
  const t = useT();
  const [update, setUpdate] = useState<UpdateStatus | null>(null);
  const [dismissed, setDismissed] = useState<string | null>(() => localStorage.getItem(UPDATE_DISMISSED_KEY));
  const [told, setTold] = useState<string | null>(() => localStorage.getItem(UPDATE_TOLD_KEY));
  useEffect(() => {
    let live = true;
    const check = () => void Updates.Status().then((u) => live && setUpdate(u), () => {});
    check();
    const id = window.setInterval(check, UPDATE_CHECK_MS);
    return () => {
      live = false;
      window.clearInterval(id);
    };
  }, []);
  const updated = update?.updatedTo && update.updatedTo !== told ? update.updatedTo : null;
  const notice = updateNotice(update, dismissed);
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
