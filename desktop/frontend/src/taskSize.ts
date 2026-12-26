import type { Task } from "./api";
import { fmt, t } from "./i18n";

// A task's size and what is worth a look before running it, as /api/tasks says
// them (internal/dashboard/view.go). Pure: the tasks view and the task page
// only draw it.

export const isSmall = (task: Task): boolean => task.task_size === "small";

// The task's advice as sentences in the app's language. A kind this window does
// not know shows as the kind itself, so a newer orch on a server is not silent.
export function adviceLines(task: Task): string[] {
  return (task.advice ?? []).map(({ kind, value, limit }) => {
    switch (kind) {
      case "size.files":
        return t("tasks.advice.files", { value, limit });
      case "size.estimate":
        return t("tasks.advice.estimate", { value: fmt.unit(value, "hour"), limit: fmt.unit(limit, "hour") });
      case "estimate.missing":
        return t("tasks.advice.missing");
      default:
        return kind;
    }
  });
}
