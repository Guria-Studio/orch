import type { ProjectTasks } from "../api";
import { useCallback, useEffect, useRef, useState, type ComponentProps } from "react";
import { Bell, Bot, Folder, Gauge, Info, Keyboard, Languages, Scale, Server, ShieldCheck, SlidersHorizontal, SquareTerminal, PanelBottom } from "lucide-react";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { CLISpend, CLIUsage, Prefs } from "../models";
import type { Workspace } from "../api";
import { Kbd } from "./bits";
import { ProjectsSetup, SHORTCUTS } from "./Main";
import { ServersSection } from "./Servers";
import { AgentsSettings } from "./SettingsAgents";
import { PersonalSettings } from "./SettingsPersonal";
import "../i18n/personal";
import { JudgeSettings } from "./SettingsJudge";
import { GeneralSettings } from "./SettingsGeneral";
import { StatusBarSettings } from "./SettingsStatusBar";
import { useAbout } from "./useAbout";
import { useLatest, useOnReturn } from "../reread";
import type { Section } from "./prefs";
import { USAGE_PREFS_EVENT } from "./Usage";
import { budgetInputValue, parseBudget } from "./usageSpend";
import { toastError } from "../toasts";
import { SettingsGroup, SettingsPage as Page, SettingsRow, Select, StatusBadge, Switch, TextInput } from "./settingsRows";
import {
  applyLanguagePref,
  getLanguage,
  getLanguagePref,
  LANGUAGE_NAMES,
  LANGUAGE_PREFS,
  resolveLanguage,
  systemLanguages,
  useLanguage,
  useT,
  type LanguagePref,
  type MessageKey,
} from "../i18n";

// Settings is loaded when first opened (App.tsx), out of the main bundle
// (scripts/chunk-budget.mjs, bundle.test.ts); prefs.ts holds what the rest of
// the window needs from it at startup.
export type { Section } from "./prefs";

const SECTIONS: { id: Section; label: MessageKey; icon: typeof Folder }[] = [
  { id: "general", label: "settings.section.general", icon: SlidersHorizontal },
  { id: "folders", label: "settings.section.folders", icon: Folder },
  { id: "servers", label: "settings.section.servers", icon: Server },
  { id: "language", label: "settings.language.title", icon: Languages },
  { id: "agents", label: "settings.section.agents", icon: Bot },
  { id: "personal", label: "personal.nav", icon: ShieldCheck },
  { id: "judge", label: "judge.nav", icon: Scale },
  { id: "usage", label: "settings.section.usage", icon: Gauge },
  { id: "statusbar", label: "statusbar.settings.title", icon: PanelBottom },
  { id: "terminal", label: "settings.section.terminal", icon: SquareTerminal },
  { id: "notifications", label: "settings.section.notifications", icon: Bell },
  { id: "shortcuts", label: "settings.section.shortcuts", icon: Keyboard },
  { id: "about", label: "settings.section.about", icon: Info },
];

