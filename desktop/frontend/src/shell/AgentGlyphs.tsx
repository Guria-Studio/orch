import { brandFor } from "../agentBrand";
import { useT } from "../i18n";
import type { AgentGlyph } from "../sidebarModel";
import { AgentLogo } from "./AgentPicker";

// The accessible name: a task's agent says who and in what state ("Claude
// working on T7"); a chat's is its title.
function glyphName(a: AgentGlyph, t: ReturnType<typeof useT>): string {
  if (a.kind !== "task") return a.label || t("rows.agent_fallback");
  const agent = a.brand ? brandFor(a.brand).name : t("rows.agent_fallback");
  const task = a.taskId ?? a.label;
  const key = a.attention === "question" ? "rows.task.question" : a.attention === "stalled" ? "rows.task.stalled" : "rows.task.working";
  return t(key, { agent, task });
}

// The agents working on a row, each as its logo (docs/arch/005 C12). A working
// agent has a spinning ring (a static one under reduced motion), one that needs
// the person a `!` badge. The label is the accessible name and the tooltip.
export function AgentGlyphs({ agents }: { agents: AgentGlyph[] }) {
  const t = useT();
  if (agents.length === 0) return null;
  return (
    <span className="flex shrink-0 items-center gap-1">
      {agents.map((a) => {
        const label = glyphName(a, t);
        return (
          <span key={a.key} role="img" aria-label={label} title={label} data-working={a.working ? "true" : undefined} className="relative flex size-4 items-center justify-center">
            {a.working && <span data-ring className="absolute inset-0 animate-spin rounded-full border border-transparent border-t-accent-soft motion-reduce:animate-none motion-reduce:border-accent-soft/60" />}
            <AgentLogo id={a.brand} className="size-3" />
            {a.attention && (
              <span data-attention={a.attention} title={t("rows.attention")} className="absolute -top-1 -right-1 flex size-2.5 items-center justify-center rounded-full bg-yellow-500 text-[8px] leading-none font-bold text-black">
                !
              </span>
            )}
          </span>
        );
      })}
    </span>
  );
}
