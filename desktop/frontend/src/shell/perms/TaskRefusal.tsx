import type { ReactNode } from "react";
import { projectBase, type ProjectTasks, type Task } from "../../api";
import { afterRetry, markAnswered, usePermissions, wasAnswered } from "../../claudePerms";
import { decide, replied, useDecision } from "../../decision";
import { denials } from "../../taskCard";
import { taskBase } from "../../taskApi";
import { RefusalBox } from "./RefusalBox";

// A refused task's notice, on its card and its page. fallback is what there
// was before (an orch with no permissions route); chip is the card's mark
// while there is no notice to show.
export default function TaskRefusal({
  project,
  task,
  guard,
  onChanged,
  chip = null,
  fallback = null,
  compact,
}: {
  project: ProjectTasks;
  task: Task;
  guard: () => boolean;
  onChanged?: () => void;
  chip?: ReactNode;
  fallback?: ReactNode;
  compact?: boolean;
}) {
  const base = projectBase(project);
  // Read again when a task is refused anew or its status moves.
  const sig = project.tasks.flatMap((x) => (x.permission_denials ? [`${x.id}@${x.permission_denials.at}@${x.status}`] : [])).join(" ");
  const perms = usePermissions(base, sig);
  const url = taskBase(project, task.id);
  const decision = useDecision(url, task);
  if (!denials(task)) return null;
  if (perms === undefined) return chip;
  if (perms === null) return fallback;
  const notice = perms.tasks.find((n) => n.task_id === task.id);
  if (!notice) return chip;
  // Allowed since that refusal: the decision's line says it, and what happens.
  // Both times are the server's once recorded; the click just made is marked.
  const refusal = `${url}@${notice.at}`;
  if (decision?.kind === "allowed" && (wasAnswered(refusal) || Date.parse(decision.at) >= Date.parse(notice.at))) return null;
  return (
    <RefusalBox
      compact={compact}
      project={base}
      root={project.root}
      notice={notice}
      problem={perms.problem}
      groups={perms.groups}
      guard={guard}
      onQueued={(rules, reply) => {
        markAnswered(refusal);
        void decide(url, task, "allowed", rules.map((r) => r.rule).join("\n"), async () => {}).then(() => {
          replied(url, afterRetry(reply));
          onChanged?.();
        });
      }}
    />
  );
}
