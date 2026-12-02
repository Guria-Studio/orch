import { useCallback, useEffect, useState, type ReactNode } from "react";
import { Bell, Bot, BookOpen, Folder, Gauge, Info, Keyboard, Languages, SquareTerminal } from "lucide-react";
import { ChatService, Projects, Vault } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { About, CLISpend, CLIUsage, Prefs, VaultStatus } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import type { Workspace } from "../api";
import { Kbd } from "./bits";
import { ProjectsSetup, SHORTCUTS } from "./Main";
import { USAGE_PREFS_EVENT } from "./Usage";
import { budgetInputValue, parseBudget } from "./usageSpend";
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

export type Section = "folders" | "language" | "agents" | "usage" | "terminal" | "notifications" | "vault" | "about" | "shortcuts";

const SECTIONS: { id: Section; label: MessageKey; icon: typeof Folder }[] = [
  { id: "folders", label: "settings.section.folders", icon: Folder },
  { id: "language", label: "settings.language.title", icon: Languages },
  { id: "agents", label: "settings.section.agents", icon: Bot },
  { id: "usage", label: "settings.section.usage", icon: Gauge },
  { id: "terminal", label: "settings.section.terminal", icon: SquareTerminal },
  { id: "notifications", label: "settings.section.notifications", icon: Bell },
  { id: "vault", label: "settings.section.vault", icon: BookOpen },
  { id: "shortcuts", label: "settings.section.shortcuts", icon: Keyboard },
  { id: "about", label: "settings.section.about", icon: Info },
];

const errorText = (err: unknown) => String((err as Error)?.message ?? err);

// The window's preferences (desktop.json, through the Go side), read once
// and again after each save.
export function usePrefs() {
  const [prefs, setPrefs] = useState<Prefs>({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] });
  // The saved language applies as soon as the prefs arrive (the cast keeps
  // this compiling before the bindings carry Prefs.language).
  const reload = useCallback(
    () =>
      Projects.Prefs().then((p) => {
        setPrefs(p);
        applyLanguagePref((p as { language?: string }).language);
      }, () => {}),
    [],
  );
  useEffect(() => void reload(), [reload]);
  return { prefs, reload };
}

