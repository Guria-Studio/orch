import { useCallback, useEffect, useState } from "react";
import { Download, RefreshCw } from "lucide-react";
import { ChatService, Findings, Skills } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { AgentSkills, InstalledAgent, Prefs } from "../models";
import { useT } from "../i18n";
import { toastError } from "../toasts";
import { TelemetryGroup } from "./SettingsTelemetry";
import { UpdatesGroup } from "./SettingsUpdates";
import { useAbout } from "./useAbout";
import { useLatest, useOnReturn } from "../reread";
import { Segmented, SettingsGroup, SettingsPage, SettingsRow, StatusBadge, Switch } from "./settingsRows";

// Settings → General, after Orca's: the confirmations the person may turn
// off (confirmPrefs.ts says which and why only those), whether a terminal
// finds orch and whether the agents have orch's skills, keeping the Mac
// awake during a run (macOS), sending the agents' reports about orch by
// themselves, updates, and the anonymous error reports. Nothing is installed or checked on open: only a
// click installs the skills or asks GitHub.

type Save = (patch: Partial<Prefs>) => Promise<void>;

export function GeneralSettings({ prefs, save, onSaved = () => {} }: { prefs: Prefs; save: Save; onSaved?: () => void }) {
  const t = useT();
  const { about, reload } = useAbout();
  return (
    <SettingsPage title={t("settings.section.general")} hint={t("settings.general.hint")}>
      <SettingsGroup title={t("settings.confirm.group")}>
        <SettingsRow title={t("settings.confirm.code_run")} hint={t("settings.confirm.code_run_hint")}>
          <Switch on={!prefs.confirmCodeRunOff} onChange={(on) => void save({ confirmCodeRunOff: !on })} />
        </SettingsRow>
        <SettingsRow title={t("settings.confirm.worktree")} hint={t("settings.confirm.worktree_hint")}>
          <Switch on={!prefs.confirmWorktreeWriteOff} onChange={(on) => void save({ confirmWorktreeWriteOff: !on })} />
        </SettingsRow>
      </SettingsGroup>
      <p className="-mt-6 px-0.5 text-xs text-muted-fg">{t("settings.confirm.always")}</p>

      <SettingsGroup title={t("settings.cli.group")}>
        <SettingsRow
          title={t("settings.cli.path")}
          hint={about ? about.onPath ? <span className="font-mono break-all select-text">{about.onPath}</span> : t("settings.cli.not_on_path_hint") : "…"}
          badge={about && (about.onPath ? <StatusBadge tone="ok">{t("settings.cli.on_path")}</StatusBadge> : <StatusBadge tone="warn">{t("settings.cli.not_on_path")}</StatusBadge>)}
        >
          <button type="button" onClick={reload} className="flex items-center gap-1 rounded-md px-2 py-1 text-xs text-muted-fg hover:bg-white/5 hover:text-fg">
            <RefreshCw aria-hidden="true" className="size-3" /> {t("settings.cli.recheck")}
          </button>
        </SettingsRow>
        <AgentSkillsRow />
      </SettingsGroup>

      {about?.keepAwake && (
        <SettingsGroup title={t("settings.run.group")}>
          <SettingsRow title={t("settings.run.awake")} hint={t("settings.run.awake_hint")}>
            <Segmented
              value={prefs.keepAwake === "run" ? "run" : "off"}
              options={[
                { value: "off", label: t("settings.run.awake_off") },
                { value: "run", label: t("settings.run.awake_run") },
              ]}
              onChange={(v) => void save({ keepAwake: v === "run" ? "run" : "" })}
            />
          </SettingsRow>
        </SettingsGroup>
      )}

      <FindingsGroup on={!!prefs.findingsAutoSend} onSaved={onSaved} />

      <UpdatesGroup about={about} prefs={prefs} save={save} />

      <TelemetryGroup />
    </SettingsPage>
  );
}

