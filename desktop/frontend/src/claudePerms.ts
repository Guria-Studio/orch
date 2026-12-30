import { useEffect, useSyncExternalStore } from "react";
import { readPermissions, type Perms, type RetryReply, type Rule } from "./claudeApi";
import type { TaskStatus } from "./api";
import type { MessageKey } from "./i18n";

// What the permission cards share over claudeApi.ts: one read a project, the
// refusals answered in this window, and the words.

export * from "./claudeApi";

/** The settings file a grant is written to. */
export const SETTINGS = ".claude/settings.json";

// The refusals allowed and queued here, by task and refusal: the clocks of the
// window and the server are not compared for them.
const answered = new Set<string>();
export const markAnswered = (key: string) => void answered.add(key);
export const wasAnswered = (key: string) => answered.has(key);

// One read a project, shared by its cards and pages, redone when its refused
// tasks change (sig) or after a grant.
type Entry = { sig: string; perms: Perms | null | undefined; seq: number };
const store = new Map<string, Entry>();
const listeners = new Set<() => void>();
const changed = () => listeners.forEach((l) => l());
const subscribe = (l: () => void) => (listeners.add(l), () => void listeners.delete(l));
let seq = 0;

// The projects whose server cannot record permissions yet: nothing to press there.
const behind = new Set<string>();
export const markBehind = (base: string) => (behind.add(base), changed());
export const useBehind = (base: string) => useSyncExternalStore(subscribe, () => behind.has(base));

export const clearPermissions = () => (store.clear(), answered.clear(), behind.clear(), changed());

export function putPermissions(base: string, perms: Perms | null) {
  store.set(base, { sig: store.get(base)?.sig ?? "", perms, seq: ++seq });
  changed();
}

async function load(base: string, sig: string) {
  const mine = ++seq;
  const before = store.get(base)?.perms;
  store.set(base, { sig, perms: before, seq: mine });
  const perms = await readPermissions(base);
  if (store.get(base)?.seq !== mine) return;
  store.set(base, { sig, perms, seq: mine });
  changed();
}

export const reloadPermissions = (base: string) => load(base, store.get(base)?.sig ?? "");

/** undefined while the first read goes, null when there is nothing to show. An empty sig reads nothing. */
export function usePermissions(base: string, sig: string): Perms | null | undefined {
  const perms = useSyncExternalStore(subscribe, () => store.get(base)?.perms);
  useEffect(() => {
    if (base && sig && store.get(base)?.sig !== sig) void load(base, sig);
  }, [base, sig]);
  return perms;
}

/** What was shown, to compare with what is there now. */
export const rulesKey = (rules: readonly Rule[]) => JSON.stringify(rules.map((r) => JSON.stringify([r.id, r.rule])).sort());

const NEXT = new Set(["queued", "run_needed", "waiting", "running", "question", "held", "blocked", "backlog", "done"]);
const STATUS: Record<string, TaskStatus> = { queued: "todo", run_needed: "todo", waiting: "todo", running: "in-progress", backlog: "backlog", done: "done" };

/** The reply as a decision's "what happens now" (decision.ts) and where it leaves the task. */
export function afterRetry(r: RetryReply): { status: TaskStatus; next: { key: "queued"; msg: MessageKey; ids?: string } } {
  const next = NEXT.has(r.next) ? r.next : "blocked";
  return {
    status: STATUS[next] ?? "blocked",
    next: { key: "queued", msg: `perms.next.${next}` as MessageKey, ...(r.waiting_for?.length ? { ids: r.waiting_for.join(", ") } : {}) },
  };
}

const FIXED: Record<string, string> = {
  WebFetch: "web_fetch", WebSearch: "web_search", Write: "outside_write", Edit: "outside_write", MultiEdit: "outside_write",
  NotebookEdit: "outside_write", mcp__orch: "report", "Bash(scripts/task-finish.sh:*)": "task_done", "Bash(scripts/task-block.sh:*)": "task_block",
};

// A rule in plain words, as internal/doctor's actionOf says it, in the window's
// language. That it deletes is orch's word (action), not a list kept here.
export function actionMessage({ rule, action }: Pick<Rule, "rule" | "action">): { key: MessageKey; vars?: Record<string, string> } {
  const say = (key: string, vars?: Record<string, string>) => ({ key: `perms.action.${key}` as MessageKey, ...(vars ? { vars } : {}) });
  if (Object.prototype.hasOwnProperty.call(FIXED, rule)) return say(FIXED[rule]);
  // One file or folder named outright, with no pattern: said as it is.
  const one = /^(Edit|Write|MultiEdit|NotebookEdit|Read)\(([^*?[\]{}]+)\)$/s.exec(rule);
  if (one) return say(one[1] === "Read" ? "read_one" : "edit_one", { path: one[2].replace(/^\.\//, "").replace(/^\/\//, "/") });
  const edit = /^(?:Edit|Write|MultiEdit|NotebookEdit)\((.+)\)$/s.exec(rule);
  if (edit) return say("edit_path", { path: edit[1].replace(/(?<=.)\/\*\*$/, "") });
  const bash = /^Bash\((.*?)(?::\*| \*)?\)$/s.exec(rule);
  if (bash) {
    const program = bash[1];
    if (program === "git") return say("git_any");
    if (program === "git push") return say("git_push");
    if (action.endsWith(" with other options")) return say("use_options", { program });
    return say(action.startsWith("delete files with ") ? "delete" : "use", { program });
  }
  if (rule.startsWith("mcp__")) {
    const [server, ...tool] = rule.slice(5).split("__");
    return tool.length ? say("tool_of", { tool: tool.join("__"), server }) : say("server", { server });
  }
  return say("tool", { tool: rule });
}
