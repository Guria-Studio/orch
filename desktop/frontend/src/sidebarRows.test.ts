import { describe, expect, it } from "vitest";
import type { Task, Workspace } from "./api";
import type { Conversation } from "./chat";
import type { FolderOverview } from "./models";
import { ACTIVE_WINDOW_MS, type SidebarInput } from "./sidebarModel";
import { checkoutRow, worktreeRows } from "./sidebarRows";
import { emptyOverviews } from "./sidebarSnapshot";

const ROOT = "/work/app";
const OTHER = "/work/other";
const NOW = Date.parse("2026-12-18T12:00:00Z");
const HOUR = 60 * 60 * 1000;
const w: Workspace = { root: ROOT, name: "app", project: null };

const input = (conversations: Conversation[] = []): SidebarInput => ({
  workspaces: [w],
  overviews: emptyOverviews(),
  conversations,
  servers: { servers: [] },
  hits: null,
  expanded: new Set(),
  dismissed: {},
  now: NOW,
  localLabel: "This Mac",
});

type Open = { number: number; url: string; title: string; branch: string };
const pr = (number: number, branch: string): Open => ({ number, url: `https://x/pull/${number}`, title: `PR ${number}`, branch });

function overview(o: { branch?: string; repo?: boolean; headAt?: string; open?: Open[]; state?: string } = {}): FolderOverview {
  return {
    root: ROOT,
    checkout: { branch: o.branch ?? "feature/x", repo: o.repo ?? true, worktree: false },
    headAt: o.headAt ?? "",
    orch: false,
    worktrees: [],
    prs: { state: o.state ?? "ok", open: o.open ?? [] },
  } as unknown as FolderOverview;
}

function conv(id: string, extra: Partial<Conversation> & { at?: number[] } = {}): Conversation {
  const { at = [], ...rest } = extra;
  return {
    id,
    projectId: ROOT,
    root: ROOT,
    agent: "Claude",
    version: "1",
    options: [],
    title: `chat ${id}`,
    items: at.map((t) => ({ kind: "agent", at: t })),
    busy: false,
    ...rest,
  } as unknown as Conversation;
}

describe("checkoutRow", () => {
  it("a plain git folder gives its branch, repo and no agents", () => {
    const r = checkoutRow(w, overview({ branch: "feature/x" }), input());
    expect(r.branch).toBe("feature/x");
    expect(r.repo).toBe(true);
    expect(r.agents).toEqual([]);
  });

  it("a folder without git gives no branch, no PRs and does not throw", () => {
    const o = overview({ branch: "", repo: false, open: [pr(1, "")] });
    const r = checkoutRow(w, o, input());
    expect(r.branch).toBe("");
    expect(r.repo).toBe(false);
    expect(r.prs).toEqual([]);
    expect(checkoutRow(w, undefined, input()).prs).toEqual([]);
  });

  it("a busy conversation in the folder gives a working chat glyph; one in another folder gives none", () => {
    const mine = conv("a", { busy: true, agentId: "claude-acp" });
    const theirs = conv("b", { busy: true, root: OTHER, projectId: OTHER });
    const r = checkoutRow(w, overview(), input([mine, theirs]));
    expect(r.agents).toEqual([
      { key: "chat:a", kind: "chat", brand: "claude-acp", label: "chat a", working: true, attention: null, conversationId: "a" },
    ]);
  });

  it("brand falls back to the agent name and glyphs are ordered by id", () => {
    const r = checkoutRow(w, overview(), input([conv("z", { busy: true }), conv("b", { busy: true })]));
    expect(r.agents.map((a) => a.conversationId)).toEqual(["b", "z"]);
    expect(r.agents[0].brand).toBe("Claude");
  });

  it("a conversation that is not busy gives no glyph but sets lastAt", () => {
    const at = NOW - 3 * HOUR;
    const r = checkoutRow(w, overview(), input([conv("a", { at: [at - 1000, at] })]));
    expect(r.agents).toEqual([]);
    expect(r.lastAt).toBe(new Date(at).toISOString());
    expect(r.idle).toBe(false);
  });

  it("one open PR on the row's branch gives one forge RowPR; other branches are not counted", () => {
    const o = overview({ branch: "feature/x", open: [pr(7, "feature/x"), pr(8, "other")] });
    expect(checkoutRow(w, o, input()).prs).toEqual([{ number: 7, url: "https://x/pull/7", title: "PR 7", source: "forge" }]);
    expect(checkoutRow(w, overview({ branch: "main", open: [pr(8, "other")] }), input()).prs).toEqual([]);
  });

  it("two PRs on the branch give two", () => {
    const o = overview({ open: [pr(1, "feature/x"), pr(2, "feature/x")] });
    expect(checkoutRow(w, o, input()).prs.map((p) => p.number)).toEqual([1, 2]);
  });

  it("a detached checkout gets no PR", () => {
    expect(checkoutRow(w, overview({ branch: "", open: [pr(1, "")] }), input()).prs).toEqual([]);
  });

  it("a listing in error that kept its open still counts them", () => {
    const o = overview({ state: "error", open: [pr(3, "feature/x")] });
    expect(checkoutRow(w, o, input()).prs.map((p) => p.number)).toEqual([3]);
  });

  it("headAt two days old with no conversation is idle; one hour old is not", () => {
    const old = new Date(NOW - 2 * ACTIVE_WINDOW_MS).toISOString();
    const fresh = new Date(NOW - HOUR).toISOString();
    const a = checkoutRow(w, overview({ headAt: old }), input());
    expect(a.lastAt).toBe(old);
    expect(a.idle).toBe(true);
    expect(checkoutRow(w, overview({ headAt: fresh }), input()).idle).toBe(false);
  });

  it("a busy conversation keeps the row not idle whatever its times", () => {
    const old = new Date(NOW - 5 * ACTIVE_WINDOW_MS).toISOString();
    const r = checkoutRow(w, overview({ headAt: old }), input([conv("a", { busy: true })]));
    expect(r.idle).toBe(false);
  });

  it("lastAt is the latest of headAt and the conversations' last items", () => {
    const head = NOW - 10 * HOUR;
    const item = NOW - 2 * HOUR;
    const r = checkoutRow(w, overview({ headAt: new Date(head).toISOString() }), input([conv("a", { at: [item] })]));
    expect(r.lastAt).toBe(new Date(item).toISOString());
  });

  it("no headAt and no conversation gives lastAt empty and idle", () => {
    const r = checkoutRow(w, overview({ headAt: "" }), input());
    expect(r.lastAt).toBe("");
    expect(r.idle).toBe(true);
  });

  it("an in-progress task with no worktree shows its glyph on the checkout row", () => {
    const wp = withTasks([task({ id: "T9", status: "in-progress" })]);
    const r = checkoutRow(wp, overview(), input());
    expect(r.agents.map((a) => a.key)).toEqual(["task:T9"]);
    expect(r.idle).toBe(false);
    // the same task with a worktree in the overview is not doubled on the checkout
    expect(checkoutRow(wp, orchOverview({ headAt: "" }, [{ taskId: "T9" }]), input()).agents).toEqual([]);
  });
});

