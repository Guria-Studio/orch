import { lazy, Suspense, useEffect, useState, type ComponentProps, type ComponentType } from "react";
import type { ProjectTasks, Task } from "../api";
import { readStatus, type JudgeStatus } from "../judge";
import type { JudgeChip as Chip, JudgeSign as Sign } from "./JudgeChip";

// The judge's mark for a card (F32.2.T4). This much is on the main entry; the
// chip and its words load with the first concern.
const JudgeChip = lazy<ComponentType<ComponentProps<typeof Chip>>>(() => import("./JudgeChip").then((m) => ({ default: m.JudgeChip })).catch(() => ({ default: () => null })));

// One read per board as it was read, shared by its cards.
const reads = new WeakMap<ProjectTasks, Promise<JudgeStatus | null>>();
const statusOf = (project: ProjectTasks) => {
  let read = reads.get(project);
  if (!read) reads.set(project, (read = readStatus(project).catch(() => null)));
  return read;
};

const JudgeSign = lazy<ComponentType<ComponentProps<typeof Sign>>>(() => import("./JudgeChip").then((m) => ({ default: m.JudgeSign })).catch(() => ({ default: () => null })));

// The project's status once read; null while it is not, and when it cannot be.
function useStatus(project: ProjectTasks) {
  const [status, setStatus] = useState<JudgeStatus | null>(null);
  useEffect(() => {
    let live = true;
    void statusOf(project).then((s) => live && setStatus(s));
    return () => void (live = false);
  }, [project]);
  return status;
}

const concernOf = (status: JudgeStatus | null, id: string) => {
  const mark = status?.configured.on ? status.tasks[id] : undefined;
  return mark?.concern ? mark : undefined;
};

export function JudgeMark({ taskId, project, onOpen }: { taskId: string; project: ProjectTasks; onOpen: (id: string) => void }) {
  const mark = concernOf(useStatus(project), taskId);
  if (!mark) return null;
  return (
    <Suspense fallback={null}>
      <JudgeChip reasons={mark.reasons ?? []} onOpen={() => onOpen(taskId)} />
    </Suspense>
  );
}

/** For a folded column, whose cards are not there to carry their mark. */
export function JudgeColumnSign({ id, tasks, project }: { id: string; tasks: Task[]; project: ProjectTasks }) {
  const status = useStatus(project);
  const count = tasks.filter((x) => concernOf(status, x.id)).length;
  if (!count) return null;
  return (
    <Suspense fallback={null}>
      <JudgeSign id={id} count={count} />
    </Suspense>
  );
}
