import { lineDiff } from "./diff";
import type { Item } from "./chat";
import { fmt, getLanguage, t, type MessageKey } from "./i18n";

// A file the agent changed in a turn, from the diffs its edit/write tool
// calls reported: the real edits, not a guess from the working tree.
export type FileChange = { path: string; added: number; removed: number; diffs: { oldText: string; newText: string }[] };

// A turn is the items from one user message up to the next.
export type Turn = { start: number; end: number; changes: FileChange[] };

export const added = (c: FileChange[]) => c.reduce((n, f) => n + f.added, 0);

// turns splits items at the user's messages and totals, per turn, what the
// agent's completed tool calls changed (a failed call changed nothing). A file
// edited several times shows once, its counts summed. `end` is the turn's
// last item index.
export function turns(items: Item[]): Turn[] {
  const out: Turn[] = [];
  let start = 0;
  const close = (end: number) => {
    const byPath = new Map<string, FileChange>();
    for (const it of items.slice(start, end + 1)) {
      if (it.kind !== "tool" || it.status === "failed") continue;
      for (const b of it.body) {
        if (b.type !== "diff" || !b.path) continue;
        const f = byPath.get(b.path) ?? { path: b.path, added: 0, removed: 0, diffs: [] };
        for (const l of lineDiff(b.oldText, b.newText)) {
          if (l.op === "+") f.added++;
          else if (l.op === "-") f.removed++;
        }
        f.diffs.push({ oldText: b.oldText, newText: b.newText });
        byPath.set(b.path, f);
      }
    }
    out.push({ start, end, changes: [...byPath.values()] });
  };
  items.forEach((it, i) => {
    if (it.kind === "user" && i > start) {
      close(i - 1);
      start = i;
    }
  });
  if (items.length) close(items.length - 1);
  return out;
}

// How many tool calls of the running turn have not finished.
export function running(items: Item[]): number {
  let n = 0;
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.kind === "user") break;
    if (it.kind === "tool" && it.status !== "completed" && it.status !== "failed") n++;
  }
  return n;
}

// "21:24", in the person's 24-hour clock.
export function clock(ms: number): string {
  return fmt.time(ms);
}

