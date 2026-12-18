import type { AgentGlyph } from "../sidebarModel";
import { AgentLogo } from "./AgentPicker";

// The agents working on a row, each as its logo (docs/arch/005 C12). Skeleton:
// F13.3 adds the spinning ring while working and the attention badge.
export function AgentGlyphs({ agents }: { agents: AgentGlyph[] }) {
  if (agents.length === 0) return null;
  return (
    <span className="flex shrink-0 items-center gap-0.5">
      {agents.map((a) => (
        <span key={a.key} title={a.label} className="flex">
          <AgentLogo id={a.brand} className="size-3.5" />
        </span>
      ))}
    </span>
  );
}
