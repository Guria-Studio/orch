import type { ProjectTasks, Task } from "../api";
import { decisionText, nextStep, type Shown } from "../decision";
import { useT } from "../i18n";

// A person's decision where the block reason was: what and when, then what
// happens now. The whole text is on hover, and in the open form (the page).
export function DecisionLine({ task, decision, project, layout }: { task: Task; decision: Shown; project: ProjectTasks; layout: "card" | "row" | "page" }) {
  const t = useT();
  const { line, full, next } = decisionText(t, decision, decision.next ?? nextStep(task, decision, project.tasks, project.run));
  if (layout === "row") {
    return (
      <span title={`${full}\n${next}`.trim()} className="min-w-0 truncate text-2xs text-sky-300">
        <span>{line}</span>
        {next && <span className="text-muted-fg"> — {next}</span>}
      </span>
    );
  }
  const page = layout === "page";
  return (
    <div title={page ? undefined : full} className={page ? "text-[13px]" : "mt-1 text-2xs"}>
      <div className={page ? "font-medium whitespace-pre-wrap text-sky-300" : "truncate text-sky-300"}>{page ? full : line}</div>
      {next && <div className={page ? "text-muted-fg" : "truncate text-muted-fg"}>{next}</div>}
    </div>
  );
}