const WT = "/work/app.worktrees/T7";
const task = (over: Partial<Task> = {}): Task =>
  ({ id: "T7", phase: 1, title: "Seven", description: "", model: "claude/sonnet", status: "todo", dependencies: [], files: [], last_updated: "", ...over }) as Task;
const withTasks = (tasks: Task[]): Workspace => ({ root: ROOT, name: "app", project: { tasks } as unknown as Workspace["project"] });

function orchOverview(o: Parameters<typeof overview>[0] = {}, wts: { taskId: string; branch?: string; headAt?: string; root?: string }[] = [{ taskId: "T7" }]): FolderOverview {
  const base = overview(o) as unknown as Record<string, unknown>;
  return {
    ...base,
    orch: true,
    worktrees: wts.map((t) => ({ taskId: t.taskId, root: t.root ?? `/work/app.worktrees/${t.taskId}`, branch: t.branch ?? `orch/${t.taskId}`, headAt: t.headAt ?? "" })),
  } as unknown as FolderOverview;
}

const rowOf = (wp: Workspace, o: FolderOverview, convs: Conversation[] = []) => worktreeRows(wp, o, input(convs))[0];

describe("worktreeRows", () => {
  it("an in-progress task gives one working task glyph, branded by its backend, and the row is not idle", () => {
    const r = rowOf(withTasks([task({ status: "in-progress", model: "codex/gpt" })]), orchOverview());
    expect(r.agents).toEqual([{ key: "task:T7", kind: "task", brand: "codex", label: "Seven", working: true, attention: null, taskId: "T7" }]);
    expect(r.idle).toBe(false);
  });

  it("a blocked task with a question gives a not-working glyph with attention question", () => {
    const r = rowOf(withTasks([task({ status: "blocked", question: { text: "which?" } })]), orchOverview());
    expect(r.agents).toHaveLength(1);
    expect(r.agents[0]).toMatchObject({ working: false, attention: "question" });
  });

  it("an in-progress stalled task gives attention stalled", () => {
    const r = rowOf(withTasks([task({ status: "in-progress", stalled: true })]), orchOverview());
    expect(r.agents[0]).toMatchObject({ working: true, attention: "stalled" });
  });

  it("a looping agent's glyph is marked, from the project's list, on a worktree and on the checkout", () => {
    const project = { tasks: [task({ status: "in-progress" })], needs_attention: { items: [{ task_id: "T7", title: "Seven", reason: "looping", since: "", detail: "" }], total: 1 } };
    const wp = { root: ROOT, name: "app", project } as unknown as Workspace;
    expect(rowOf(wp, orchOverview()).agents[0]).toMatchObject({ working: true, attention: "looping" });
    expect(checkoutRow(wp, overview(), input()).agents[0]).toMatchObject({ attention: "looping" });
  });

  it("a blocked task without a question and a done task give no glyph", () => {
    expect(rowOf(withTasks([task({ status: "blocked" })]), orchOverview()).agents).toEqual([]);
    expect(rowOf(withTasks([task({ status: "done" })]), orchOverview()).agents).toEqual([]);
  });

  it("a busy conversation rooted in the worktree adds a chat glyph; one in the checkout does not", () => {
    const inWt = conv("a", { busy: true, root: WT });
    const inCheckout = conv("b", { busy: true });
    const r = rowOf(withTasks([task({ status: "done" })]), orchOverview(), [inWt, inCheckout]);
    expect(r.agents.map((a) => a.key)).toEqual(["chat:a"]);
    expect(r.idle).toBe(false);
  });

  it("a worktree untouched for two days with no agent is idle with lastAt two days back", () => {
    const old = new Date(NOW - 2 * ACTIVE_WINDOW_MS).toISOString();
    const r = rowOf(withTasks([task({ status: "done", last_updated: old })]), orchOverview({}, [{ taskId: "T7", headAt: old }]));
    expect(r.lastAt).toBe(old);
    expect(r.idle).toBe(true);
  });

  it("exactly ACTIVE_WINDOW_MS old is not idle, one ms older is", () => {
    const at = (age: number) => new Date(NOW - age).toISOString();
    const rowAt = (age: number) => rowOf(withTasks([]), orchOverview({}, [{ taskId: "T7", headAt: at(age) }]));
    expect(rowAt(ACTIVE_WINDOW_MS).idle).toBe(false);
    expect(rowAt(ACTIVE_WINDOW_MS + 1).idle).toBe(true);
  });

  it("the latest of last_updated, a conversation's last item and headAt wins", () => {
    const upd = NOW - 5 * HOUR;
    const item = NOW - 3 * HOUR;
    const head = NOW - 4 * HOUR;
    const wp = withTasks([task({ status: "done", last_updated: new Date(upd).toISOString() })]);
    const o = orchOverview({}, [{ taskId: "T7", headAt: new Date(head).toISOString() }]);
    expect(rowOf(wp, o, [conv("a", { root: WT, at: [item] })]).lastAt).toBe(new Date(item).toISOString());
    expect(rowOf(wp, o).lastAt).toBe(new Date(head).toISOString());
    const o2 = orchOverview({}, [{ taskId: "T7", headAt: new Date(NOW - 9 * HOUR).toISOString() }]);
    expect(rowOf(wp, o2).lastAt).toBe(new Date(upd).toISOString());
  });

  it("two open PRs on the branch in an ok listing give two forge PRs; a branch without any gives none", () => {
    const wp = withTasks([task()]);
    const two = orchOverview({ open: [pr(1, "orch/T7"), pr(2, "orch/T7"), pr(3, "other")] });
    expect(rowOf(wp, two).prs.map((p) => [p.number, p.source])).toEqual([[1, "forge"], [2, "forge"]]);
    expect(rowOf(wp, orchOverview({ open: [pr(3, "other")] })).prs).toEqual([]);
  });

  it("a PR that leaves the next listing (merged) disappears from the row", () => {
    const wp = withTasks([task()]);
    expect(rowOf(wp, orchOverview({ open: [pr(1, "orch/T7")] })).prs).toHaveLength(1);
    expect(rowOf(wp, orchOverview({ open: [] })).prs).toEqual([]);
  });

  it("a listing in error with the task's pr_url gives one task PR; none when done or merged locally", () => {
    const url = "https://forge/acme/app/pull/42";
    const o = orchOverview({ state: "error" });
    const r = rowOf(withTasks([task({ status: "in-progress", pr_url: url })]), o);
    expect(r.prs).toEqual([{ number: 42, url, title: "Seven", source: "task" }]);
    expect(rowOf(withTasks([task({ status: "done", pr_url: url })]), o).prs).toEqual([]);
    expect(rowOf(withTasks([task({ status: "in-progress", merged_locally: true, pr_url: url })]), o).prs).toEqual([]);
    expect(rowOf(withTasks([task({ status: "in-progress", pr_url: url })]), orchOverview({ state: "ok" })).prs).toEqual([]);
    expect(rowOf(withTasks([task({ pr_url: "https://forge/x/pulls/" })]), o).prs[0].number).toBe(0);
  });

  it("a worktree whose task is not in tasks.json gives branch and headAt only", () => {
    const head = new Date(NOW - HOUR).toISOString();
    const r = rowOf(withTasks([]), orchOverview({}, [{ taskId: "T7", headAt: head }]));
    expect(r).toMatchObject({ branch: "orch/T7", agents: [], prs: [], lastAt: head, idle: false });
    expect(rowOf({ root: ROOT, name: "app", project: null }, orchOverview()).agents).toEqual([]);
  });
});
