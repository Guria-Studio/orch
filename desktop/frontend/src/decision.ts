import { useCallback, useSyncExternalStore } from "react";
import type { ProjectRun, Task, TaskComment, TaskStatus } from "./api";
import type { MessageKey } from "./i18n";

// What a person decided about a task, for its card, row and page: read off the
// task's comments (orch's `decision` and `via`, or, from an older orch, the
// operator's own words), and held here from the click until the server says
// the same. It lasts until the task's next outcome.

export type DecisionKind =
  | "unblocked" | "todo" | "blocked" | "backlog" | "done" | "sent_back" | "answered"
  | "approved" | "approved_tests" | "held" | "stopped" | "allowed";

export type Decision = { kind: DecisionKind; note: string; at: string; mine: boolean };
// status is the task's, or where the decision just taken leaves it.
// next is what the server said happens, when it did.
export type Shown = Decision & { status: TaskStatus; next?: Next };

const KINDS = new Set<string>(["unblocked", "todo", "blocked", "backlog", "done", "sent_back", "answered", "approved", "approved_tests", "held", "stopped", "allowed"]);

const rules = (body: string) => body.split("\n").map((r) => r.replace(/^Bash\((.+?)(:\*)?\)$/, "$1")).join(", ");

// The words of an orch that records no `decision`.
function older(c: TaskComment, status: TaskStatus): DecisionKind | null {
  const body = c.body ?? "";
  if (c.author === "orch-reset") return "todo";
  if (c.author !== "operator" && body !== "manual set via orch task set") return null;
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

// The operator's note or answer that goes with the decision just before it.
function noteOf(kind: DecisionKind, c: TaskComment, before: TaskComment | undefined): string {
  const body = c.body ?? "";
  if (kind === "allowed") return rules(body);
  if (kind === "answered") return before?.kind === "operator_answer" ? (before.body?.split("the operator answered: ").slice(1).join("the operator answered: ") ?? "") : "";
  if (c.kind === "review_comments") return body.replace(/^Review comments:\n/, "");
  if (kind === "sent_back") return before?.kind === "operator_note" ? (before.body ?? "") : "";
  const fixed = ["todo", "blocked", "backlog", "done", "accepted", "held by the operator", "stopped by the operator", "E2E test change approved", "reset", "manual set via orch task set"];
  return fixed.includes(body) || body.startsWith("PR merged:") ? "" : body;
}

// The latest thing that happened to the task, if a person's decision is it.
export function recordedDecision(task: Task): Decision | null {
  const comments = task.comments ?? [];
  for (let i = comments.length - 1; i >= 0; i--) {
    const c = comments[i];
    // Notes and the run starting the task are no outcome of it.
    if (c.kind === "operator_note" || c.kind === "operator_answer" || c.kind === "review_pushed") continue;
    if (c.author === "orch" && c.body?.startsWith("dispatched to ")) continue;
    // The move that follows allowing rules is that same decision.
    if (!c.decision && c.body === "queued again with the permissions allowed") continue;
    const kind = c.decision && KINDS.has(c.decision) ? (c.decision as DecisionKind) : c.decision ? null : older(c, task.status);
    if (!kind) return null;
    return { kind, note: noteOf(kind, c, comments[i - 1]).trim(), at: c.at ?? "", mine: c.via === "desktop" };
  }
  return null;
}

// Where each decision leaves the task; allowing rules leaves it where it was.
const LEAVES: Partial<Record<DecisionKind, TaskStatus>> = {
  unblocked: "todo", todo: "todo", blocked: "blocked", held: "blocked", backlog: "backlog",
  done: "done", sent_back: "todo", answered: "todo", approved: "done", approved_tests: "todo", stopped: "todo",
};

// The clicks of this session, by the task's endpoint.
type Pending = Decision & { seen: number; status?: TaskStatus; next?: Next };
const pending = new Map<string, Pending>();
const listeners = new Set<() => void>();
const changed = () => listeners.forEach((l) => l());
const subscribe = (l: () => void) => (listeners.add(l), () => void listeners.delete(l));

export const clearDecisions = () => (pending.clear(), changed());

// Shows the decision at once, and takes it back if the call fails.
export async function decide<T>(url: string, task: Task, kind: DecisionKind, note: string, run: () => Promise<T>): Promise<T> {
  const before = pending.get(url);
  const mine: Pending = { kind, note: kind === "allowed" ? rules(note) : note.trim(), at: new Date().toISOString(), mine: true, seen: task.comments?.length ?? 0 };
  pending.set(url, mine);
  changed();
  try {
    return await run();
  } catch (err) {
    if (pending.get(url) === mine) {
      if (before) pending.set(url, before);
      else pending.delete(url);
      changed();
    }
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

function merge(task: Task, p: Pending | undefined): Shown | null {
  // Not served yet: the trail is as it was at the click.
  if (p && (task.comments?.length ?? 0) <= p.seen) return { ...p, status: p.status ?? LEAVES[p.kind] ?? task.status };
  // A done task shows its normal text.
  if (task.status === "done") return null;
  const d = recordedDecision(task);
  if (!d) return null;
  return { ...d, mine: d.mine || p?.kind === d.kind, status: task.status };
}

export const shownDecision = (task: Task, url?: string): Shown | null => merge(task, url ? pending.get(url) : undefined);

export function useDecision(url: string, task: Task): Shown | null {
  const p = useSyncExternalStore(subscribe, useCallback(() => pending.get(url), [url]));
  return merge(task, p);
}

// msg, when set, is said instead of the key's own words.
export type Next = { key: "queued" | "relaunch" | "waiting" | "running" | "next_attempt" | "still_blocked" | "backlog"; msg?: MessageKey; ids?: string };

// What happens now, so nobody has to guess whether the decision started anything.
export function nextStep(task: Task, d: Pick<Shown, "kind" | "status">, tasks: Task[], run: Pick<ProjectRun, "status"> | null | undefined): Next | null {
  if (d.status === "done") return null;
  if (d.status === "blocked") return { key: "still_blocked" };
  if (d.status === "backlog") return { key: "backlog" };
  if (d.status === "in-progress") return { key: d.kind === "allowed" ? "next_attempt" : "running" };
  const waits = task.dependencies.filter((id) => tasks.some((x) => x.id === id && x.status !== "done"));
  if (waits.length) return { key: "waiting", ids: waits.join(", ") };
  // An orch that does not say whether it is running is not told to relaunch.
  return { key: run === undefined || run?.status === "live" ? "queued" : "relaunch" };
}

const clock = (at: string) => {
  const d = new Date(at);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
};

type Translate = (key: MessageKey, params?: Record<string, string>) => string;

// "You answered: allow one test file · 22:51", its whole text and what follows.
export function decisionText(t: Translate, d: Shown, next: Next | null): { line: string; full: string; next: string } {
  const what = t(`tasks.decision.${d.mine ? "you" : "other"}.${d.kind}` as MessageKey);
  const at = clock(d.at);
  const say = (note: string) => [note ? `${what}: ${note}` : what, at].filter(Boolean).join(" · ");
  return {
    line: say(d.note.split("\n").find((l) => l.trim() !== "")?.trim() ?? ""),
    full: say(d.note),
    next: next ? t(next.msg ?? (`tasks.decision.next.${next.key}` as MessageKey), next.ids ? { ids: next.ids } : undefined) : "",
  };
}
