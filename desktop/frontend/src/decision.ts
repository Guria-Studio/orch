import { useCallback, useSyncExternalStore } from "react";
import type { ProjectRun, Task, TaskComment, TaskStatus } from "./api";
import { fmt, type MessageKey } from "./i18n";

// What a person decided about a task, for its card, row and page: read off the
// task's comments (orch's `decision` and `via`, or, from an older orch, the
// operator's own words), and held here from the click until the server says
// the same. It lasts until the task's next outcome.

export type DecisionKind =
  | "unblocked" | "todo" | "blocked" | "backlog" | "done" | "sent_back" | "answered"
  | "approved" | "approved_tests" | "held" | "stopped" | "allowed" | "merge_queued";

// mine is this app's click; agent is an agent over MCP, never a person.
export type Decision = { kind: DecisionKind; note: string; at: string; via: string; mine: boolean; agent: boolean };
// status is the task's, or where the decision just taken leaves it.
// next is what the server said happens, when it did.
export type Shown = Decision & { status: TaskStatus; next?: Next };

const KINDS = new Set<string>(["unblocked", "todo", "blocked", "backlog", "done", "sent_back", "answered", "approved", "approved_tests", "held", "stopped", "allowed", "merge_queued"]);
// What an agent can decide over MCP.
const AGENTS = new Set<DecisionKind>(["unblocked", "todo", "held", "stopped"]);
// What a run's own note of a stop may follow.
const STOPS = new Set<DecisionKind>(["held", "stopped", "sent_back", "blocked"]);

const rules = (body: string) => body.split("\n").map((r) => r.replace(/^Bash\((.+?)(:\*)?\)$/, "$1")).join(", ");

// The words of an orch that records no `decision`.
function older(c: TaskComment, status: TaskStatus): DecisionKind | null {
  const body = c.body ?? "";
  if (c.author === "orch-reset") return "todo";
  if (c.author !== "operator") return null;
  if (c.kind === "e2e_approval") return "approved_tests";
  if (c.kind === "review_comments") return "sent_back";
  if (c.kind) return null;
  if (body === "answered by the operator") return "answered";
  if (body === "sent back by the operator") return "sent_back";
  if (body === "accepted" || body.startsWith("PR merged:")) return "approved";
  if (body === "held by the operator") return "held";
  if (body === "stopped by the operator") return "stopped";
  if (body === "todo") return "unblocked";
  if (body === "blocked" || body === "backlog") return body;
  if (body === "manual set via orch task set") return status === "todo" ? "todo" : null;
  // A move with a note: on a blocked task those words are why it is blocked.
  return status === "todo" || status === "in-progress" ? "unblocked" : null;
}

// What the person wrote, with the decision or in the note or answer before it.
function noteOf(kind: DecisionKind, comments: TaskComment[], i: number): string {
  const c = comments[i];
  const body = c.body ?? "";
  if (kind === "merge_queued") return "";
  if (c.kind === "operator_decision") return body === kind ? "" : body;
  if (kind === "allowed") return rules(body);
  const before = comments[i - 1];
  if (kind === "answered") return before?.kind === "operator_answer" ? (before.body?.split("the operator answered: ").slice(1).join("the operator answered: ") ?? "") : "";
  if (c.kind === "review_comments") return body.replace(/^Review comments:\n/, "");
  if (kind === "sent_back") {
    // A running task's stop writes a note of its own after the person's.
    for (let j = i - 1; comments[j]?.kind === "operator_note"; j--) if (comments[j].body !== "sent back by the operator") return comments[j].body ?? "";
    return "";
  }
  const fixed = ["todo", "blocked", "backlog", "done", "accepted", "held by the operator", "stopped by the operator", "E2E test change approved", "reset", "manual set via orch task set"];
  return fixed.includes(body) || body.startsWith("PR merged:") ? "" : body;
}

// Notes and the run starting the task are no outcome of it.
// So is the move that follows allowing rules: that decision is already recorded.
const passing = (c: TaskComment) =>
  c.kind === "operator_note" || c.kind === "operator_answer" || c.kind === "review_pushed" || (c.author === "orch" && !!c.body?.startsWith("dispatched to ")) ||
  (!c.decision && c.body === "queued again with the permissions allowed");
// The run's own words for a stop it was asked to make.
const runStopped = (c: TaskComment) => c.author === "orch" && (c.body === "held by the operator" || !!c.body?.startsWith("stopped by the operator"));

// The latest thing that happened to the task, if a decision is it.
export function recordedDecision(task: Task): Decision | null {
  const comments = task.comments ?? [];
  let stopped = false;
  for (let i = comments.length - 1; i >= 0; i--) {
    const c = comments[i];
    if (passing(c)) continue;
    if (runStopped(c)) {
      stopped = true;
      continue;
    }
    const kind = c.decision ? (KINDS.has(c.decision) ? (c.decision as DecisionKind) : null) : older(c, task.status);
    const agent = c.via === "mcp";
    if (!kind || (stopped && !STOPS.has(kind)) || (agent && !AGENTS.has(kind))) return null;
    return { kind, note: noteOf(kind, comments, i).trim(), at: c.at ?? "", via: c.via ?? "", mine: c.via === "desktop", agent };
  }
  return null;
}

