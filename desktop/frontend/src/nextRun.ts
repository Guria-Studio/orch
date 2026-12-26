import type { Task } from "./api";
import { isSmall } from "./taskSize";

// What is worth a look before *Start run* (shell/RunPanel.tsx): `orch run`
// starts from the todo tasks. null when none of them is small or has advice, so
// a project with neither shows nothing.
export type NextRun = { todo: number; small: number; review: Task[] };

export function nextRun(tasks: readonly Task[]): NextRun | null {
  const todo = tasks.filter((x) => x.status === "todo");
  const small = todo.filter(isSmall).length;
  const review = todo.filter((x) => (x.advice?.length ?? 0) > 0);
  return small || review.length ? { todo: todo.length, small, review } : null;
}
