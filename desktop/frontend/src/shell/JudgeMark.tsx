import { lazy, Suspense, useEffect, useState, type ComponentProps, type ComponentType } from "react";
import type { ProjectTasks } from "../api";
import { readStatus, type JudgeStatus } from "../judge";
import type { JudgeChip as Chip } from "./JudgeChip";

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

export function JudgeMark({ taskId, project, onOpen }: { taskId: string; project: ProjectTasks; onOpen: (id: string) => void }) {
  const [status, setStatus] = useState<JudgeStatus | null>(null);
  useEffect(() => {
    let live = true;
    void statusOf(project).then((s) => live && setStatus(s));
    return () => void (live = false);
  }, [project]);
  const mark = status?.configured?.on ? status.tasks?.[taskId] : undefined;
  if (!mark?.concern) return null;
  return (
    <Suspense fallback={null}>
      <JudgeChip reasons={mark.reasons ?? []} onOpen={() => onOpen(taskId)} />
    </Suspense>
  );
}
