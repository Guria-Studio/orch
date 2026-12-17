import type { ComponentType } from "react";
import type { ShowDone, Shown } from "../../show";
import { OptionsCard } from "./OptionsCard";
import { TasksTable } from "./TasksTable";

// The lazy chunk's entry (ShowItem's React.lazy): one body per component.
// Everything heavy a body needs (TanStack Table) is imported from here down,
// never from the main bundle.
export type BodyProps = { shown: Shown; done?: ShowDone };

const BODIES: Record<string, ComponentType<BodyProps>> = {
  tasks: TasksTable,
  options: OptionsCard,
};

export default function Body(props: BodyProps) {
  const B = BODIES[props.shown.component];
  // ShowItem's boundary turns this into the text fallback.
  if (!B) throw new Error(`no body for ${props.shown.component}`);
  return <B {...props} />;
}
