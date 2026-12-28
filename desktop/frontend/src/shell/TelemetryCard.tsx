import { useId, useState } from "react";
import { useT } from "../i18n";
import { telemetryStore, useTelemetry } from "../telemetry";
import { WhatIsSent } from "./WhatIsSent";

// The notice about error reports, a card and not a dialog: it takes no focus
// and blocks nothing. Nothing is sent until one of its two buttons closes it
// (telemetry.MaySend); leaving, hiding or quitting the window does not. The Go
// side says when it is due: once per notice version, and only in a build with
// somewhere to send reports.
export function TelemetryCard() {
  const t = useT();
  const setting = useTelemetry();
  const [open, setOpen] = useState(false);
  const titleId = useId();
  const detailsId = useId();
  if (!setting?.notice) return null;
  const button = "rounded-md border border-line-strong px-2.5 py-1 text-xs hover:bg-white/8";
  return (
    <div
      role="region"
      aria-labelledby={titleId}
      className="pointer-events-auto max-h-[70vh] overflow-y-auto rounded-lg border border-line-strong bg-sidebar p-3 text-xs leading-relaxed shadow-xl shadow-black/50"
    >
      <p>
        <strong id={titleId} className="font-semibold text-fg">
          {t("telemetry.notice.title")}
        </strong>{" "}
        <span className="text-fg/80">{t("telemetry.notice.body")}</span>
      </p>
      <button type="button" aria-expanded={open} aria-controls={detailsId} onClick={() => setOpen((v) => !v)} className="mt-2 text-accent-soft hover:underline">
        {t("telemetry.notice.see")}
      </button>
      <div id={detailsId} className="mt-1.5" hidden={!open}>
        {open && <WhatIsSent />}
      </div>
      <div className="mt-3 flex justify-end gap-2">
        <button type="button" onClick={() => void telemetryStore.closeNotice(true)} className={button}>
          {t("telemetry.notice.off")}
        </button>
        <button type="button" onClick={() => void telemetryStore.closeNotice(false)} className={`${button} bg-white/10`}>
          {t("telemetry.notice.ok")}
        </button>
      </div>
    </div>
  );
}
