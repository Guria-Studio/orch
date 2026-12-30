import { useCallback, useEffect, useState } from "react";
import { Bot, RefreshCw } from "lucide-react";
import { ChatService } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { InstalledAgent, Prefs } from "../models";
import type { Workspace } from "../api";
import { splitSpec } from "../agentPicker";
import { useT } from "../i18n";
import { usageStore } from "../usageStore";
import { AgentLogo } from "./AgentPicker";
import { SettingsGroup, SettingsPage, SettingsRow, Select, StatusBadge, TextInput } from "./settingsRows";

// Settings → Agents, after Orca's: the default agent picked from those orch
// finds on this machine (or a custom ACP id typed), then one row per agent
// found, with the CLI it runs and how orch can use it: a chat (ACP) and/or a
// terminal tab. Nothing here is run: the Go side only looks (PATH, stats).

const CUSTOM = "custom";

export function AgentsSettings({ prefs, workspaces, save }: { prefs: Prefs; workspaces: Workspace[]; save: (p: Partial<Prefs>) => Promise<void> }) {
  const t = useT();
  const installed = useInstalledAgents();
  const configured = useConfiguredAgents(workspaces);

  const saved = prefs.defaultAgent ?? "";
  // Only the agents found here: ChatService.Agents also lists every id of
  // orch's ACP registry, installed or not, so those stay chips below.
  const known = (installed.agents ?? []).map((a) => ({ value: a.id, label: a.name }));
  // A saved id the list does not have, or one with a model, is shown typed.
  const { id: savedID, model } = splitSpec(saved);
  const savedIsCustom = saved !== "" && (model !== "" || (installed.agents !== null && !known.some((o) => o.value === savedID)));
  const [customOpen, setCustomOpen] = useState(false);
  const custom = customOpen || savedIsCustom;
  const selected = custom ? CUSTOM : saved;

  const pick = (v: string) => {
    if (v === CUSTOM) return setCustomOpen(true);
    setCustomOpen(false);
    void save({ defaultAgent: v });
  };

  return (
    <SettingsPage title={t("settings.section.agents")} hint={t("settings.agents.hint")}>
      <SettingsGroup title={t("settings.agents.group")}>
        <SettingsRow title={t("settings.agents.default")} hint={t("settings.agents.default_hint")} icon={selected && selected !== CUSTOM ? <AgentLogo id={selected} /> : <Bot />}>
          <Select
            value={selected}
            options={[
              { value: "", label: t("settings.agents.last_picked") },
              // While the list loads, the saved id stays selectable.
              ...(installed.agents === null && saved && !savedIsCustom ? [{ value: saved, label: saved }] : []),
              ...known,
              { value: CUSTOM, label: t("settings.agents.custom_option") },
            ]}
            onChange={pick}
          />
        </SettingsRow>
        {custom && (
          <SettingsRow title={t("settings.agents.custom")} hint={t("settings.agents.custom_hint")}>
            <TextInput value={savedIsCustom ? saved : ""} placeholder="claude-acp" mono onSave={(defaultAgent) => void save({ defaultAgent })} />
          </SettingsRow>
        )}
        {configured.length > 0 && (
          <SettingsRow title={t("settings.agents.configured")}>
            <div className="flex max-w-80 flex-wrap justify-end gap-1.5">
              {configured.map((a) => (
                <button
                  key={a}
                  type="button"
                  onClick={() => (setCustomOpen(false), void save({ defaultAgent: a }))}
                  className={`rounded-md border px-2 py-0.5 font-mono text-xs ${a === saved ? "border-accent/60 text-accent-soft" : "border-line-strong text-fg/80 hover:bg-muted"}`}
                >
                  {a}
                </button>
              ))}
            </div>
          </SettingsRow>
        )}
      </SettingsGroup>
      <InstalledGroup installed={installed} />
    </SettingsPage>
  );
}

// The agents on this machine (ChatService.InstalledAgents); null while it looks.
function useInstalledAgents() {
  const [agents, setAgents] = useState<InstalledAgent[] | null>(null);
  const refresh = useCallback(() => {
    void ChatService.InstalledAgents().then(
      (l) => setAgents(l ?? []),
      () => setAgents([]),
    );
  }, []);
  useEffect(refresh, [refresh]);
  // The button also re-reads the usage snapshot the footer's agents item shows.
  const refreshAll = useCallback(() => {
    refresh();
    void usageStore.refresh();
  }, [refresh]);
  return { agents, refresh: refreshAll };
}

// The ids the folders' acp.agents (and orch's ACP registry) name.
function useConfiguredAgents(workspaces: Workspace[]) {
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
  return agents;
}

function InstalledGroup({ installed }: { installed: ReturnType<typeof useInstalledAgents> }) {
  const t = useT();
  const { agents, refresh } = installed;
  return (
    <SettingsGroup
      title={t("settings.agents.installed")}
      action={
        <>
          {agents !== null && agents.length > 0 && <span className="rounded-full border border-line-strong px-2 py-px text-2xs text-muted-fg">{t("settings.agents.detected", { n: agents.length })}</span>}
          <button type="button" onClick={refresh} className="flex items-center gap-1 rounded px-1.5 py-0.5 text-xs text-muted-fg hover:bg-white/5 hover:text-fg">
            <RefreshCw aria-hidden="true" className="size-3" /> {t("settings.agents.refresh")}
          </button>
        </>
      }
    >
      {agents === null ? (
        <SettingsRow title={<span className="font-normal text-muted-fg">{t("settings.usage.looking")}</span>} />
      ) : agents.length === 0 ? (
        <SettingsRow title={<span className="font-normal text-muted-fg">{t("settings.agents.none")}</span>} hint={t("settings.agents.none_hint")} />
      ) : (
        agents.map((a) => (
          <div key={a.id} data-agent={a.id}>
            <SettingsRow
              icon={<AgentLogo id={a.id} />}
              title={a.name}
              hint={
                <span className="block truncate font-mono text-2xs select-text" title={[a.command, a.chatCommand].filter(Boolean).join("\n")}>
                  {a.command}
                  {a.chatCommand && <span className="text-muted-fg/70"> · {a.chatCommand}</span>}
                </span>
              }
            >
              <span className="flex flex-wrap items-center gap-1.5">
                {a.chat ? (
                  <StatusBadge tone="ok">{t("settings.agents.chat")}</StatusBadge>
                ) : (
                  <span title={a.chatError}>
                    <StatusBadge>{t("settings.agents.no_chat")}</StatusBadge>
                  </span>
                )}
                {a.terminal && <StatusBadge tone="ok">{t("settings.agents.cli")}</StatusBadge>}
              </span>
            </SettingsRow>
          </div>
        ))
      )}
    </SettingsGroup>
  );
}