// A path shown by its name and the folder it sits in, relative to root when it is below it.
export function splitPath(path: string, root: string): { name: string; dir: string } {
  const rel = root && path.startsWith(root.endsWith("/") ? root : root + "/") ? path.slice(root.length).replace(/^\//, "") : path;
  const i = rel.lastIndexOf("/");
  return i < 0 ? { name: rel, dir: "" } : { name: rel.slice(i + 1), dir: rel.slice(0, i + 1) };
}

// ---- Folded tool runs -------------------------------------------------------

// A run phrase per category, settled (`past`) or while a call of the run is
// still going (`live`), each a plural message taking the count.
const runKey = (c: Category, live: boolean) => `chat.run.${c}.${live ? "live" : "past"}` as MessageKey;

export type Category = "read" | "search" | "edit" | "execute" | "fetch" | "think" | "other";

// The category of an ACP tool kind. Deleting and moving a file change files, so
// they count as edits; a kind not listed (or none) is "other".
export function toolCategory(kind?: string): Category {
  switch (kind) {
    case "read":
    case "search":
    case "edit":
    case "execute":
    case "fetch":
    case "think":
      return kind;
    case "delete":
    case "move":
      return "edit";
    default:
      return "other";
  }
}

export type Segment = { type: "item"; index: number } | { type: "run"; indexes: number[] };

// groupRuns splits the items into what is rendered one by one and the runs of
// consecutive tool calls folded under one header. A permission card between
// calls stays in the run (so the header can flag it); a run of fewer than two
// tool calls is not a run. A hidden tool call (one an orch_show component
// stands for, D6) is not drawn at all; a show is its own segment.
export function groupRuns(items: Item[]): Segment[] {
  const out: Segment[] = [];
  let run: number[] = [];
  const flush = () => {
    const tools = run.filter((i) => items[i].kind === "tool").length;
    if (tools >= 2) out.push({ type: "run", indexes: run });
    else for (const index of run) out.push({ type: "item", index });
    run = [];
  };
  items.forEach((it, index) => {
    if (it.kind === "tool" && it.hidden) return;
    if (it.kind === "tool" || (it.kind === "permission" && run.length)) run.push(index);
    else {
      flush();
      out.push({ type: "item", index });
    }
  });
  flush();
  return out;
}

export type RunSummary = {
  counts: { category: Category; n: number }[]; // in order of first use
  failed: number;
  failedTitles: string[];
  edited: boolean; // an edit that did not fail
  awaiting: number; // permission cards not answered yet
  active: boolean; // a tool call has not finished
};

export function summarizeRun(run: Item[]): RunSummary {
  const counts: RunSummary["counts"] = [];
  const s: RunSummary = { counts, failed: 0, failedTitles: [], edited: false, awaiting: 0, active: false };
  for (const it of run) {
    if (it.kind === "permission") {
      if (!it.done) s.awaiting++;
      continue;
    }
    if (it.kind !== "tool") continue;
    const category = toolCategory(it.toolKind);
    const c = counts.find((x) => x.category === category);
    if (c) c.n++;
    else counts.push({ category, n: 1 });
    if (it.status === "failed") {
      s.failed++;
      s.failedTitles.push(it.title);
    } else {
      if (category === "edit") s.edited = true;
      if (it.status !== "completed") s.active = true;
    }
  }
  return s;
}

// "Read 3 files, searched 2 times and edited 1 file"; live: "Reading 3 files…".
// The phrases are joined the language's way (es: "y", or "e" before "hizo").
export function runSentence(s: RunSummary, live: boolean): string {
  const text = fmt.list(s.counts.map((c) => t(runKey(c.category, live), { count: c.n })));
  return text.charAt(0).toUpperCase() + text.slice(1) + (live ? "…" : "");
}

// ---- Tool rows ----------------------------------------------------------------

export type ToolState = "running" | "completed" | "failed";

// An ACP tool call status as a row's dot: pending and in_progress (or anything
// unknown) are still running.
export function toolState(status: string): ToolState {
  return status === "completed" || status === "failed" ? status : "running";
}

// A folded run's dot: running while a call of a live run is unfinished, else
// failed when any call failed, else completed. A call a finished turn left
// unfinished does not keep the run running.
export function runState(s: RunSummary, live: boolean): ToolState {
  return live && s.active ? "running" : s.failed ? "failed" : "completed";
}

// The verbs agents start their titles with ("Read /a.go", "Write /b.go"); the
// row's own verb replaces them, and the full title stays the row's tooltip.
const TITLE_VERBS = new Set(["read", "edit", "write", "search", "fetch", "run", "execute", "delete", "move", "think"]);
// Kinds whose title is a path, a command or a pattern, shown in monospace.
const MONO: ReadonlySet<Category> = new Set(["read", "edit", "execute", "search", "fetch"]);

// A tool row's text: the ACP kind as a verb ("Read", "Run"; none for an
// unknown kind) and the title's argument, without a leading verb or the
// backticks some agents wrap a command in.
export function toolLabel(item: Extract<Item, { kind: "tool" }>): { verb: string; arg: string; mono: boolean } {
  const category = toolCategory(item.toolKind);
  const verb = category === "other" ? "" : t(`chat.tool.verb.${category}` as MessageKey);
  let arg = item.title.trim();
  const sp = arg.indexOf(" ");
  if (verb && sp > 0) {
    const first = arg.slice(0, sp).toLowerCase();
    if (TITLE_VERBS.has(first) || first === verb.toLowerCase()) arg = arg.slice(sp + 1).trim();
  }
  arg = arg.replace(/^`+([^`]*)`+$/, "$1");
  return { verb, arg, mono: MONO.has(category) };
}

// ---- What an agent sends over ACP -------------------------------------------

// The stop reasons the protocol names; an unknown one is shown as it came.
// Both tables are Maps: they are read with strings the agent sends.
const STOP_REASONS = new Map<string, MessageKey>([
  ["cancelled", "chat.stop.cancelled"],
  ["max_tokens", "chat.stop.max_tokens"],
  ["max_turn_requests", "chat.stop.max_turn_requests"],
  ["refusal", "chat.stop.refusal"],
]);

export const stopReasonText = (reason: string): string => {
  const key = STOP_REASONS.get(reason);
  return key ? t(key) : reason;
};

// The plain names agents give a permission option of each kind.
const PERMISSION_NAMES = new Map<string, { key: MessageKey; names: string[] }>([
  ["allow_once", { key: "chat.permission.allow_once", names: ["allow", "allow once"] }],
  ["allow_always", { key: "chat.permission.allow_always", names: ["always allow", "allow always"] }],
  ["reject_once", { key: "chat.permission.reject_once", names: ["reject", "reject once", "deny"] }],
  ["reject_always", { key: "chat.permission.reject_always", names: ["always reject", "reject always"] }],
]);

// An option's label: the agent's own words, translated only when they are the
// plain name of its kind. A name that says more ("Always allow all edits") is
// what the person is asked to allow, so it stays.
export function permissionLabel(o: { kind: string; name: string }): string {
  const known = PERMISSION_NAMES.get(o.kind);
  if (getLanguage() === "en" || !known?.names.includes(o.name.trim().toLowerCase())) return o.name;
  return t(known.key);
}

// ---- Turn status line -------------------------------------------------------

// "12s", "2m 5s", "1h 2m" (in the language's units); nothing for a span that cannot be right.
export function formatDuration(ms: number): string | undefined {
  return fmt.duration(ms);
}

export type TurnState = "running" | "ok" | "cancelled" | "error" | "stopped";

// The line under a turn. `u` is the user message that began it. A running turn
// counts from its start; a settled one from start to end, and shows nothing
// when its end was not recorded (a conversation older than the record).
export function turnStatus(u: { at?: number; end?: { at: number; reason: string } }, running: boolean, now: number): { state: TurnState; text: string } | null {
  // A whole sentence per state, with and without the span, so each language
  // places it where it reads.
  const line = (head: "working" | "worked" | "interrupted" | "failed" | "stopped", joined: MessageKey, ms?: number) => {
    const duration = ms === undefined ? undefined : formatDuration(ms);
    return duration ? t(joined, { duration }) : t(`chat.status.${head}`);
  };
  if (running) return { state: "running", text: line("working", "chat.status.working_for", u.at === undefined ? undefined : now - u.at) };
  if (!u.end) return null;
  const ms = u.at === undefined ? undefined : u.end.at - u.at;
  switch (u.end.reason) {
    case "end_turn":
      return { state: "ok", text: line("worked", "chat.status.worked_for", ms) };
    case "cancelled":
      return { state: "cancelled", text: line("interrupted", "chat.status.interrupted_after", ms) };
    case "error":
      return { state: "error", text: line("failed", "chat.status.failed_after", ms) };
    default:
      return { state: "stopped", text: line("stopped", "chat.status.stopped_after", ms) };
  }
}

// ---- Scrolling and composer -------------------------------------------------

// Whether the view sits at (or within `threshold` px of) the bottom.
export function isNearBottom(scrollTop: number, clientHeight: number, scrollHeight: number, threshold = 64): boolean {
  return scrollHeight - scrollTop - clientHeight <= threshold;
}

export function composerPlaceholder(o: { hasConversation: boolean; busy: boolean; stopping: boolean; noAgent?: boolean }): string {
  if (o.hasConversation && o.busy) return t(o.stopping ? "chat.composer.stopping" : "chat.composer.working");
  if (o.hasConversation) return t("chat.composer.ask_anything");
  return t(o.noAgent ? "chat.composer.no_agent" : "chat.composer.first");
}

// Why Send cannot be used now, or undefined when it can.
export function sendBlockedReason(o: { text: string; busy: boolean; disabledReason?: string }): string | undefined {
  if (o.busy) return t("chat.composer.wait");
  if (o.disabledReason) return o.disabledReason;
  if (!o.text.trim()) return t("chat.composer.type_first");
  return undefined;
}

// Esc stops the turn only when nothing is being typed: an empty draft, a turn
// running, not already stopping, not in the middle of an IME composition.
export function shouldEscStop(o: { key: string; draft: string; busy: boolean; stopping: boolean; canStop: boolean; composing: boolean }): boolean {
  return o.key === "Escape" && !o.draft.trim() && o.busy && !o.stopping && o.canStop && !o.composing;
}