// Settings, after Orca's and VS Code's: the sections down the left, one
// shown at a time. Each field saves when it changes (on blur or Enter); a
// refused value says why and keeps the saved one.
export function SettingsPage({
  section,
  onSection,
  prefs,
  onSaved,
  onChanged,
  workspaces,
  servers,
  folders = [],
  root = "",
  onTerminal,
  onOpenProjectConfig,
}: {
  section: Section;
  onSection: (s: Section) => void;
  prefs: Prefs;
  onSaved: () => void;
  onChanged: () => void;
  workspaces: Workspace[];
  /** What the Servers section shows and reports to (the window's list of servers). */
  servers: ComponentProps<typeof ServersSection>;
  /** The projects Review and hooks can show, here and on servers, and the one in use. */
  folders?: { root: string; name: string; project?: ProjectTasks | null }[];
  root?: string;
  /** Runs command in a new terminal tab of root. */
  onTerminal?: (root: string, command: string) => void;
  /** Shows a project's settings (the right panel) at a config key. */
  onOpenProjectConfig?: (root: string, key: string) => void;
}) {
  const t = useT();
  const save = async (patch: Partial<Prefs>) => {
    try {
      await Projects.SetPrefs({ ...prefs, ...patch });
    } catch (err) {
      toastError(err);
    }
    onSaved();
    window.dispatchEvent(new Event(USAGE_PREFS_EVENT));
  };


  return (
    <div className="@container/page flex h-full">
      <nav className="w-48 shrink-0 overflow-y-auto border-r border-line p-2 @max-[36rem]/page:w-12">
        <h1 className="px-2 pt-2 pb-3 text-sm font-semibold @max-[36rem]/page:sr-only">{t("settings.title")}</h1>
        {SECTIONS.map(({ id, label, icon: Icon }) => (
          <button
            key={id}
            type="button"
            onClick={() => onSection(id)}
            aria-current={section === id ? "page" : undefined}
            title={t(label)}
            className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] ${section === id ? "bg-sidebar-accent text-fg" : "text-fg/60 hover:bg-white/5 hover:text-fg"}`}
          >
            <Icon className="size-4 shrink-0" strokeWidth={1.75} /> <span className="@max-[36rem]/page:sr-only">{t(label)}</span>
          </button>
        ))}
      </nav>
      <div className="min-w-0 flex-1 overflow-y-auto">
        <div className="@container/settings mx-auto max-w-3xl px-8 py-8 @max-[36rem]/page:px-3 @max-[36rem]/page:py-4">
          {section === "general" && <GeneralSettings prefs={prefs} save={save} onSaved={onSaved} />}
          {section === "folders" && (
            <Page title={t("settings.section.folders")} hint={t("settings.folders.hint")}>
              <ProjectsSetup onChanged={onChanged} hint={false} />
            </Page>
          )}
          {section === "servers" && (
            <Page title={t("settings.section.servers")} hint={t("settings.servers.hint")}>
              <ServersSection {...servers} />
            </Page>
          )}
          {section === "language" && <LanguageSettings />}
          {section === "agents" && <AgentsSettings prefs={prefs} workspaces={workspaces} save={save} />}
          {section === "personal" && <PersonalSettings folders={folders} root={root} onTerminal={onTerminal} />}
          {section === "judge" && <JudgeSettings folders={folders} root={root} servers={servers.servers} onOpenConfig={onOpenProjectConfig} />}
          {section === "usage" && <UsageSettings prefs={prefs} save={save} />}
          {section === "statusbar" && <StatusBarSettings prefs={prefs} save={save} />}
          {section === "terminal" && (
            <Page title={t("settings.section.terminal")} hint={t("settings.terminal.hint")}>
              <SettingsGroup title={t("settings.terminal.group")}>
                <SettingsRow title={t("settings.terminal.shell")} hint={t("settings.terminal.shell_hint")}>
                  <TextInput value={prefs.shell ?? ""} placeholder="$SHELL" mono onSave={(shell) => void save({ shell })} />
                </SettingsRow>
                <SettingsRow title={t("settings.terminal.font")} hint={t("settings.terminal.font_hint")}>
                  <TextInput value={prefs.fontSize ? String(prefs.fontSize) : ""} placeholder="12" type="number" onSave={(v) => void save({ fontSize: v ? Number(v) : 0 })} />
                </SettingsRow>
              </SettingsGroup>
            </Page>
          )}
          {section === "notifications" && (
            <Page title={t("settings.section.notifications")} hint={t("settings.notifications.hint")}>
              <SettingsGroup>
                <SettingsRow title={t("settings.notifications.system")} hint={t("settings.notifications.system_hint")}>
                  <Switch on={!prefs.notificationsOff} onChange={(on) => void save({ notificationsOff: !on })} />
                </SettingsRow>
              </SettingsGroup>
            </Page>
          )}
          {section === "shortcuts" && (
            <Page title={t("settings.section.shortcuts")}>
              <SettingsGroup>
                {SHORTCUTS.map(([label, keys]) => (
                  <SettingsRow key={label} title={t(label)}>
                    <span className="flex gap-1">
                      {keys.map((k) => (
                        <Kbd key={k}>{k}</Kbd>
                      ))}
                    </span>
                  </SettingsRow>
                ))}
              </SettingsGroup>
            </Page>
          )}
          {section === "about" && <AboutSection />}
        </div>
      </div>
    </div>
  );
}

const SPEND_GAP_MS = 60_000;

// One switch per connected AI CLI for its card in the sidebar's usage panel;
// all on unless switched off here. A CLI switched off stays listed (even if no
// longer detected) so it can be switched back on.
function UsageSettings({ prefs, save }: { prefs: Prefs; save: (p: Partial<Prefs>) => Promise<void> }) {
  const t = useT();
  const [clis, setClis] = useState<CLIUsage[] | null>(null);
  const off = prefs.usageOff ?? [];
  const latestClis = useLatest();
  const latestSpend = useLatest();
  // quiet: a read nobody asked for. Its failure keeps what is shown.
  const readClis = useCallback(
    (quiet = false) => {
      const take = latestClis.ask();
      void Projects.CLIUsage().then((l) => take() && setClis(l ?? []), () => !quiet && take() && setClis([]));
    },
    [latestClis],
  );
  useEffect(() => readClis(), [readClis, off.join(",")]);
  const toggle = (id: string, on: boolean) => void save({ usageOff: on ? off.filter((x) => x !== id) : [...off, id] });
  // The pay-per-token CLIs (connected, switched on) and their weekly budgets.
  const [spend, setSpend] = useState<Map<string, CLISpend>>(new Map());
  const readSpend = useCallback(
    (quiet = false) => {
      const take = latestSpend.ask();
      return Projects.UsageSpend().then(
        (l) => take() && setSpend(new Map((l ?? []).map((s) => [s.cli, s]))),
        () => !quiet && take() && setSpend(new Map()),
      );
    },
    [latestSpend],
  );
  useEffect(() => void readSpend(), [readSpend, off.join(",")]);
  // The spend reads the CLIs' session logs: as often as the sidebar's panel, no more.
  useOnReturn(() => (readClis(true), void readSpend(true)), SPEND_GAP_MS);
  const budgetSaved = () => {
    void readSpend();
    window.dispatchEvent(new Event(USAGE_PREFS_EVENT));
  };
  return (
    <Page title={t("settings.section.usage")} hint={t("settings.usage.hint")}>
      <SettingsGroup title={t("settings.usage.group.clis")}>
        {clis === null ? (
          <SettingsRow title={<span className="font-normal text-muted-fg">{t("settings.usage.looking")}</span>} />
        ) : clis.length === 0 ? (
          <SettingsRow title={<span className="font-normal text-muted-fg">{t("settings.usage.none")}</span>} />
        ) : (
          clis.map((c) => (
            <SettingsRow
              key={c.id}
              title={c.name}
              badge={c.detected ? <StatusBadge tone="ok">{t("settings.usage.connected_via", { via: c.via })}</StatusBadge> : <StatusBadge>{t("settings.usage.not_found")}</StatusBadge>}
            >
              {spend.has(c.id) && <BudgetInput cli={c.id} name={c.name} value={budgetInputValue(spend.get(c.id)?.budget)} onSaved={budgetSaved} />}
              <Switch on={!c.off} label={t("settings.usage.switch", { name: c.name })} onChange={(on) => toggle(c.id, on)} />
            </SettingsRow>
          ))
        )}
      </SettingsGroup>
      <SettingsGroup title={t("settings.usage.group.live")}>
        <SettingsRow title={t("settings.usage.live")} hint={t("settings.usage.live_hint")}>
          <Switch on={!!prefs.claudeLiveUsage} onChange={(on) => void save({ claudeLiveUsage: on })} />
        </SettingsRow>
      </SettingsGroup>
      <div className="space-y-2 px-0.5">
        <p className="text-xs text-muted-fg">{t("settings.usage.percentages")}</p>
        <p className="text-xs text-muted-fg">{t("settings.usage.spend")}</p>
      </div>
    </Page>
  );
}

// A spend CLI's weekly budget in USD: saved on blur or Enter (SetSpendBudget),
// Escape undoes; a value that does not parse says why under the field and
// keeps the saved one, a save that fails is a toast.
function BudgetInput({ cli, name, value, onSaved }: { cli: string; name: string; value: string; onSaved: () => void }) {
  const t = useT();
  const [draft, setDraft] = useState(value);
  const [status, setStatus] = useState<{ kind: "" | "saving" | "saved" | "invalid"; msg?: string }>({ kind: "" });
  // The saved budget changing elsewhere never takes what is being typed.
  const saved = useRef(value);
  useEffect(() => {
    const before = saved.current;
    saved.current = value;
    setDraft((d) => (d === before ? value : d));
  }, [value]);
  const commit = async () => {
    const parsed = parseBudget(draft);
    if (!parsed.ok) return setStatus({ kind: "invalid", msg: parsed.error });
    const next = budgetInputValue({ weekly: parsed.value, currency: "USD" });
    if (next === value) return setDraft(value);
    setStatus({ kind: "saving" });
    try {
      await Projects.SetSpendBudget(cli, parsed.value);
      setDraft(next);
      setStatus({ kind: "saved" });
      onSaved();
    } catch (err) {
      setStatus({ kind: "" });
      toastError(err);
    }
  };
  return (
    <div className="flex max-w-[16rem] shrink-0 flex-col items-end gap-0.5 text-right">
      <label className="flex items-center gap-1.5 text-[11px] text-muted-fg">
        {t("settings.budget.label")}
        <input
          value={draft}
          inputMode="decimal"
          placeholder={t("settings.budget.placeholder")}
          aria-label={t("settings.budget.aria", { name })}
          aria-invalid={status.kind === "invalid"}
          onChange={(e) => (setDraft(e.target.value), setStatus({ kind: "" }))}
          onBlur={() => void commit()}
          onKeyDown={(e) => {
            if (e.key === "Enter") e.currentTarget.blur();
            if (e.key === "Escape") (setDraft(value), setStatus({ kind: "" }));
          }}
          className={`h-7 w-16 rounded-md border bg-bg px-1.5 text-right text-xs tabular-nums outline-none select-text placeholder:text-muted-fg/60 focus:border-accent/60 ${status.kind === "invalid" ? "border-red-400/70" : "border-line-strong"}`}
        />
      </label>
      <span role="status" className={`text-[10px] ${status.kind === "invalid" ? "text-red-400" : "text-muted-fg"}`}>
        {status.kind === "saving" ? t("common.saving") : status.kind === "saved" ? t("common.saved") : status.kind === "invalid" ? status.msg : ""}
      </span>
    </div>
  );
}

// The app's language: System (the OS's, when orch speaks it, else English)
// or one chosen. It applies at once, no restart, and is saved with the prefs.
function LanguageSettings() {
  const t = useT();
  useLanguage();
  const [pref, setPref] = useState<LanguagePref>(getLanguagePref());
  const system = LANGUAGE_NAMES[resolveLanguage("system", systemLanguages())];
  const saveLanguage = async (v: LanguagePref) => {
    setPref(v);
    applyLanguagePref(v);
    try {
      await Projects.SetLanguage(v);
    } catch (err) {
      toastError(err);
    }
  };
  return (
    <Page title={t("settings.language.title")} hint={t("settings.language.hint")}>
      <SettingsGroup>
        <SettingsRow title={t("settings.language.label")}>
          <Select
            value={pref}
            lang={getLanguage()}
            options={LANGUAGE_PREFS.map((v) => ({
              value: v,
              label: v === "system" ? t("settings.language.system_is", { language: system }) : LANGUAGE_NAMES[v],
              lang: v === "system" ? undefined : v,
            }))}
            onChange={(v) => void saveLanguage(v)}
          />
        </SettingsRow>
      </SettingsGroup>
    </Page>
  );
}

// The versions and the settings file; the update check lives in General.
function AboutSection() {
  const t = useT();
  const { about } = useAbout();
  const source = about?.orchSource === "bundled" ? t("settings.about.bundled") : about?.orchSource === "path" ? t("settings.about.from_path") : "";
  return (
    <Page title={t("settings.section.about")}>
      <SettingsGroup title={t("settings.about.group.versions")}>
        <SettingsRow title="orch desktop">
          <span className="text-[13px] text-muted-fg tabular-nums select-text">{about?.version ?? "…"}</span>
        </SettingsRow>
        <SettingsRow
          title="orch CLI"
          hint={
            about ? (
              about.orch ? (
                <span className="font-mono break-all select-text">{about.orch}</span>
              ) : (
                <span className="text-yellow-400">{t("settings.about.not_on_path")}</span>
              )
            ) : (
              "…"
            )
          }
          badge={
            about?.orchMismatch && (
              <span role="status" className="text-xs text-yellow-400">
                {t("settings.about.mismatch", { orch: about.orchVersion.replace(/^orch version\s*/, ""), app: about.version })}
              </span>
            )
          }
        >
          {about?.orch && (about.orchVersion || source) && (
            <span className="text-right text-[13px] text-muted-fg select-text">
              {about.orchVersion && <span>{about.orchVersion}</span>}
              {source && <span className="ml-2">({source})</span>}
            </span>
          )}
        </SettingsRow>
        <SettingsRow title={t("settings.about.file")} hint={<span className="font-mono break-all select-text">{about?.settings ?? "…"}</span>} />
      </SettingsGroup>
    </Page>
  );
}
