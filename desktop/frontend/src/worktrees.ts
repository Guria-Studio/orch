import type { Workspace } from "./api";
import { causeOf } from "./coded";
import type { TaskWorktree } from "../bindings/github.com/Guria-Studio/orch/desktop/models";

// Task worktrees in the shell: which folders are one, and what they are called.
// Pure: no React, no bindings calls (the shell asks Files.Worktrees).

/** The task worktrees opened this session, by their root. Never saved (FR-5). */
export type Opened = Map<string, { projectRoot: string; taskId: string }>;

const base = (root: string) => root.split("/").filter(Boolean).pop() ?? root;

/** A folder inside <P>.worktrees (or the legacy <P>/.worktrees), not that folder itself. */
export function isTaskWorktreeRoot(root: string): boolean {
  const parts = root.split("/").filter(Boolean);
  return parts.length >= 2 && parts[parts.length - 2].endsWith(".worktrees");
}

/** A new map with the worktree added; the one given is left as it was. */
export function openedWith(opened: Opened, projectRoot: string, wt: Pick<TaskWorktree, "root" | "taskId">): Opened {
  return new Map(opened).set(wt.root, { projectRoot, taskId: wt.taskId });
}

/** "<project> · <task id>" for an opened worktree, else the folder's name. */
export function worktreeLabel(root: string, opened: Opened, workspaces: Workspace[]): string {
  const o = opened.get(root);
  if (o) return `${workspaces.find((w) => w.root === o.projectRoot)?.name ?? base(o.projectRoot)} · ${o.taskId}`;
  return workspaces.find((w) => w.root === root)?.name ?? base(root);
}

/** True when a binding error says the worktree's folder no longer exists (FR-6). */
export function isGone(err: unknown): boolean {
  return causeOf(err)?.code === "files.worktree_gone";
}

type GoneListener = (root: string) => void;
const goneListeners = new Set<GoneListener>();

/** Tells the shell a worktree's folder is gone, so its list can refresh. */
export function reportGone(root: string): void {
  for (const fn of [...goneListeners]) fn(root);
}

/** Subscribes to reportGone; returns the unsubscribe. */
export function onGone(fn: GoneListener): () => void {
  goneListeners.add(fn);
  return () => void goneListeners.delete(fn);
}

/** The worktree of a task in Files.Worktrees' list, if it has one. */
export function taskWorktree(taskId: string, list: readonly TaskWorktree[] | null | undefined): TaskWorktree | undefined {
  return list?.find((w) => w.taskId === taskId);
}