// Where each decision leaves the task. Allowing rules leaves it where it was,
// and so does an approve, which may only queue a merge.
const LEAVES: Partial<Record<DecisionKind, TaskStatus>> = {
  unblocked: "todo", todo: "todo", blocked: "blocked", held: "blocked", backlog: "backlog",
  done: "done", sent_back: "todo", answered: "todo", approved_tests: "todo", stopped: "todo",
};

// The clicks of this session not yet served, by the task's endpoint (with what
// the server said of one that allowed rules); and, for an orch that does not say
// who asked, the served comment each one became.
type Pending = Decision & { seen: number; status?: TaskStatus; next?: Next };
const pending = new Map<string, Pending>();
const claimed = new Map<string, string>();
const listeners = new Set<() => void>();
const changed = () => listeners.forEach((l) => l());
const subscribe = (l: () => void) => (listeners.add(l), () => void listeners.delete(l));

export const clearDecisions = () => (pending.clear(), claimed.clear(), changed());

// Shows the decision at once, and takes it back if the call fails. settle
// says what the server's reply made of it.
export async function decide<T>(url: string, task: Task, kind: DecisionKind, note: string, run: () => Promise<T>, settle?: (reply: T) => DecisionKind): Promise<T> {
  const before = pending.get(url);
  const mine: Pending = {
    kind, note: kind === "allowed" ? rules(note) : note.trim(), at: new Date().toISOString(),
    via: "desktop", mine: true, agent: false, seen: task.comments?.length ?? 0,
  };
  const put = (p: Pending | undefined) => {
    if (p) pending.set(url, p);
    else pending.delete(url);
    changed();
  };
  put(mine);
  try {
    const reply = await run();
    const made = settle?.(reply) ?? kind;
    if (made !== kind && pending.get(url) === mine) put({ ...mine, kind: made });
    return reply;
  } catch (err) {
    if (pending.get(url) === mine) put(before);
    throw err;
  }
}

/** What the server answered about the click just taken. */
export function replied(url: string, after: { status: TaskStatus; next: Next }) {
  const p = pending.get(url);
  if (!p) return;
  pending.set(url, { ...p, ...after });
  changed();
}

// The click until the trail has something after it, then the trail alone.
function merge(task: Task, url: string | undefined): Shown | null {
  let p = url ? pending.get(url) : undefined;
  if (url && p) {
    if (!task.comments?.slice(p.seen).some((c) => !passing(c))) return { ...p, status: p.status ?? LEAVES[p.kind] ?? task.status };
    pending.delete(url);
    const d = recordedDecision(task);
    if (d && d.kind === p.kind && !d.via) claimed.set(url, d.at);
    p = undefined;
  }
  const d = recordedDecision(task);
  // A done task shows its normal text, unless its merge has yet to happen.
  if (!d || (task.status === "done" && d.kind !== "merge_queued")) return null;
  const claim = !d.via && !!d.at && !!url && claimed.get(url) === d.at;
  return { ...d, mine: d.mine || claim, status: task.status };
}

export const shownDecision = (task: Task, url?: string): Shown | null => merge(task, url);

export function useDecision(url: string, task: Task): Shown | null {
  useSyncExternalStore(subscribe, useCallback(() => pending.get(url), [url]));
  return merge(task, url);
}

// msg, when set, is said instead of the key's own words.
export type Next = { key: "queued" | "relaunch" | "waiting" | "running" | "next_attempt" | "still_blocked" | "backlog" | "merge_queued"; msg?: MessageKey; ids?: string };

// What happens now, so nobody has to guess whether the decision started anything.
export function nextStep(task: Task, d: Pick<Shown, "kind" | "status">, tasks: Task[], run: Pick<ProjectRun, "status"> | null | undefined): Next | null {
  if (d.kind === "merge_queued") return { key: "merge_queued" };
  // An approve on its way may merge or only queue: nothing to promise yet.
  if (d.kind === "approved" || d.status === "done") return null;
  if (d.status === "blocked") return { key: "still_blocked" };
  if (d.status === "backlog") return { key: "backlog" };
  if (d.status === "in-progress") return { key: d.kind === "allowed" ? "next_attempt" : "running" };
  const waits = task.dependencies.filter((id) => tasks.some((x) => x.id === id && x.status !== "done"));
  if (waits.length) return { key: "waiting", ids: waits.join(", ") };
  // An orch that does not say whether it is running is not told to relaunch.
  return { key: run === undefined || run?.status === "live" ? "queued" : "relaunch" };
}

// The time, and the date too when it was not today.
const clock = (at: string) => {
  const d = new Date(at);
  if (Number.isNaN(d.getTime())) return "";
  if (d.toDateString() !== new Date().toDateString()) return fmt.dateTime(d);
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
};

type Translate = (key: MessageKey, params?: Record<string, string>) => string;

// "You answered: allow one test file · 22:51", its whole text and what follows.
export function decisionText(t: Translate, d: Shown, next: Next | null): { line: string; full: string; next: string } {
  const what = t(`tasks.decision.${d.agent ? "agent" : d.mine ? "you" : "other"}.${d.kind}` as MessageKey);
  const at = clock(d.at);
  const say = (note: string) => [note ? `${what}: ${note}` : what, at].filter(Boolean).join(" · ");
  return {
    line: say(d.note.split("\n").find((l) => l.trim() !== "")?.trim() ?? ""),
    full: say(d.note),
    next: next ? t(next.msg ?? (`tasks.decision.next.${next.key}` as MessageKey), next.ids ? { ids: next.ids } : undefined) : "",
  };
}
