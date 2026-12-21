import { needsOperator } from "./attention";
import type { ProjectTasks } from "./api";

// docs/arch/005-orca-style-sidebar.md C6 and decision D9. Signature from F12.1.
export type AgentCounters = { working: number; waiting: number };

// working: in-progress and not stalled. waiting: what needs the operator
// (in-progress and stalled, or blocked on a question), across every project.
export function agentCounters(projects: ProjectTasks[]): AgentCounters {
  const counters: AgentCounters = { working: 0, waiting: 0 };
  for (const p of projects) {
    for (const t of p.tasks) {
      if (needsOperator(t) !== null) counters.waiting++;
      else if (t.status === "in-progress") counters.working++;
    }
  }
  return counters;
}
