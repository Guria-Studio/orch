import { useCallback, useEffect, useState } from "react";
import { t } from "./i18n";

// The parts of the portfolio API (served in-process by the Go side) that the
// window reads. Field names are the dashboard's own.

export type Project = {
  project_id: string;
  project_name: string;
  root: string;
  available: boolean;
  reason?: string;
  in_progress: number;
  blocked: number;
  done: number;
};

export type TaskStatus = "backlog" | "todo" | "in-progress" | "done" | "blocked";

export type Task = {
  id: string;
  phase: number;
  title: string;
  description: string;
  model: string;
  status: TaskStatus;
  dependencies: string[];
  files: string[];
  last_updated: string;
  reason?: string;
  estimate_hours?: number;
  spec_ref?: string;
  on_critical_path?: boolean;
  comments?: TaskComment[];
  pr_url?: string;
  ci_status?: string;
  ci_attempts?: number;
  max_attempts?: number;
  merged_locally?: boolean;
  stalled?: boolean;
  question?: { text: string; options?: string[] };
};

// A task's comment as orch stores it: free-form, usually these keys.
export type TaskComment = { author?: string; body?: string; at?: string; kind?: string };

export type ProjectTasks = Project & { tasks: Task[] };

async function getJSON<T>(url: string): Promise<T | null> {
  try {
    const res = await fetch(url);
    return res.ok ? ((await res.json()) as T) : null;
  } catch {
    return null;
  }
}

// A folder that matched but is not an orch project (or would not open).
export type Unavailable = { root: string; reason: string };

// A workspace is any folder the person added; `project` is its orch side
// (tasks, dashboard) when the folder is an orch project.
export type Workspace = { root: string; name: string; project: ProjectTasks | null; reason?: string };

// A plain folder orch can be set up in (not a project that failed to open).
export const canInitOrch = (w: Workspace) => !w.project && (w.reason ?? "").startsWith("no tasks.json");

export function toWorkspaces(projects: ProjectTasks[], unavailable: Unavailable[]): Workspace[] {
  const base = (root: string) => root.split("/").filter(Boolean).pop() ?? root;
  return [
    ...projects.map((p) => ({ root: p.root, name: p.project_name || p.project_id || base(p.root), project: p.available ? p : null, reason: p.available ? undefined : p.reason })),
    ...unavailable.map((u) => ({ root: u.root, name: base(u.root), project: null, reason: u.reason })),
  ].sort((a, b) => a.name.localeCompare(b.name));
}

type Loaded = { projects: ProjectTasks[]; unavailable: Unavailable[] };

async function loadAll(): Promise<Loaded> {
  const portfolio = await getJSON<{ projects: Project[]; unavailable: Unavailable[] | null }>("/api/portfolio");
  const projects = await Promise.all(
    (portfolio?.projects ?? []).map(async (p) => {
      if (!p.available) return { ...p, tasks: [] };
      const body = await getJSON<{ tasks: Task[] }>(`/p/${encodeURIComponent(p.project_id)}/api/tasks`);
      return { ...p, tasks: body?.tasks ?? [] };
    }),
  );
  return { projects, unavailable: portfolio?.unavailable ?? [] };
}

// ponytail: polls every 10 s; F3 moves to /api/events/stream (SSE).
export function useProjects() {
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const refresh = useCallback(async () => setLoaded(await loadAll()), []);
  useEffect(() => {
    void refresh();
    const t = setInterval(refresh, 10_000);
    return () => clearInterval(t);
  }, [refresh]);
  return { projects: loaded?.projects ?? null, unavailable: loaded?.unavailable ?? [], refresh };
}

// "3m", "2h", "5d" since an ISO time, compact for narrow columns, in the
// window's language ("3min" in es and pt); "" when unknown.
export function ago(iso: string, now: number = Date.now()): string {
  const then = Date.parse(iso);
  if (Number.isNaN(then)) return "";
  const s = Math.max(0, (now - then) / 1000);
  if (s < 60) return t("tasks.ago.now");
  if (s < 3600) return t("tasks.ago.minutes", { n: Math.floor(s / 60) });
  if (s < 86400) return t("tasks.ago.hours", { n: Math.floor(s / 3600) });
  return t("tasks.ago.days", { n: Math.floor(s / 86400) });
}
