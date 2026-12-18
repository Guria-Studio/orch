import { useEffect, useState } from "react";
import { X } from "lucide-react";
import { Browser } from "@wailsio/runtime";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { DesktopUpdate } from "../models";
import { useT } from "../i18n";
import { UPDATE_CHECK_MS, UPDATE_DISMISSED_KEY, updateNotice } from "../updates";

// The status bar's new-release notice: a link to the release page of a newer
// app (opened in the system browser; nothing is downloaded here) and an × that
// hides that version. Settings > General > Updates turns the check off.
export function UpdateNotice() {
  const t = useT();
  const [update, setUpdate] = useState<DesktopUpdate | null>(null);
  const [dismissed, setDismissed] = useState<string | null>(() => localStorage.getItem(UPDATE_DISMISSED_KEY));
  useEffect(() => {
    let live = true;
    const check = () => void Projects.CheckForUpdate().then((u) => live && setUpdate(u), () => {});
    check();
    const id = window.setInterval(check, UPDATE_CHECK_MS);
    return () => {
      live = false;
      window.clearInterval(id);
    };
  }, []);
  const notice = updateNotice(update, dismissed);
  if (!notice) return null;
  const dismiss = () => {
    localStorage.setItem(UPDATE_DISMISSED_KEY, notice.latest);
    setDismissed(notice.latest);
  };
  return (
    <span className="flex items-center gap-1">
      <button type="button" className="text-accent hover:underline" title={notice.url} onClick={() => void Browser.OpenURL(notice.url)}>
        {t("shell.update.available", { version: notice.latest })}
      </button>
      <button type="button" aria-label={t("shell.update.dismiss")} className="rounded p-0.5 hover:bg-white/8" onClick={dismiss}>
        <X className="size-3" />
      </button>
    </span>
  );
}
