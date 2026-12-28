import { useCallback, useEffect, useRef, useState } from "react";
import { Projects } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { hostOf, parseRoot, remoteRoots, type RemoteFolder } from "./hosts";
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
  // The server the project lives on; absent for a local one.
  server?: string;
  // Both absent from a server older than them, or when it could not read them;
  // run is null for a project that never ran.
  needs_attention?: NeedsAttention;
  run?: ProjectRun | null;
};

// Why something needs a person (internal/project/attention.go).
export type AttentionReason = "run_died" | "question" | "server_down" | "blocked" | "stalled" | "looping" | "ci_failing" | "budget_wait";
// task_id and title are "" for the run's own item; since and detail may be "".
export type NeedsAttentionItem = { task_id: string; title: string; reason: AttentionReason; since: string; detail: string };
// The server's list, the most urgent first and capped; total counts them all.
export type NeedsAttention = { items: NeedsAttentionItem[]; total: number };
// A project's latest run: status is live or ended, the end_* say how it ended.
export type ProjectRun = { run_id: string; started_at: string; updated_at: string; mode: string; status: string; end_reason?: string; ended_at?: string; end_detail?: string };

// What projectBase needs of a project: its id and, when remote, its server.
export type ProjectRef = { project_id: string; server?: string };

// Where a project's dashboard lives: /p/<id> here, /r/<sid>/p/<id> on a
// server (desktop/bridge.go turns the latter into orch.http calls).
export const projectBase = (p: ProjectRef): string => `${p.server ? `/r/${encodeURIComponent(p.server)}` : ""}/p/${encodeURIComponent(p.project_id)}`;

export type TaskStatus = "backlog" | "todo" | "in-progress" | "done" | "blocked";

// The route that has a task now, when it is not the one in tasks.json
// (dashboard API, "handover"). Absent from an older orch.
export type Handover = { from: string; to: string; cause: string; at: string; after_s: number };

export type Task = {
  id: string;
  phase: number;
  title: string;
  description: string;
  model: string;
  handover?: Handover | null;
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
  looping?: boolean; // its agent keeps making the same call
  question?: { text: string; options?: string[] };
  // The tool calls the CLI refused the latest attempt without asking (an
  // orch older than the field never sends it).
  permission_denials?: { backend: string; calls: string[]; at: string };
  // "small" when the task's route takes small tasks only, and what is worth a
  // look before running it (an orch older than the fields never sends them).
  task_size?: "small";
  advice?: { kind: string; value: number; limit: number }[];
};

// A task's comment as orch stores it: free-form, usually these keys.
// decision and via are what a person decided with it and who asked (decision.ts).
export type TaskComment = { author?: string; body?: string; at?: string; kind?: string; decision?: string; via?: string };

// readAt is when the tasks shown were read. staleSince is there only when they
// are not this load's: the read failed, or the bridge answered from its cache.
// It is when they were read (or the server went), "" when they never were.
export type ProjectTasks = Project & { tasks: Task[]; readAt?: string; staleSince?: string };