// Settings, after Orca's and VS Code's: the sections down the left, one
// shown at a time. Each field saves when it changes (on blur or Enter); a
// refused value says why and keeps the saved one.
export function SettingsPage({
  section,
  onSection,
  notice,
  prefs,
  onSaved,
  onChanged,
  workspaces,
}: {
  section: Section;
  onSection: (s: Section) => void;
  notice: string;
  prefs: Prefs;
  onSaved: () => void;
  onChanged: () => void;
  workspaces: Workspace[];
}) {
  const t = useT();
  const [error, setError] = useState("");
  useEffect(() => setError(""), [section]);
  const save = async (patch: Partial<Prefs>) => {
    setError("");
    try {
      await Projects.SetPrefs({ ...prefs, ...patch });
    } catch (err) {
      setError(errorText(err));
    }
    onSaved();
    window.dispatchEvent(new Event(USAGE_PREFS_EVENT));
  };

  return (
    <div className="flex h-full">
      <nav className="w-48 shrink-0 border-r border-line p-2">
        <h1 className="px-2 pt-2 pb-3 text-sm font-semibold">{t("settings.title")}</h1>
        {SECTIONS.map(({ id, label, icon: Icon }) => (
          <button
            key={id}
            type="button"
            onClick={() => onSection(id)}
            className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] ${section === id ? "bg-sidebar-accent text-fg" : "text-fg/60 hover:bg-white/5 hover:text-fg"}`}
          >
            <Icon className="size-4" strokeWidth={1.75} /> {t(label)}
          </button>
        ))}
      </nav>
      <div className="min-w-0 flex-1 overflow-y-auto">
        <div className="max-w-2xl px-8 py-8">
          {section === "folders" && (
            <Page title={t("settings.section.folders")} hint={t("settings.folders.hint")}>
              <ProjectsSetup notice={notice} onChanged={onChanged} />
            </Page>
          )}
          {section === "language" && <LanguageSettings onError={setError} />}
          {section === "agents" && <Agents prefs={prefs} workspaces={workspaces} save={save} />}
          {section === "usage" && <UsageSettings prefs={prefs} save={save} />}
          {section === "terminal" && (
            <Page title={t("settings.section.terminal")} hint={t("settings.terminal.hint")}>
              <Field label={t("settings.terminal.shell")} hint={t("settings.terminal.shell_hint")}>
                <TextInput value={prefs.shell ?? ""} placeholder="$SHELL" label={t("settings.terminal.shell")} mono onSave={(shell) => void save({ shell })} />
              </Field>
              <Field label={t("settings.terminal.font")} hint={t("settings.terminal.font_hint")}>
                <TextInput
                  value={prefs.fontSize ? String(prefs.fontSize) : ""}
                  placeholder="12"
                  label={t("settings.terminal.font")}
                  type="number"
                  onSave={(v) => void save({ fontSize: v ? Number(v) : 0 })}
                />
              </Field>
            </Page>
          )}
          {section === "notifications" && (
            <Page title={t("settings.section.notifications")} hint={t("settings.notifications.hint")}>
              <Field label={t("settings.notifications.system")} hint={t("settings.notifications.system_hint")}>
                <Switch on={!prefs.notificationsOff} label={t("settings.notifications.system")} onChange={(on) => void save({ notificationsOff: !on })} />
              </Field>
            </Page>
          )}
          {section === "vault" && <VaultSettings />}
          {section === "shortcuts" && (
            <Page title={t("settings.section.shortcuts")}>
              <dl className="divide-y divide-line rounded-lg border border-line">
                {SHORTCUTS.map(([label, keys]) => (
                  <div key={label} className="flex items-center gap-3 px-3 py-2">
                    <dt className="flex-1 text-[13px]">{t(label)}</dt>
                    <dd className="flex gap-1">
                      {keys.map((k) => (
                        <Kbd key={k}>{k}</Kbd>
                      ))}
                    </dd>
                  </div>
                ))}
              </dl>
            </Page>
          )}
          {section === "about" && <AboutSection />}
          {error && <p className="mt-4 text-xs text-red-400 select-text">{error}</p>}
        </div>
      </div>
    </div>
  );
}

// The default agent, picked from what the folders configure (acp.agents) or
// typed as agent[/model].
function Agents({ prefs, workspaces, save }: { prefs: Prefs; workspaces: Workspace[]; save: (p: Partial<Prefs>) => Promise<void> }) {
  const t = useT();
  const [agents, setAgents] = useState<string[]>([]);
  const roots = workspaces.map((w) => w.root).join("\n");
  useEffect(() => {
    void Promise.all(
      roots
        .split("\n")
        .filter(Boolean)
        .map((r) => ChatService.Agents(r).then((a) => a ?? [], () => [] as string[])),
    ).then((lists) => setAgents([...new Set(lists.flat())].sort()));
  }, [roots]);
  return (
    <Page title={t("settings.section.agents")} hint={t("settings.agents.hint")}>
      <Field label={t("settings.agents.default")} hint={t("settings.agents.default_hint")}>
        <TextInput value={prefs.defaultAgent ?? ""} placeholder="claude-acp" label={t("settings.agents.default")} mono list="settings-agents" onSave={(defaultAgent) => void save({ defaultAgent })} />
        <datalist id="settings-agents">
          {agents.map((a) => (
            <option key={a} value={a} />
          ))}
        </datalist>
      </Field>
      {agents.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {agents.map((a) => (
            <button
              key={a}
              type="button"
              onClick={() => void save({ defaultAgent: a })}
              className={`rounded-md border px-2 py-0.5 font-mono text-xs ${a === prefs.defaultAgent ? "border-accent/60 text-accent-soft" : "border-line-strong text-fg/80 hover:bg-muted"}`}
            >
              {a}
            </button>
          ))}
        </div>
      )}
    </Page>
  );
}

// One switch per connected AI CLI for its card in the sidebar's usage panel;
// all on unless switched off here. A CLI switched off stays listed (even if no
// longer detected) so it can be switched back on.
function UsageSettings({ prefs, save }: { prefs: Prefs; save: (p: Partial<Prefs>) => Promise<void> }) {
  const t = useT();
  const [clis, setClis] = useState<CLIUsage[] | null>(null);
  const off = prefs.usageOff ?? [];
  useEffect(() => void Projects.CLIUsage().then((l) => setClis(l ?? []), () => setClis([])), [off.join(",")]);
  const toggle = (id: string, on: boolean) => void save({ usageOff: on ? off.filter((x) => x !== id) : [...off, id] });
  // The pay-per-token CLIs (connected, switched on) and their weekly budgets.
  const [spend, setSpend] = useState<Map<string, CLISpend>>(new Map());
  const readSpend = useCallback(() => Projects.UsageSpend().then((l) => setSpend(new Map((l ?? []).map((s) => [s.cli, s]))), () => setSpend(new Map())), []);
  useEffect(() => void readSpend(), [readSpend, off.join(",")]);
  const budgetSaved = () => {
    void readSpend();
    window.dispatchEvent(new Event(USAGE_PREFS_EVENT));
  };
  return (
    <Page title={t("settings.section.usage")} hint={t("settings.usage.hint")}>
      {clis === null ? (
        <p className="text-sm text-muted-fg">{t("settings.usage.looking")}</p>
      ) : clis.length === 0 ? (
        <p className="text-sm text-muted-fg">{t("settings.usage.none")}</p>
      ) : (
        <div className="divide-y divide-line rounded-lg border border-line">
          {clis.map((c) => (
            <div key={c.id} className="flex items-center gap-3 px-3 py-2.5">
              <div className="min-w-0 flex-1">
                <div className="text-[13px] font-medium">{c.name}</div>
                <div className="text-xs text-muted-fg">{c.detected ? t("settings.usage.connected_via", { via: c.via }) : t("settings.usage.not_found")}</div>
              </div>
              {spend.has(c.id) && <BudgetInput cli={c.id} name={c.name} value={budgetInputValue(spend.get(c.id)?.budget)} onSaved={budgetSaved} />}
              <Switch on={!c.off} label={t("settings.usage.switch", { name: c.name })} onChange={(on) => toggle(c.id, on)} />
            </div>
          ))}
        </div>
      )}
      <div className="flex items-start gap-3 rounded-lg border border-line px-3 py-2.5">
        <div className="min-w-0 flex-1">
          <div className="text-[13px] font-medium">{t("settings.usage.live")}</div>
          <div className="text-xs text-muted-fg">{t("settings.usage.live_hint")}</div>
        </div>
        <Switch on={!!prefs.claudeLiveUsage} label={t("settings.usage.live")} onChange={(on) => void save({ claudeLiveUsage: on })} />
      </div>
      <p className="text-xs text-muted-fg">{t("settings.usage.percentages")}</p>
      <p className="text-xs text-muted-fg">{t("settings.usage.spend")}</p>
    </Page>
  );
}

// A spend CLI's weekly budget in USD: saved on blur or Enter (SetSpendBudget),
// Escape undoes; a refused value says why and keeps the saved one.
function BudgetInput({ cli, name, value, onSaved }: { cli: string; name: string; value: string; onSaved: () => void }) {
  const t = useT();
  const [draft, setDraft] = useState(value);
  const [status, setStatus] = useState<{ kind: "" | "saving" | "saved" | "error"; msg?: string }>({ kind: "" });
  useEffect(() => setDraft(value), [value]);
  const commit = async () => {
    const parsed = parseBudget(draft);
    if (!parsed.ok) return setStatus({ kind: "error", msg: parsed.error });
    const next = budgetInputValue({ weekly: parsed.value, currency: "USD" });
    if (next === value) return setDraft(value);
    setStatus({ kind: "saving" });
    try {
      await Projects.SetSpendBudget(cli, parsed.value);
      setDraft(next);
      setStatus({ kind: "saved" });
      onSaved();
    } catch (err) {
      setStatus({ kind: "error", msg: errorText(err) });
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
          aria-invalid={status.kind === "error"}
          onChange={(e) => (setDraft(e.target.value), setStatus({ kind: "" }))}
          onBlur={() => void commit()}
          onKeyDown={(e) => {
            if (e.key === "Enter") e.currentTarget.blur();
            if (e.key === "Escape") (setDraft(value), setStatus({ kind: "" }));
          }}
          className={`h-7 w-16 rounded-md border bg-bg px-1.5 text-right text-xs tabular-nums outline-none select-text placeholder:text-muted-fg/60 focus:border-accent/60 ${status.kind === "error" ? "border-red-400/70" : "border-line-strong"}`}
        />
      </label>
      <span role="status" className={`text-[10px] ${status.kind === "error" ? "text-red-400" : "text-muted-fg"}`}>
        {status.kind === "saving" ? t("common.saving") : status.kind === "saved" ? t("common.saved") : status.kind === "error" ? status.msg : ""}
      </span>
    </div>
  );
}

// The NSD vault (vault.go): its address, saved in desktop.json, and its token,
// which goes to a file only the Go side reads and is never shown again.
function VaultSettings() {
  const t = useT();
  const [url, setUrl] = useState("");
  const [hasToken, setHasToken] = useState(false);
  const [replacing, setReplacing] = useState(false);
  const [token, setToken] = useState("");
  const [status, setStatus] = useState<VaultStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const refresh = useCallback(async () => {
    const [st, has] = await Promise.all([Vault.Status(), Vault.HasVaultToken()]);
    setStatus(st);
    setUrl(st.url);
    setHasToken(has);
  }, []);
  useEffect(() => void refresh().catch(() => {}), [refresh]);
  const run = async (fn: () => Promise<unknown>) => {
    setError("");
    setBusy(true);
    try {
      await fn();
    } catch (err) {
      setError(errorText(err));
    }
    await refresh().catch(() => {});
    setBusy(false);
  };
  const saveToken = () =>
    run(async () => {
      await Vault.SetVaultToken(token);
      setToken("");
      setReplacing(false);
    });
  const showInput = !hasToken || replacing;
  return (
    <Page title={t("settings.section.vault")} hint={t("settings.vault.hint")}>
      <Field label={t("settings.vault.url")} hint={t("settings.vault.url_hint")}>
        <TextInput value={status?.url ?? url} placeholder="https://…" label={t("settings.vault.url")} mono onSave={(v) => void run(() => Vault.SetVaultURL(v))} />
      </Field>
      <Field label={t("settings.vault.token")} hint={t(hasToken ? "settings.vault.token_saved" : "settings.vault.token_unsaved")}>
        {showInput ? (
          <form
            className="flex w-full gap-1.5"
            onSubmit={(e) => {
              e.preventDefault();
              void saveToken();
            }}
          >
            <input
              type="password"
              autoComplete="off"
              spellCheck={false}
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder={t("settings.vault.paste")}
              aria-label={t("settings.vault.token_aria")}
              className="h-8 min-w-0 flex-1 rounded-md border border-line-strong bg-bg px-2.5 font-mono text-xs outline-none select-text focus:border-accent/60"
            />
            <button type="submit" disabled={busy || !token.trim()} className="h-8 rounded-md border border-line-strong px-2.5 text-xs hover:bg-muted disabled:opacity-50">
              {t("common.save")}
            </button>
            {replacing && (
              <button type="button" onClick={() => (setReplacing(false), setToken(""))} className="h-8 rounded-md px-2 text-xs text-muted-fg hover:text-fg">
                {t("common.cancel")}
              </button>
            )}
          </form>
        ) : (
          <div className="flex gap-1.5">
            <button type="button" onClick={() => setReplacing(true)} className="h-8 rounded-md border border-line-strong px-2.5 text-xs hover:bg-muted">
              {t("settings.vault.replace")}
            </button>
            <button type="button" disabled={busy} onClick={() => void run(() => Vault.ClearVaultToken())} className="h-8 rounded-md border border-line-strong px-2.5 text-xs text-red-400 hover:bg-muted disabled:opacity-50">
              {t("common.remove")}
            </button>
          </div>
        )}
      </Field>
      <div className="flex items-center gap-3">
        <button
          type="button"
          disabled={busy || !status?.configured}
          onClick={() => void run(async () => setStatus(await Vault.Check()))}
          className="h-8 rounded-md border border-line-strong px-3 text-[13px] hover:bg-muted disabled:opacity-50"
        >
          {t("settings.vault.test")}
        </button>
        <p className="min-w-0 text-xs select-text" role="status">
          {status?.reachable === true && (
            <span className="text-green-400">
              {status.indexedAt
                ? t("settings.vault.connected_indexed", { count: status.notes, when: status.indexedAt })
                : t("settings.vault.connected", { count: status.notes })}
            </span>
          )}
          {status?.reachable === false && <span className="text-red-400">{status.error}</span>}
          {status?.reachable == null && status && !status.configured && <span className="text-muted-fg">{status.error || t("settings.vault.not_configured")}</span>}
        </p>
      </div>
      {error && <p className="text-xs text-red-400 select-text">{error}</p>}
      <p className="text-xs text-muted-fg">{t("settings.vault.storage")}</p>
      <p className="text-xs text-muted-fg">
        {withCode(t("settings.vault.advanced"), { url: "NSD_URL", token: "NSD_TOKEN" })}
      </p>
    </Page>
  );
}

// A message whose {placeholders} name environment variables or paths, each
// shown in monospace.
function withCode(text: string, code: Record<string, string>): ReactNode[] {
  return text.split(/\{(\w+)\}/).map((part, i) =>
    i % 2 ? (
      <span key={i} className="font-mono">
        {code[part] ?? part}
      </span>
    ) : (
      part
    ),
  );
}

// The app's language: System (the OS's, when orch speaks it, else English)
// or one chosen. It applies at once, no restart, and is saved with the prefs.
function LanguageSettings({ onError }: { onError: (msg: string) => void }) {
  const t = useT();
  useLanguage();
  const [pref, setPref] = useState<LanguagePref>(getLanguagePref());
  const system = LANGUAGE_NAMES[resolveLanguage("system", systemLanguages())];
  const saveLanguage = async (v: LanguagePref) => {
    onError("");
    setPref(v);
    applyLanguagePref(v);
    try {
      // TODO(i18n): await Projects.SetLanguage(v);
    } catch (err) {
      onError(errorText(err));
    }
  };
  return (
    <Page title={t("settings.language.title")} hint={t("settings.language.hint")}>
      <Field label={t("settings.language.label")}>
        <select
          value={pref}
          aria-label={t("settings.language.label")}
          lang={getLanguage()}
          onChange={(e) => void saveLanguage(e.target.value as LanguagePref)}
          className="h-8 w-full cursor-pointer rounded-md border border-line-strong bg-bg px-2 text-[13px] outline-none focus:border-accent/60"
        >
          {LANGUAGE_PREFS.map((v) => (
            <option key={v} value={v} lang={v === "system" ? undefined : v}>
              {v === "system" ? t("settings.language.system_is", { language: system }) : LANGUAGE_NAMES[v]}
            </option>
          ))}
        </select>
      </Field>
    </Page>
  );
}

function AboutSection() {
  const t = useT();
  const [about, setAbout] = useState<About | null>(null);
  useEffect(() => void Projects.About().then(setAbout, () => {}), []);
  const row = (label: string, value: ReactNode) => (
    <div className="flex gap-3 px-3 py-2 text-[13px]">
      <dt className="w-32 shrink-0 text-muted-fg">{label}</dt>
      <dd className="min-w-0 break-all select-text">{value}</dd>
    </div>
  );
  return (
    <Page title={t("settings.section.about")}>
      <dl className="divide-y divide-line rounded-lg border border-line">
        {row("orch desktop", about?.version ?? "…")}
        {row(
          "orch CLI",
          about ? (
            about.orch ? (
              <>
                <span className="font-mono text-xs">{about.orch}</span>
                {about.orchVersion && <span className="ml-2 text-muted-fg">{about.orchVersion}</span>}
              </>
            ) : (
              <span className="text-yellow-400">{t("settings.about.not_on_path")}</span>
            )
          ) : (
            "…"
          ),
        )}
        {row(t("settings.about.file"), <span className="font-mono text-xs">{about?.settings ?? "…"}</span>)}
      </dl>
    </Page>
  );
}

function Page({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
  return (
    <section className="space-y-5">
      <header>
        <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
        {hint && <p className="mt-0.5 text-sm text-muted-fg">{hint}</p>}
      </header>
      {children}
    </section>
  );
}

function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_16rem] items-center gap-4 border-b border-line pb-4">
      <div>
        <div className="text-[13px] font-medium">{label}</div>
        {hint && <div className="text-xs text-muted-fg">{hint}</div>}
      </div>
      <div className="flex justify-end">{children}</div>
    </div>
  );
}

// An input that saves on blur or Enter when it changed; Escape undoes.
function TextInput({ value, placeholder, label, type = "text", mono, list, onSave }: { value: string; placeholder?: string; label?: string; type?: "text" | "number"; mono?: boolean; list?: string; onSave: (v: string) => void }) {
  const [draft, setDraft] = useState(value);
  useEffect(() => setDraft(value), [value]);
  return (
    <input
      value={draft}
      type={type}
      list={list}
      placeholder={placeholder}
      aria-label={label}
      min={type === "number" ? 8 : undefined}
      max={type === "number" ? 32 : undefined}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => draft.trim() !== value && onSave(draft.trim())}
      onKeyDown={(e) => {
        if (e.key === "Enter") e.currentTarget.blur();
        if (e.key === "Escape") setDraft(value);
      }}
      className={`h-8 w-full rounded-md border border-line-strong bg-bg px-2.5 text-[13px] outline-none select-text placeholder:text-muted-fg/60 focus:border-accent/60 ${mono ? "font-mono text-xs" : ""}`}
    />
  );
}

function Switch({ on, label, onChange }: { on: boolean; label: string; onChange: (on: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      onClick={() => onChange(!on)}
      className={`relative h-5 w-9 rounded-full transition-colors ${on ? "bg-accent" : "bg-muted"}`}
    >
      <span className={`absolute top-0.5 left-0.5 size-4 rounded-full bg-white transition-transform ${on ? "translate-x-4" : ""}`} />
    </button>
  );
}
