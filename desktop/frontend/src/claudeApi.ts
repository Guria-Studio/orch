import { Files } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { postJSON } from "./taskApi";

// The engine's permissions contract, all of it: what GET
// /api/claude-permissions answers (internal/dashboard/claudepermroutes.go),
// the grant (the bound Files.AllowClaude, only ever from a person's click) and
// POST retry-allowed. Fields may be added; an orch without the route answers
// 404 and all of it stays hidden.

export type Risk = "recommended" | "decide" | "risky";
export type Rule = { rule: string; action: string; asked: number; examples?: string[]; blocked_by?: string; granted: boolean; group: string; risk: Risk };
export type Group = { id: string; title: string; detail: string; warning?: string; risk: Risk; checked: boolean; rules: Rule[] };
export type Notice = { task_id: string; title: string; status: string; backend: string; at: string; grantable: boolean; rules: Rule[]; calls: string[]; unfixable: string[] };
/** An allow rule found in the project's settings that nobody here approved; not used until approved. */
export type Unapproved = { rule: string; action: string; risk: Risk; group: string; source: "project" | "record"; approvable: boolean };
export type Problem = { code: string; reason: string };
export type Perms = { uses_claude: boolean; problem?: Problem; groups: Group[]; tasks: Notice[]; unapproved: Unapproved[]; settings_tracked: boolean };

const list = <T,>(x: unknown): T[] => (Array.isArray(x) ? (x as T[]) : []);

export function parsePermissions(raw: unknown): Perms | null {
  const d = raw as { version?: unknown; uses_claude?: unknown; problem?: Problem; groups?: unknown; tasks?: unknown; unapproved?: unknown; settings_tracked?: unknown } | null;
  if (!d || d.version !== 1) return null;
  return {
    uses_claude: d.uses_claude === true,
    ...(d.problem?.code ? { problem: d.problem } : {}),
    groups: list<Group>(d.groups).map((g) => ({ ...g, rules: list<Rule>(g.rules) })).filter((g) => g.rules.length),
    unapproved: list<Unapproved>(d.unapproved),
    settings_tracked: d.settings_tracked === true,
    tasks: list<Notice>(d.tasks).map((n) => ({ ...n, rules: list<Rule>(n.rules), calls: list<string>(n.calls), unfixable: list<string>(n.unfixable) })),
  };
}

/** The project's permissions, or null: an older orch, a failed read, or one slower than ms. */
export function readPermissions(base: string, ms = 8000): Promise<Perms | null> {
  const stop = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;
  const read = async () => {
    const res = await fetch(`${base}/api/claude-permissions`, { signal: stop.signal });
    return res.ok ? parsePermissions(await res.json()) : null;
  };
  const late = new Promise<null>((done) => {
    timer = setTimeout(() => (stop.abort(), done(null)), ms);
  });
  return Promise.race([read().catch(() => null), late]).finally(() => clearTimeout(timer));
}

/** Writes the rules that are not granted yet; nothing when all are. */
export async function grant(root: string, rules: readonly { rule: string; granted?: boolean }[]): Promise<void> {
  const missing = rules.filter((r) => !r.granted).map((r) => r.rule);
  if (missing.length) await Files.AllowClaude(root, missing);
}

// Bound with the engine's grants work; typed here until the bindings carry it.
type Remover = { RemoveClaudeRules(root: string, rules: string[]): Promise<string[] | null> };

/** Takes rules out of the project's settings. */
export const removeRules = (root: string, rules: string[]) => (Files as unknown as Remover).RemoveClaudeRules(root, rules);

export type RetryReply = { task_id: string; next: string; waiting_for?: string[]; message: string };

export const retryAllowed = (project: string, taskId: string, rules: readonly Rule[]) =>
  postJSON<RetryReply>(`${project}/api/task/${encodeURIComponent(taskId)}/retry-allowed`, { rules: rules.map((r) => r.rule), client: "desktop" });
