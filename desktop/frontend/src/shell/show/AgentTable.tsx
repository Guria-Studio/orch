import { useT } from "../../i18n";
import { agentTitle } from "../../show";
import type { BodyProps } from "./bodies";

// The agent's Table (PRD FR-21). Drawn in F11.2.T2.
export function AgentTable({ shown }: BodyProps) {
  const t = useT();
  return <div className="text-xs text-muted-fg">{agentTitle(shown) || t("show.heading.table")}</div>;
}
