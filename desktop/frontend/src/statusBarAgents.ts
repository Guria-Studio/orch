import type { t } from "./i18n";
import type { AgentInfo, CLIUsage } from "./models";
import { KNOWN_CLIS } from "./statusBar";

// What the footer's agents item shows: which of the seven known agent CLIs the
// active folder's host has (docs/arch/006-status-bar.md, D2). Pure: no DOM, no
// bindings.
export type HostAgents = { found: string[]; missing: string[] };

const split = (has: (cli: string) => boolean): HostAgents => ({
  found: KNOWN_CLIS.filter(has),
  missing: KNOWN_CLIS.filter((c) => !has(c)),
});

// A local folder: the usage snapshot's CLIs. One switched off in Settings ›
// Usage is still on the machine, so it counts as found.
export function agentsFound(local: readonly CLIUsage[]): HostAgents {
  const detected = new Set(local.filter((c) => c.detected).map((c) => c.id));
  return split((c) => detected.has(c));
}

// A folder on a server: the agents its host lists. A row with no `cli` is one
// of the project's own acp.agents that orch does not know; it is not a CLI.
export function agentsFoundRemote(list: readonly AgentInfo[]): HostAgents {
  const listed = new Set(list.map((a) => a.cli).filter(Boolean));
  return split((c) => listed.has(c));
}

type Translate = typeof t;

// The item's accessible name and tooltip: "Agent CLIs: 2 found, 5 not found".
export function agentsLabel(a: HostAgents, t: Translate): string {
  return t("statusbar.agents.label", { found: a.found.length, missing: t("statusbar.agents.not_found", { count: a.missing.length }) });
}
