import { Files, Personal } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { postJSON } from "./taskApi";

// The engine's permissions contract, all of it: what GET
// /api/claude-permissions answers (internal/dashboard/claudepermroutes.go),
// the grant (the bound Files.AllowClaude, only ever from a person's click) and
// POST retry-allowed. Fields may be added; an orch without the route answers
// 404 and all of it stays hidden.

export type Risk = "recommended" | "decide" | "risky";
// id names an item to the bound calls, and is sent back unchanged.
export type Rule = { id: string; rule: string; action: string; asked: number; examples?: string[]; blocked_by?: string; granted: boolean; group: string; risk: Risk; note?: string; at?: string;
  /** Whether a refused command behind it reaches secrets ("named", "unknown", ""); absent from an older orch. */
  secrets?: string };
export type Group = { id: string; title: string; detail: string; warning?: string; risk: Risk; checked: boolean; rules: Rule[] };
export type Notice = { task_id: string; title: string; status: string; backend: string; at: string; grantable: boolean; rules: Rule[]; calls: string[]; unfixable: string[] };
/** A rule, or a setting (key, and value as compact JSON), of the project's own files. */
export type Item = { id: string; kind: "rule" | "setting"; rule?: string; key?: string; value?: string; action: string; risk: Risk; group: string };
/** One nobody here approved; not used until approved. unblockable: leaving it does not forbid it. */
export type Unapproved = Item & { source: string; approvable: boolean; reason?: string; unblockable?: boolean; at?: string; secrets?: string; note?: string; example?: string };
export type Approved = Item & { at: string; via: string };
// orch's own rules pass by themselves: the engine lists them among the
// approved, with no date, so that they can be taken back.
export const isOwn = (r: { via: string }) => r.via === "orch";
// The engine does not say which taken-back rule was orch's own: it is one of
// these (internal/grants OwnRules), back among what was taken back.
const OWN_RULES = new Set(["mcp__orch", "Bash(scripts/task-finish.sh:*)", "Bash(scripts/task-block.sh:*)"]);
export const lostOwn = (p: Perms): Rule[] => p.groups.flatMap((g) => g.rules).filter((r) => r.group === "revoked" && !r.granted && OWN_RULES.has(r.rule));
export type Problem = { code: string; reason: string };
/** An agent orch runs over ACP, as internal/acpgate says it; pin is what an approval is of. */
export type AcpAgent = { agent: string; command: string; approved: boolean; required: boolean; blocked_tasks: string[]; sentence: string; pin: string; approve_command: string; left?: boolean; may_run_project_files?: boolean; problem?: string; problem_code?: string; problem_params?: Record<string, string> };
/** Taken back, and no deny of orch's holds it; absent on an older server. */
export type Undenied = { id: string; rule: string; note: string };
export type Perms = { undenied: Undenied[]; acp: AcpAgent[]; uses_claude: boolean; problem?: Problem; groups: Group[]; tasks: Notice[]; unapproved: Unapproved[]; approved: Approved[]; settings_tracked: boolean };

const list = <T,>(x: unknown): T[] => (Array.isArray(x) ? (x as T[]) : []);
// An orch that names no ids takes the rule's own text.
// A text that starts as a setting's or a marked id cannot stand for one.
const asId = (rule = "") => (/^(setting|rule):/.test(rule) ? "" : rule);
const named = <T extends { id?: string; rule?: string }>(x: unknown): (T & { id: string })[] => list<T>(x).map((r) => ({ ...r, id: r.id || asId(r.rule) }));

export function parsePermissions(raw: unknown): Perms | null {
  const d = raw as { version?: unknown; uses_claude?: unknown; problem?: Problem; groups?: unknown; tasks?: unknown; unapproved?: unknown; approved?: unknown; settings_tracked?: unknown } | null;
  if (!d || d.version !== 1) return null;
  return {
    uses_claude: d.uses_claude === true,
    undenied: list<Undenied>((d as { undenied?: unknown }).undenied),
    acp: list<AcpAgent>((d as { acp?: unknown }).acp).map((a) => ({ ...a, blocked_tasks: list<string>(a.blocked_tasks) })),
    ...(d.problem?.code ? { problem: d.problem } : {}),
    groups: list<Group>(d.groups).map((g) => ({ ...g, rules: named<Rule>(g.rules) })).filter((g) => g.rules.length),
    unapproved: named<Unapproved>(d.unapproved).map((r) => ({ ...r, kind: r.kind ?? "rule" })),
    approved: named<Approved>(d.approved),
    settings_tracked: d.settings_tracked === true,
    tasks: list<Notice>(d.tasks).map((n) => ({ ...n, rules: named<Rule>(n.rules), calls: list<string>(n.calls), unfixable: list<string>(n.unfixable) })),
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

/** Approves the items that are not granted yet; nothing when all are. */
export async function grant(root: string, items: readonly { id: string; granted?: boolean }[]): Promise<void> {
  const missing = items.filter((r) => !r.granted).map((r) => r.id);
  if (missing.length) await Files.AllowClaude(root, missing);
}

/** Refuses an item, or revokes an approved one. */
export const removeRules = (root: string, ids: string[]) => Files.RemoveClaudeRules(root, ids);

const LEAVE_MS = 5000;

// A record that is not made in time is a failure.
async function inTime(record: PromiseLike<unknown>): Promise<void> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<never>((_, fail) => {
    timer = setTimeout(() => fail(new Error("timed out")), LEAVE_MS);
  });
  try {
    await Promise.race([record, late]);
  } finally {
    clearTimeout(timer);
  }
}

/** Records what the person saw and left out, which forbids it to the agents. */
export async function leave(root: string, ids: string[]): Promise<void> {
  if (ids.length) await inTime(Files.LeaveClaudeRules(root, ids));
}

/** Records the agents the person did not allow, whose tasks then wait; this Mac's folders only. */
export async function leaveAcp(root: string, agents: string[]): Promise<void> {
  if (agents.length) await inTime(Personal.LeaveACP(root, agents));
}

/** Approves the agent as shown; false when it is no longer that, and nothing was written. */
export const approveAcp = async (root: string, a: AcpAgent) => !(await Personal.ApproveACP(root, a.agent, a.pin))?.changed;
export const revokeAcp = (root: string, a: AcpAgent) => Personal.RevokeACP(root, a.agent);

export type RetryReply = { task_id: string; next: string; waiting_for?: string[]; message: string };

export const retryAllowed = (project: string, taskId: string, rules: readonly Rule[]) =>
  postJSON<RetryReply>(`${project}/api/task/${encodeURIComponent(taskId)}/retry-allowed`, { rules: rules.map((r) => r.rule), client: "desktop" });
