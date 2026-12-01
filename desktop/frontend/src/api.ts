import { useCallback, useEffect, useState } from "react";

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
  pr_url?: string;
  stalled?: boolean;
};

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

// "3m", "2h", "5d" since an ISO time; "" when unknown.
export function ago(iso: string): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "";
  const s = Math.max(0, (Date.now() - t) / 1000);
  if (s < 60) return "now";
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  return `${Math.floor(s / 86400)}d`;
}
