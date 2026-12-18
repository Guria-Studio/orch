import type { ProjectTasks, Task } from "./api";

// docs/arch/005-orca-style-sidebar.md C6. Signatures from F12.1; F12.3 fills the bodies.
export type AttentionReason = "question" | "stalled" | "ci_failing";
export type AttentionItem = { projectBase: string; projectName: string; projectRoot: string; taskId: string; title: string; reason: AttentionReason; at: string };

export function needsOperator(_t: Task): "question" | "stalled" | null {
  return null;
}

export function railAttention(_projects: ProjectTasks[]): AttentionItem[] {
  return [];
}
