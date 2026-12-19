import type { CLIUsage } from "../../models";

// What the footer's agents item reads: the agent CLIs the active folder's host
// has. F15.3 fills it; until then it knows nothing, and the item draws nothing.
export type HostAgents = { found: string[]; missing: string[] };

// `local` is the usage snapshot's CLIs for a local folder, null for one on a server.
export function useHostAgents(root: string, enabled: boolean, refreshKey: number, local: CLIUsage[] | null): HostAgents | null {
  void root;
  void enabled;
  void refreshKey;
  void local;
  return null;
}