// onOffline is called with since when an answer is the copy the bridge kept of
// a server that is not connected (desktop/bridge.go).
async function getJSON<T>(url: string, signal?: AbortSignal, onOffline?: (since: string) => void): Promise<T | null> {
  try {
    const res = await fetch(url, { signal });
    const since = res.headers?.get("X-Orch-Offline");
    if (res.ok && since) onOffline?.(since);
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

// folders are the server folders this Mac added (Servers.Folders): each is a
// workspace too, as the server's portfolio describes it, else a plain folder
// with no orch side yet (its server not connected, or not read so far).
export function toWorkspaces(projects: ProjectTasks[], unavailable: Unavailable[], folders: readonly RemoteFolder[] = []): Workspace[] {
  const base = (root: string) => root.split("/").filter(Boolean).pop() ?? root;
  const listed: Workspace[] = [
    ...projects.map((p) => ({ root: p.root, name: p.project_name || p.project_id || base(p.root), project: p.available ? p : null, reason: p.available ? undefined : p.reason })),
    ...unavailable.map((u) => ({ root: u.root, name: base(u.root), project: null, reason: u.reason })),
  ];
  const seen = new Set(listed.map((w) => w.root));
  for (const root of remoteRoots(folders)) {
    if (!seen.has(root)) listed.push({ root, name: base(parseRoot(root).path) || root, project: null });
    seen.add(root);
  }
  return listed.sort((a, b) => a.name.localeCompare(b.name));
}

/** The servers whose portfolio the window reads: each holding a folder this Mac added, once, in order. */
export function folderServers(folders: readonly RemoteFolder[]): string[] {
  return [...new Set(folders.map((f) => f.server))];
}

/**
 * What the window shows of a load: local rows as they came, a server's only
 * for the folders this Mac added there. A server's portfolio covers every
 * client's folders on it, and the router refuses a root this Mac did not add.
 */
export function forFolders(loaded: Loaded, folders: readonly RemoteFolder[]): Loaded {
  const mine = new Set(remoteRoots(folders));
  const keep = (root: string) => hostOf(root) === "local" || mine.has(root);
  return { projects: loaded.projects.filter((p) => keep(p.root)), unavailable: loaded.unavailable.filter((u) => keep(u.root)) };
}

// read: this Mac's folders are those listed: none, when none is saved or none
// of those saved opened. Not so when its portfolio could not be read.
export type Loaded = { projects: ProjectTasks[]; unavailable: Unavailable[]; read?: boolean };

export type LoadDeps = {
  get: <T>(url: string, signal?: AbortSignal, onOffline?: (since: string) => void) => Promise<T | null>;
  // The signal that ends one server's load: once aborted, the server is skipped.
  deadline: (serverId: string) => AbortSignal;
  // The saved folders (desktop.json) and why they did not open, asked when the
  // portfolio serves nothing.
  saved?: () => PromiseLike<{ paths: readonly string[] | null; error?: string } | null>;
};

const SERVER_DEADLINE_MS = 8_000;
const defaultDeps: LoadDeps = { get: getJSON, deadline: () => AbortSignal.timeout(SERVER_DEADLINE_MS), saved: () => Projects.Status() };

// Rejects when the signal aborts, so a server that ignores it still lets go.
const aborted = (signal: AbortSignal) =>
  new Promise<never>((_, reject) => {
    if (signal.aborted) return reject(new Error("deadline"));
    signal.addEventListener("abort", () => reject(new Error("deadline")), { once: true });
  });

// The counts every part of the window shows are those of the tasks the cards
// are drawn from, never the portfolio's own, which is read apart from them.
function counted(p: ProjectTasks): ProjectTasks {
  const count = (status: TaskStatus) => p.tasks.filter((x) => x.status === status).length;
  return p.available ? { ...p, in_progress: count("in-progress"), blocked: count("blocked"), done: count("done") } : p;
}

// The same rows, for a source that could not be read.
const lastKnown = (p: ProjectTasks): ProjectTasks => ({ ...p, staleSince: p.staleSince ?? p.readAt ?? "" });

// Of a server, only the tasks of wanted's folders are read (all without it):
// the others are not shown, and every read counts against its deadline.
async function loadProjects(server: string | undefined, deps: LoadDeps, signal?: AbortSignal, prev?: Loaded, wanted?: ReadonlySet<string>): Promise<Loaded> {
  const prefix = server ? `/r/${encodeURIComponent(server)}` : "";
  let listedOffline: string | undefined;
  const portfolio = await deps.get<{ projects: Project[]; unavailable: Unavailable[] | null }>(`${prefix}/api/portfolio`, signal, (since) => (listedOffline = since));
  if (server && !portfolio) throw new Error("portfolio unavailable");
  const projects = await Promise.all(
    (portfolio?.projects ?? []).map(async (row): Promise<ProjectTasks> => {
      const p = server ? { ...row, server } : row;
      if (!p.available || (server && wanted && !wanted.has(p.root))) return { ...p, tasks: [] };
      let offline = listedOffline;
      const body = await deps.get<{ tasks: Task[] }>(`${projectBase(p)}/api/tasks`, signal, (since) => (offline = since));
      if (body) return counted({ ...p, tasks: body.tasks ?? [], readAt: offline ?? new Date().toISOString(), staleSince: offline });
      const old = prev?.projects.find((x) => projectBase(x) === projectBase(p));
      return counted({ ...p, tasks: old?.tasks ?? [], readAt: old?.readAt, staleSince: old?.readAt ?? "" });
    }),
  );
  const saved = portfolio || server ? null : await deps.saved?.().then(undefined, () => null);
  const read = !!portfolio || (!!saved && (!saved.paths?.length || !!saved.error));
  return { projects, unavailable: portfolio?.unavailable ?? [], read };
}

// The local portfolio merged with each connected server's. A server that
// rejects or passes its deadline never holds the rest (FR-32, NFR-14); it
// keeps the rows prev had of it, as this Mac does when its own portfolio
// cannot be read. A server's unavailable rows (its folders that are not orch
// projects, their roots qualified by the bridge) are kept beside the local
// ones; forFolders keeps only this Mac's.
export async function loadAll(serverIds: string[] = [], deps: LoadDeps = defaultDeps, prev?: Loaded, roots?: readonly string[]): Promise<Loaded> {
  const wanted = roots && new Set(roots);
  const [local, ...remotes] = await Promise.allSettled([
    loadProjects(undefined, deps, undefined, prev),
    ...serverIds.map((sid) => {
      const signal = deps.deadline(sid);
      return Promise.race([loadProjects(sid, deps, signal, prev, wanted), aborted(signal)]);
    }),
  ]);
  const had = (host: string): Loaded => ({
    projects: (prev?.projects ?? []).filter((p) => hostOf(p.root) === host).map(lastKnown),
    unavailable: (prev?.unavailable ?? []).filter((u) => hostOf(u.root) === host),
  });
  const base: Loaded = local.status === "fulfilled" && local.value.read ? local.value : { ...had("local"), read: false };
  const remote = remotes.map((r, i) => (r.status === "fulfilled" ? r.value : had(serverIds[i])));
  return {
    projects: [...base.projects, ...remote.flatMap((r) => r.projects)],
    unavailable: [...base.unavailable, ...remote.flatMap((r) => r.unavailable)],
    read: base.read,
  };
}

const POLL_MS = 10_000;
// A window that comes back fires both focus and visibilitychange.
const WAKE_GAP_MS = 2_000;

// ponytail: polls every 10 s; F3 moves to /api/events/stream (SSE).
// Nothing is polled while the window is hidden; it is read as it comes back.
export function useProjects(serverIds: string[] = [], roots?: readonly string[]) {
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const key = serverIds.join("\n");
  const folders = roots?.join("\n");
  // Loads overlap (a poll, a folder just added): one answered after a later one
  // is dropped, or it would take the new folder away until the next poll.
  const asked = useRef(0);
  const shown = useRef(0);
  const last = useRef<Loaded | undefined>(undefined); // what a failed read keeps
  const askedAt = useRef(0);
  const refresh = useCallback(async () => {
    const mine = ++asked.current;
    askedAt.current = Date.now();
    const next = await loadAll(key ? key.split("\n") : [], defaultDeps, last.current, folders === undefined ? undefined : folders.split("\n"));
    if (mine < shown.current) return;
    shown.current = mine;
    last.current = next;
    setLoaded(next);
  }, [key, folders]);
  useEffect(() => {
    void refresh();
    const hidden = () => document.visibilityState === "hidden";
    const wake = () => {
      if (!hidden() && Date.now() - askedAt.current >= WAKE_GAP_MS) void refresh();
    };
    const t = setInterval(() => hidden() || void refresh(), POLL_MS);
    window.addEventListener("focus", wake);
    document.addEventListener("visibilitychange", wake);
    return () => {
      clearInterval(t);
      window.removeEventListener("focus", wake);
      document.removeEventListener("visibilitychange", wake);
    };
  }, [refresh]);
  return { projects: loaded?.projects ?? null, unavailable: loaded?.unavailable ?? [], read: !!loaded?.read, refresh };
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