// The agents whose skills folder is in the home (Claude Code, Codex) and
// found on this machine, each with whether orch's skills are there.
function AgentSkillsRow() {
  const t = useT();
  const [agents, setAgents] = useState<InstalledAgent[] | null>(null);
  const [states, setStates] = useState<AgentSkills[] | null>(null);
  const [installing, setInstalling] = useState(false);
  const latestAgents = useLatest();
  const latestStates = useLatest();
  // quiet: a read nobody asked for. Its failure keeps what is shown.
  const check = useCallback(
    (quiet = false) => {
      const takeAgents = latestAgents.ask();
      const takeStates = latestStates.ask();
      void ChatService.InstalledAgents().then((l) => takeAgents() && setAgents(l ?? []), () => !quiet && takeAgents() && setAgents([]));
      void Skills.OrchSkills().then((l) => takeStates() && setStates(l ?? []), () => !quiet && takeStates() && setStates([]));
    },
    [latestAgents, latestStates],
  );
  useEffect(() => check(), [check]);
  useOnReturn(() => check(true));

  const rows = (states ?? []).flatMap((s) => {
    const agent = (agents ?? []).find((a) => a.cli === s.target);
    return agent ? [{ ...s, name: agent.name }] : [];
  });
  const missing = rows.filter((r) => r.state === "missing");
  const install = async () => {
    setInstalling(true);
    try {
      const installed = (await Skills.InstallOrchSkills(missing.map((r) => r.target))) ?? [];
      latestStates.supersede(); // a read asked before the install says what was there
      setStates(installed);
    } catch (err) {
      toastError(err);
    }
    setInstalling(false);
  };
  const loading = agents === null || states === null;
  return (
    <SettingsRow
      title={t("settings.cli.skills")}
      hint={
        <>
          {t("settings.cli.skills_hint")}
          {rows.some((r) => r.state === "different") && <span className="mt-1 block">{t("settings.cli.skills_different_hint")}</span>}
        </>
      }
      badge={
        loading ? undefined : rows.length === 0 ? (
          <StatusBadge>{t("settings.cli.skills_none")}</StatusBadge>
        ) : (
          rows.map((r) => (
            <span key={r.target} title={r.dir}>
              <StatusBadge tone={r.state === "installed" ? "ok" : r.state === "different" ? "warn" : "muted"}>
                {t(r.state === "installed" ? "settings.cli.skills_installed" : r.state === "different" ? "settings.cli.skills_different" : "settings.cli.skills_missing", { name: r.name })}
              </StatusBadge>
            </span>
          ))
        )
      }
    >
      {missing.length > 0 && (
        <button
          type="button"
          disabled={installing}
          onClick={() => void install()}
          className="flex items-center gap-1.5 rounded-md border border-line-strong px-2.5 py-1 text-xs hover:bg-white/5 disabled:opacity-60"
        >
          <Download aria-hidden="true" className="size-3.5" />
          {installing ? t("settings.cli.installing") : t("settings.cli.install", { count: missing.length })}
        </button>
      )}
      <button type="button" onClick={() => check()} className="flex items-center gap-1 rounded-md px-2 py-1 text-xs text-muted-fg hover:bg-white/5 hover:text-fg">
        <RefreshCw aria-hidden="true" className="size-3" /> {t("settings.cli.recheck")}
      </button>
    </SettingsRow>
  );
}

// Whether the app files the agents' new reports about orch by itself instead
// of asking (desktop/findings.go; the dialog's checkbox turns it on). Its
// own setter, not SetPrefs: Findings.SetAutoSend also lets automatic sends
// paused by a failure go again.
function FindingsGroup({ on, onSaved }: { on: boolean; onSaved: () => void }) {
  const t = useT();
  const [value, setValue] = useState(on);
  useEffect(() => setValue(on), [on]);
  const toggle = async (next: boolean) => {
    setValue(next);
    try {
      await Findings.SetAutoSend(next);
    } catch (err) {
      setValue(!next);
      toastError(err);
    }
    onSaved();
  };
  return (
    <SettingsGroup title={t("settings.findings.group")}>
      <SettingsRow title={t("settings.findings.auto")} hint={t("settings.findings.auto_hint")}>
        <Switch on={value} onChange={(next) => void toggle(next)} />
      </SettingsRow>
    </SettingsGroup>
  );
}
