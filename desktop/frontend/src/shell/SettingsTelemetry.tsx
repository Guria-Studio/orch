import { useId, useState, type ReactNode } from "react";
import { Copy } from "lucide-react";
import { copyOrSay } from "../clipboard";
import { useT, type MessageKey } from "../i18n";
import { telemetryStore, useTelemetry } from "../telemetry";
import { SettingsGroup, SettingsRow, Switch } from "./settingsRows";
import { WhatIsSent } from "./WhatIsSent";

// Settings → General → Anonymous error reports: the switch, why nothing is
// sent when nothing is, what has left this computer and the install number.
// With nowhere to send, it says so and describes no sending.

const BUTTON = "rounded-md border border-line-strong px-2.5 py-1 text-xs hover:bg-white/5 disabled:opacity-40";

export function TelemetryGroup() {
  const t = useT();
  const setting = useTelemetry();
  if (!setting) return null;
  const reason: string = setting.reason;
  const why = reason && reason !== "no-destination" ? t(`telemetry.why.${reason}` as MessageKey) : "";
  return (
    <SettingsGroup title={t("telemetry.group")}>
      <SettingsRow
        title={t("telemetry.switch")}
        hint={
          <>
            {t(setting.destination ? "telemetry.hint" : "telemetry.nowhere")}
            {why && <span className="mt-1 block text-yellow-300">{why}</span>}
            <span className="mt-1 block">{t("telemetry.computer")}</span>
          </>
        }
      >
        <Switch on={setting.on} onChange={(on) => void telemetryStore.setOn(on)} />
      </SettingsRow>
      {setting.destination && (
        <Disclosure title={t("telemetry.what")} button={t("telemetry.details")}>
          <WhatIsSent />
        </Disclosure>
      )}
      {setting.lastSent ? (
        <Disclosure title={t("telemetry.last")} hint={t("telemetry.last.some")} button={t("telemetry.last.show")}>
          <pre className="max-h-64 overflow-auto rounded-md border border-line bg-bg/70 p-2 font-mono text-3xs leading-relaxed break-all whitespace-pre-wrap select-text">{setting.lastSent}</pre>
        </Disclosure>
      ) : (
        <SettingsRow title={t("telemetry.last")} hint={t("telemetry.last.none")} />
      )}
      <SettingsRow
        title={t("telemetry.number")}
        hint={setting.installId ? <span className="font-mono break-all select-text">{setting.installId}</span> : t("telemetry.number.none")}
      >
        {setting.installId && (
          <button type="button" aria-label={t("telemetry.number.copy")} onClick={() => void copyOrSay(setting.installId)} className={`${BUTTON} flex items-center gap-1`}>
            <Copy aria-hidden="true" className="size-3" /> {t("common.copy")}
          </button>
        )}
      </SettingsRow>
      <SettingsRow title={t("telemetry.reset")} hint={t("telemetry.reset.hint")}>
        <button type="button" disabled={!setting.installId} onClick={() => void telemetryStore.reset()} className={BUTTON}>
          {t("telemetry.reset.button")}
        </button>
      </SettingsRow>
    </SettingsGroup>
  );
}

// A row whose button shows more under it, across the row's width.
function Disclosure({ title, hint, button, children }: { title: string; hint?: string; button: string; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <div>
      <SettingsRow title={title} hint={hint}>
        <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen((v) => !v)} className={BUTTON}>
          {button}
        </button>
      </SettingsRow>
      <div id={id} hidden={!open} className="px-4 pb-3">
        {open && children}
      </div>
    </div>
  );
}
