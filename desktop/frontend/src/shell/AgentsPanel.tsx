import type { AgentCounters } from "../agentsPanel";

// Stub (F12.3 fills it): one plain button showing the two numbers.
export function AgentsPanel({ counters, onOpen }: { counters: AgentCounters; onOpen: () => void }) {
  return (
    <button type="button" onClick={onOpen}>
      {counters.working} {counters.waiting}
    </button>
  );
}
