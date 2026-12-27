import { useT } from "../i18n";

// What an error report holds, in plain words, and what it never does
// (docs/TELEMETRY.md). The card and Settings show the same.
export function WhatIsSent() {
  const t = useT();
  return (
    <div className="space-y-1.5 text-xs text-muted-fg">
      <ul className="list-disc space-y-0.5 pl-4">
        <li>{t("telemetry.sent.kind")}</li>
        <li>{t("telemetry.sent.code")}</li>
        <li>{t("telemetry.sent.system")}</li>
        <li>{t("telemetry.sent.number")}</li>
      </ul>
      <p className="font-medium text-fg/90">{t("telemetry.never.title")}</p>
      <p>{t("telemetry.never.body")}</p>
      <p>{t("telemetry.servers")}</p>
    </div>
  );
}
