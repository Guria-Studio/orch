import { useEffect, useState, type ReactNode } from "react";
import { Browser } from "@wailsio/runtime";
import { fmt, useT, type MessageKey } from "../i18n";
import type { About, Prefs, UpdateStatus } from "../models";
import { toastError } from "../toasts";
import { updateStore, useUpdates } from "../updates";
import { SettingsGroup, SettingsRow, StatusBadge, Switch, Segmented } from "./settingsRows";

// Settings → General → Updates: the running version and the last check, where
// an update stands in plain words with what one can do about it, and the two
// switches. Nothing is asked of GitHub on open.

type Save = (patch: Partial<Prefs>) => Promise<void>;

export function UpdatesGroup({ about, prefs, save }: { about: About | null; prefs: Prefs; save: Save }) {
  const t = useT();
  const { status } = useUpdates();
  const [checking, setChecking] = useState(false);
  const [asked, setAsked] = useState(false);
  // Switching reads the answer again.
  useEffect(() => {
    setAsked(false);
    void updateStore.refresh();
  }, [prefs.updateCheckOff, prefs.updateDownloadOff]);
  const checkNow = async () => {
    setChecking(true);
    try {
      await updateStore.check();
      setAsked(true);
    } catch (err) {
      toastError(err);
    }
    setChecking(false);
  };
  return (
    <SettingsGroup title={t("settings.updates.group")}>
      <SettingsRow
        title={t("settings.updates.desktop", { version: about?.version ?? "…" })}
        hint={t("settings.updates.cli_hint")}
        badge={status && <CheckResult update={status} asked={asked} />}
      >
        <button type="button" disabled={checking} onClick={() => void checkNow()} className={BUTTON}>
          {checking ? t("settings.updates.checking") : t("settings.updates.check_now")}
        </button>
      </SettingsRow>
      {status && <Now status={status} prefs={prefs} />}
      <SettingsRow title={t("settings.updates.auto")} hint={t("settings.updates.auto_hint")}>
        <Switch on={!prefs.updateDownloadOff} onChange={(on) => void save({ updateDownloadOff: !on })} />
      </SettingsRow>
      <SettingsRow title={t("settings.updates.check")} hint={t("settings.updates.check_hint")}>
        <Segmented
          value={prefs.updateCheckOff ? "off" : "on"}
          options={[
            { value: "off", label: t("settings.updates.off") },
            { value: "on", label: t("settings.updates.on") },
          ]}
          onChange={(v) => void save({ updateCheckOff: v === "off" })}
        />
      </SettingsRow>
    </SettingsGroup>
  );
}

const BUTTON = "rounded-md border border-line-strong px-2.5 py-1 text-xs hover:bg-white/5 disabled:opacity-60";

// The reason codes of the Go side that have words of their own.
const WHY = ["network", "disk", "checksum", "team", "signature", "gatekeeper", "gatekeeper-off", "version", "self-check", "no-answer", "install"];
const CANNOT = ["not-bundle", "dmg", "translocated", "not-writable", "volume", "unsigned"];
// Failures that pressing again can get past.
const AGAIN = ["network", "disk", "gatekeeper-off", "install", "no-answer"];
// Failures of the download itself, not of what it brought.
const DOWNLOAD = ["network", "disk"];

type T = ReturnType<typeof useT>;

// The words of a reason code.
const words = (t: T, reason: string) =>
  t((CANNOT.includes(reason) ? `settings.updates.cannot.${reason}` : WHY.includes(reason) ? `settings.updates.why.${reason}` : "settings.updates.why.other") as MessageKey);

// Why the last install did not happen.
function notInstalled(t: T, { version, reason, needs }: { version: string; reason: string; needs?: string }) {
  if (needs) return t("settings.updates.needs_macos", { version, needs });
  if (CANNOT.includes(reason)) return t("settings.updates.cannot", { why: words(t, reason) });
  return t("settings.updates.not_installed", { version, why: words(t, reason) });
}

