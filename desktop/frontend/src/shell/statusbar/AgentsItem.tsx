import { useT } from "../../i18n";
import { agentsLabel } from "../../statusBarAgents";
import { cliName } from "../usageSpend";
import { AgentLogo } from "../AgentPicker";
import type { FooterActions } from "../StatusBar";
import type { HostAgents } from "./agents";

// The agent CLIs the folder's host has: a logo for each found, "N not found"
// for the rest (its tooltip names them). The whole item opens Settings › Agents.
export function AgentsItem({ agents, actions }: { agents: HostAgents | null; actions: FooterActions }) {
  const t = useT();
  if (!agents) return null;
  const missing = agents.missing.map((id) => t("statusbar.agents.one_not_found", { name: cliName(id) })).join("\n");
  return (
    <button type="button" onClick={() => actions.openSettings("agents")} title={missing || agentsLabel(agents, t)} className="flex shrink-0 items-center gap-1.5 rounded px-1 hover:bg-white/[0.06] hover:text-fg">
      {agents.found.map((id) => (
        <AgentLogo key={id} id={id} className="size-3.5" />
      ))}
      {agents.missing.length > 0 && <span>{t("statusbar.agents.not_found", { count: agents.missing.length })}</span>}
    </button>
  );
}
