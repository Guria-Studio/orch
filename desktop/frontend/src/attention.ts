import { projectBase, type ProjectTasks, type Task } from "./api";

// docs/arch/005-orca-style-sidebar.md C6 and decision D9. Signatures from F12.1.
export type AttentionReason = "question" | "stalled" | "ci_failing";
export type AttentionItem = { projectBase: string; projectName: string; projectRoot: string; taskId: string; title: string; reason: AttentionReason; at: string };

// Why a task needs the operator now: a question it is blocked on, or an
// in-progress agent whose log went silent (#533). Null for everything else.
export function needsOperator(t: Task): "question" | "stalled" | null {
  if (t.status === "blocked" && t.question) return "question";
  if (t.status === "in-progress" && t.stalled) return "stalled";
  return null;
}

// Unparseable timestamps sort last, so a bad value never throws the order off.
const millis = (s: string): number => {
  const n = Date.parse(s);
  return Number.isNaN(n) ? Number.NEGATIVE_INFINITY : n;
};

// Every task across the projects that needs the operator, reason by
// precedence question > stalled > ci_failing (the rule of src/home.ts), newest first.
export function railAttention(projects: ProjectTasks[]): AttentionItem[] {
  const items: AttentionItem[] = [];
  for (const p of projects) {
    for (const t of p.tasks) {
      const reason = needsOperator(t) ?? (t.ci_status === "failure" && t.status !== "done" ? "ci_failing" : null);
      if (reason === null) continue;
      items.push({
        projectBase: projectBase(p),
        projectName: p.project_name,
        projectRoot: p.root,
        taskId: t.id,
        title: t.title,
        reason,
        at: t.last_updated,
      });
    }
  }
  return items.sort((a, b) => {
    const [x, y] = [millis(a.at), millis(b.at)];
    return x === y ? 0 : x > y ? -1 : 1;
  });
}