// What is happening now, and what the person can do about it.
function Now({ status, prefs }: { status: UpdateStatus; prefs: Prefs }) {
  const t = useT();
  if (status.off === "env" || status.off === "dev") return null;
  const version = status.version || status.latest || "";
  const why = (reason: string) => words(t, reason);
  const row = (text: string, ...buttons: ReactNode[]) => (
    <SettingsRow title={t("settings.updates.row")} hint={text}>
      <span className="flex items-center gap-2">{buttons}</span>
    </SettingsRow>
  );
  const button = (label: MessageKey, onClick: () => void) => (
    <button key={label} type="button" onClick={onClick} className={BUTTON}>
      {t(label)}
    </button>
  );
  if (prefs.updateCheckOff) return row(t("settings.updates.check_off"));
  const install = button("settings.updates.install_restart", () => void updateStore.install());
  switch (status.phase) {
    case "restarting":
      return row(t("settings.updates.restarting", { version }));
    case "ready": {
      const restart = button("settings.updates.restart_now", updateStore.ask);
      if (!prefs.updateDownloadOff) return row(t("settings.updates.ready_quit", { version }), restart);
      return status.atQuit
        ? row(t("settings.updates.ready_quit", { version }), button("settings.updates.not_on_quit", () => void updateStore.installAtQuit(false)), restart)
        : row(t("settings.updates.ready_manual", { version }), button("settings.updates.install_on_quit", () => void updateStore.installAtQuit(true)), restart);
    }
    case "downloading":
      return row(t("settings.updates.downloading", { version, percent: status.percent ?? 0 }), button("settings.updates.cancel_download", updateStore.cancel));
    case "verifying":
      return row(t("settings.updates.verifying"));
    case "unavailable":
      return row(t("settings.updates.cannot", { why: why(status.reason ?? "") }));
    case "error": {
      const reason = status.reason ?? "";
      const text =
        reason === "system"
          ? [t("settings.updates.needs_macos", { version, needs: status.needs ?? "" }), status.system && t("settings.updates.this_macos", { system: status.system })].filter(Boolean).join(" ")
          : t(DOWNLOAD.includes(reason) ? "settings.updates.failed_download" : "settings.updates.refused", { version, why: why(reason) });
      return row(text, ...(AGAIN.includes(reason) && status.latest ? [install] : []));
    }
  }
  if (!status.latest) return null;
  if (status.reason === "cancelled") return row(t("settings.updates.cancelled", { version }), install);
  if (prefs.updateDownloadOff) return row(t("settings.updates.not_downloaded", { version }), install);
  return null;
}

// The newer app or that there is none, then when a release was last read,
// whether the latest check failed and the last install that did not happen.
// asked: the person pressed Check now.
function CheckResult({ update, asked }: { update: UpdateStatus; asked: boolean }) {
  const t = useT();
  if (update.off === "env") return <StatusBadge tone="warn">{t("settings.updates.off_env")}</StatusBadge>;
  if (update.off === "dev") return <StatusBadge>{t("settings.updates.off_dev")}</StatusBadge>;
  const url = update.url;
  // With nothing read and nobody asking, there is no saying it is up to date.
  const current = !update.off && !update.checkFailed && !update.pending && (asked || !!update.checkedAt);
  const failed = update.failed;
  return (
    <>
      {update.latest && url ? (
        <button type="button" title={url} onClick={() => void Browser.OpenURL(url)} className="text-xs text-accent-soft hover:underline">
          {t("settings.updates.available", { version: update.latest })}
        </button>
      ) : (
        current && <StatusBadge tone="ok">{t("settings.updates.up_to_date")}</StatusBadge>
      )}
      {update.pending && <StatusBadge>{t("settings.updates.pending")}</StatusBadge>}
      {failed && <StatusBadge tone="warn">{notInstalled(t, failed)}</StatusBadge>}
      {update.checkFailed && <StatusBadge tone="warn">{t("settings.updates.check_failed")}</StatusBadge>}
      {update.checkedAt && <span className="text-xs text-muted-fg">{t("settings.updates.last_check", { when: fmt.dateTime(update.checkedAt) })}</span>}
    </>
  );
}
