import type { ProjectTasks } from "./api";

// docs/arch/005-orca-style-sidebar.md C6. Signature from F12.1; F12.3 fills the body.
export type AgentCounters = { working: number; waiting: number };

export function agentCounters(_projects: ProjectTasks[]): AgentCounters {
  return { working: 0, waiting: 0 };
}
