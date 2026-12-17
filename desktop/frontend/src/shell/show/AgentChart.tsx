import { useT } from "../../i18n";
import { agentTitle } from "../../show";
import type { BodyProps } from "./bodies";

// The agent's Chart (PRD FR-20). Drawn in F11.2.T1.
export function AgentChart({ shown }: BodyProps) {
  const t = useT();
  return <div className="text-xs text-muted-fg">{agentTitle(shown) || t("show.heading.chart")}</div>;
}
