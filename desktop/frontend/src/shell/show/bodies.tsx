import type { ComponentType } from "react";
import type { ShowDone, Shown } from "../../show";
import { AgentChart } from "./AgentChart";
import { AgentTable } from "./AgentTable";
import { EstimateCard } from "./EstimateCard";
import { OptionsCard } from "./OptionsCard";
import { PermissionsCard } from "./PermissionsCard";
import { SpendChart } from "./SpendChart";
import { TasksTable } from "./TasksTable";

// The lazy chunk's entry (ShowItem's React.lazy): one body per component.
// Everything heavy a body needs (TanStack Table, Recharts) is imported from here down,
// never from the main bundle.
export type BodyProps = { shown: Shown; done?: ShowDone };

const BODIES: Record<string, ComponentType<BodyProps>> = {
  tasks: TasksTable,
  options: OptionsCard,
  estimate: EstimateCard,
  spend: SpendChart,
  chart: AgentChart,
  table: AgentTable,
  permissions: PermissionsCard,
};

export default function Body(props: BodyProps) {
  const B = BODIES[props.shown.component];
  // ShowItem's boundary turns this into the text fallback.
  if (!B) throw new Error(`no body for ${props.shown.component}`);
  return <B {...props} />;
}
