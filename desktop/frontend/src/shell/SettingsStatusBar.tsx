import type { Prefs } from "../models";
import { useT, type MessageKey } from "../i18n";
import { ORDER, type Slot, type StatusBarSwitch } from "../statusBar";
import { SettingsGroup, SettingsPage as Page, SettingsRow, Switch } from "./settingsRows";

// The slot each switch is first met at in the footer's ORDER (tasks owns
// running, blocked and done; the update notice has no switch).
const SLOT_SWITCH: Partial<Record<Slot, StatusBarSwitch>> = {
  running: "tasks",
  server: "server",
  branch: "branch",
  terminals: "terminals",
  quota: "quota",
  spend: "spend",
  agents: "agents",
  ports: "ports",
  refresh: "refresh",
  projects: "projects",
};

// One switch per StatusBarSwitch, in the order the footer draws them.
export const SWITCHES: readonly StatusBarSwitch[] = ORDER.flatMap((slot) => SLOT_SWITCH[slot] ?? []);

// Settings › Status bar: the footer's items, each on unless switched off. A
// switch saves through the page's save; usePrefs.reload then reaches the
// footer at once.
export function StatusBarSettings({ prefs, save }: { prefs: Prefs; save: (p: Partial<Prefs>) => Promise<void> }) {
  const t = useT();
  const off = prefs.statusBarOff ?? [];
  const toggle = (id: StatusBarSwitch, on: boolean) => void save({ statusBarOff: on ? off.filter((x) => x !== id) : [...off.filter((x) => x !== id), id] });
  return (
    <Page title={t("statusbar.settings.title")} hint={t("statusbar.settings.hint")}>
      <SettingsGroup>
        {SWITCHES.map((id) => (
          <SettingsRow key={id} title={t(`statusbar.switch.${id}` as MessageKey)} hint={t(`statusbar.switch.${id}_hint` as MessageKey)}>
            <Switch on={!off.includes(id)} onChange={(on) => toggle(id, on)} />
          </SettingsRow>
        ))}
      </SettingsGroup>
    </Page>
  );
}
