import { describe, expect, it } from "vitest";
import type { AttentionReason, NeedsAttentionItem, ProjectTasks, Task } from "./api";
import type { CiConfig } from "./delivery";
import { attentionHidden, engine, forge, homeConversations, middleView, needsAttention, quotaChips, workingNow, type Now, type NowDispatch } from "./home";

const task = (id: string, extra: Partial<Task> = {}): Task => ({
  id,
  phase: 1,
  title: `title ${id}`,
  description: "",
  model: "",
  status: "todo",
  dependencies: [],
  files: [],
  last_updated: "2026-12-02T09:00:00Z",
  ...extra,
});

const project = (id: string, tasks: Task[], name = id): ProjectTasks => ({
  project_id: id,
  project_name: name,
  root: `/code/${id}`,
  available: true,
  in_progress: 0,
  blocked: 0,
  done: 0,
  tasks,
});

const dispatch = (task_id: string, extra: Partial<NowDispatch> = {}): NowDispatch => ({
  task_id,
  title: `title ${task_id}`,
  phase: 1,
  provider: "claude",
  model: "",
  attempt: 1,
  max_attempts: 3,
  started_at: "2026-12-02T10:00:00Z",
  stalled: false,
  ...extra,
});

const now = (extra: Partial<Now> = {}): Now => ({
  project: "p",
  run: null,
  working: [],
  slots: { used: 0, max: 4 },
  attention: [],
  waiting_for_budget: [],
  ...extra,
});

const run = (status: string) => ({ run_id: "r1", started_at: "", updated_at: "", mode: "", status });

describe("engine", () => {
  it("is running only while the run is live, with its slots", () => {
    expect(engine(now({ run: run("live"), slots: { used: 2, max: 4 } }))).toEqual({ running: true, used: 2, max: 4 });
    expect(engine(now({ run: run("ended") }))).toEqual({ running: false, used: 0, max: 4 });
  });

  it("is not running for a project that never ran, and unknown before /api/now answers", () => {
    expect(engine(now({ run: null }))?.running).toBe(false);
    expect(engine(null)).toBeNull();
  });
});

describe("forge", () => {
  const ci = (provider: string, host = ""): CiConfig => ({ worktree_mode: true, base_branch: "main", provider, host, auto_pr: true, ci_max_retries: 0, ci_poll_interval_s: 0, auto_merge: false, test_command: "" });

  it("names the forge, with a host only when it is not the forge's own", () => {
    expect(forge(ci("github"))).toEqual({ name: "GitHub", host: "", local: false });
    expect(forge(ci("github", "github.com"))).toEqual({ name: "GitHub", host: "", local: false });
    expect(forge(ci("gitlab", "git.acme.dev"))).toEqual({ name: "GitLab", host: "git.acme.dev", local: false });
  });

  it("says a local project has no forge, and knows nothing before /api/ci answers", () => {
    expect(forge(ci("local"))).toEqual({ name: "", host: "", local: true });
    expect(forge(null)).toBeNull();
    expect(forge(ci(""))).toBeNull();
  });
});

describe("needsAttention", () => {
  it("gathers blocked, stalled, CI failures and budget waits across projects, newest first", () => {
    const orch = project("orch", [
      task("T-12", { status: "in-progress", ci_status: "failure", last_updated: "2026-12-02T11:00:00Z" }),
      task("T-13", { status: "done", ci_status: "failure", last_updated: "2026-12-02T12:00:00Z" }),
      task("T-19", { last_updated: "2026-12-02T08:00:00Z" }),
    ]);
    const web = project("web", [], "Web site");
    const items = needsAttention([
      {
        project: orch,
        now: now({
          attention: [{ task_id: "T-15", title: "Tunnel", phase: 2, reason: "missing token", blocked_at: "2026-12-02T10:30:00Z", estimate_hours: 1 }],
          working: [dispatch("T-14"), dispatch("T-18", { stalled: true, started_at: "2026-12-02T09:30:00Z" })],
          waiting_for_budget: [{ task_id: "T-19", provider: "claude", reset_at: "2026-12-02T15:00:00Z", reason: "cap" }],
        }),
      },
      { project: web, now: now({ attention: [{ task_id: "W-1", title: "", phase: 1, reason: "", blocked_at: "2026-12-02T10:45:00Z", estimate_hours: 0 }] }) },
    ]);
    expect(items.map((i) => [i.kind, i.projectId, i.taskId])).toEqual([
      ["ci", "orch", "T-12"],
      ["blocked", "web", "W-1"],
      ["blocked", "orch", "T-15"],
      ["stalled", "orch", "T-18"],
      ["budget", "orch", "T-19"],
    ]);
    expect(items[1]).toMatchObject({ projectName: "Web site", title: "W-1", detail: "" });
    expect(items[2]).toMatchObject({ title: "Tunnel", detail: "missing token" });
    expect(items[4]).toMatchObject({ detail: "claude", resetAt: "2026-12-02T15:00:00Z" });
  });

  it("lists a task once, by the most telling reason", () => {
    const p = project("orch", [task("T-1", { status: "blocked", ci_status: "failure", last_updated: "2026-12-02T12:00:00Z" })]);
    const items = needsAttention([{ project: p, now: now({ attention: [{ task_id: "T-1", title: "x", phase: 1, reason: "CI failed twice", blocked_at: null, estimate_hours: 0 }] }) }]);
    expect(items).toHaveLength(1);
    expect(items[0]).toMatchObject({ kind: "blocked", detail: "CI failed twice", at: "2026-12-02T12:00:00Z" });
  });

  it("still reads CI failures off the tasks when /api/now has not answered", () => {
    const p = project("orch", [task("T-2", { status: "todo", ci_status: "failure" })]);
    expect(needsAttention([{ project: p, now: null }]).map((i) => i.kind)).toEqual(["ci"]);
  });

  it("is empty when nothing needs a person", () => {
    expect(needsAttention([{ project: project("orch", [task("T-1")]), now: now({ working: null, attention: null, waiting_for_budget: null }) }])).toEqual([]);
  });
});

const item = (task_id: string, reason: AttentionReason, over: Partial<NeedsAttentionItem> = {}): NeedsAttentionItem => ({
  task_id,
  title: task_id && `title ${task_id}`,
  reason,
  since: "2026-12-02T10:00:00Z",
  detail: "",
  ...over,
});
const answer = (items: NeedsAttentionItem[]) => ({ items, total: items.length });

describe("needsAttention with the server's list", () => {
  it("gives each of the seven reasons its kind, in urgency order", () => {
    const reasons: AttentionReason[] = ["run_died", "question", "blocked", "stalled", "looping", "ci_failing", "budget_wait"];
    const items = needsAttention([{ project: project("orch", []), now: now({ needs_attention: answer(reasons.map((r, i) => item(r === "run_died" ? "" : `T-${i}`, r))) }) }]);
    expect(items.map((i) => i.kind)).toEqual(["run_died", "question", "blocked", "stalled", "looping", "ci", "budget"]);
  });

  it("does not add what the page's rules would", () => {
    const p = project("orch", [task("T-1", { status: "in-progress", ci_status: "failure" })]);
    const n = now({ needs_attention: answer([]), working: [dispatch("T-1", { stalled: true })] });
    expect(needsAttention([{ project: p, now: n }])).toEqual([]);
  });

  it("takes a budget wait's provider and reset time from waiting_for_budget, and lists it last", () => {
    const n = now({
      needs_attention: answer([item("T-19", "budget_wait", { since: "2026-12-02T23:00:00Z", detail: "cap" })]),
      waiting_for_budget: [{ task_id: "T-19", provider: "claude", reset_at: "2026-12-02T15:00:00Z", reason: "cap" }],
    });
    const other = now({ needs_attention: answer([item("W-1", "blocked", { detail: "no token" })]) });
    const items = needsAttention([
      { project: project("orch", []), now: n },
      { project: project("web", []), now: other },
    ]);
    expect(items.map((i) => i.taskId)).toEqual(["W-1", "T-19"]);
    expect(items[0]).toMatchObject({ kind: "blocked", detail: "no token" });
    expect(items[1]).toMatchObject({ kind: "budget", detail: "claude", resetAt: "2026-12-02T15:00:00Z" });
  });

  it("a died run has no task and carries the folder to open", () => {
    const n = now({ needs_attention: answer([item("", "run_died")]) });
    expect(needsAttention([{ project: project("orch", []), now: n }])).toEqual([expect.objectContaining({ kind: "run_died", taskId: "", title: "", projectRoot: "/code/orch" })]);
  });

  it("uses the page's rules for a project whose answer has no list", () => {
    const old = project("old", [task("O-1", { status: "todo", ci_status: "failure" })]);
    const items = needsAttention([
      { project: old, now: now() },
      { project: project("orch", []), now: now({ needs_attention: answer([item("T-1", "question")]) }) },
    ]);
    expect(items.map((i) => [i.projectId, i.kind])).toEqual([
      ["orch", "question"],
      ["old", "ci"],
    ]);
  });
});

describe("a paused model server on Home", () => {
  const down = item("T-1", "server_down", { detail: "http://a:1 (down): pi/a" });

  it("has its own kind, after a question and before a blocked task, with the server's detail", () => {
    const n = now({ needs_attention: answer([item("T-1", "blocked"), down, item("T-2", "question")]) });
    const items = needsAttention([{ project: project("orch", []), now: n }]);
    expect(items.map((i) => [i.taskId, i.kind])).toEqual([
      ["T-2", "question"],
      ["T-1", "server_down"],
      ["T-1", "blocked"],
    ]);
    expect(items[1].detail).toBe("http://a:1 (down): pi/a");
  });

  it("does not hide the stalled agent that found it from the ones at work", () => {
    const n = now({ needs_attention: answer([down]), working: [dispatch("T-1", { stalled: true })] });
    expect(workingNow([{ project: project("orch", []), now: n }]).map((r) => r.taskId)).toEqual(["T-1"]);
  });
});

describe("workingNow with a hand-over", () => {
  it("carries the authored model and the hand-over of each agent", () => {
    const handover = { from: "pi/small", to: "claude/sonnet", cause: "ci", at: "", after_s: 9 };
    const [row] = workingNow([{ project: project("orch", []), now: now({ working: [dispatch("T-1", { model: "pi/small", handover })] }) }]);
    expect(row).toMatchObject({ model: "pi/small", handover });
  });
});

describe("workingNow", () => {
  it("leaves a looping agent out, as it does a stalled one", () => {
    const rows = workingNow([{ project: project("orch", []), now: now({ working: [dispatch("T-1", { looping: true }), dispatch("T-2")] }) }]);
    expect(rows.map((r) => r.taskId)).toEqual(["T-2"]);
  });

  it("lists the agents at work across projects, newest first, leaving the stalled ones to attention", () => {
    const rows = workingNow([
      { project: project("orch", []), now: now({ working: [dispatch("T-14", { attempt: 2, started_at: "2026-12-02T10:00:00Z" }), dispatch("T-18", { stalled: true })] }) },
      { project: project("web", []), now: now({ working: [dispatch("W-2", { provider: "codex", max_attempts: 0, started_at: "2026-12-02T10:05:00Z" })] }) },
      { project: project("idle", []), now: null },
    ]);
    expect(rows.map((r) => [r.projectId, r.taskId, r.provider, r.attempt, r.maxAttempts])).toEqual([
      ["web", "W-2", "codex", 1, 0],
      ["orch", "T-14", "claude", 2, 3],
    ]);
    expect(rows[1]).toMatchObject({ title: "title T-14", startedAt: "2026-12-02T10:00:00Z" });
  });
});

describe("homeConversations", () => {
  const c = (id: string, busy = false) => ({ id, busy });

  it("puts busy conversations first, then the sidebar's order, at most five", () => {
    const all = [c("a"), c("b"), c("c", true), c("d"), c("e"), c("f", true), c("g")];
    const order = ["g", "f", "e", "d", "c", "b", "a"];
    expect(homeConversations(all, order).map((x) => x.id)).toEqual(["f", "c", "g", "e", "d"]);
  });

  it("puts one the sidebar does not list last", () => {
    expect(homeConversations([c("x"), c("a")], ["a"]).map((x) => x.id)).toEqual(["a", "x"]);
  });
});

describe("quotaChips", () => {
  const w = (window: string, utilization: number) => ({ window, utilization, resets_at: 0 });

  it("keeps the 5-hour and weekly windows of each provider, in that order, as percents", () => {
    const chips = quotaChips([
      { backend: "claude", windows: [w("seven_day", 0.304), w("seven_day_opus", 0.9), w("five_hour", 0.62)], seen_at: "", disabled: false },
      { backend: "muse", windows: [], seen_at: "", disabled: false },
      { backend: "codex", windows: [], seen_at: "", disabled: true },
    ]);
    expect(chips).toEqual([
      { backend: "claude", disabled: false, windows: [{ window: "five_hour", pct: 62 }, { window: "seven_day", pct: 30 }] },
      { backend: "codex", disabled: true, windows: [] },
    ]);
  });
});

describe("middleView", () => {
  const view = (o: Partial<Parameters<typeof middleView>[0]>) => middleView({ loaded: true, folders: 0, tab: null, section: "folders", ...o });
  it("is the landing while the window has no folder, here or on a server", () => {
    expect(view({})).toBe("landing");
    expect(view({ tab: "setup" })).toBe("landing");
    expect(view({ folders: 1 })).toBe("home");
    expect(view({ loaded: false })).toBe("home"); // not read yet is not "none"
  });
  it("shows Settings on its Servers section, and once there is a folder", () => {
    expect(view({ tab: "setup", section: "servers" })).toBe("settings");
    expect(view({ tab: "setup", folders: 1 })).toBe("settings");
  });
  it("never covers an open tab, folder or not", () => {
    for (const tab of ["file", "browser", "chat", "tasks"]) {
      expect(view({ tab })).toBe("tab");
      expect(view({ tab, folders: 2 })).toBe("tab");
    }
  });
});

describe("Home's list against the rail's", () => {
  const listed = (items: NeedsAttentionItem[], total = items.length): ProjectTasks => ({ ...project("orch", []), needs_attention: { items, total } });

  it("uses the portfolio's list while /api/now has not answered, or answered without one", () => {
    const p = listed([item("T-1", "question")]);
    for (const n of [null, now()]) expect(needsAttention([{ project: p, now: n }]).map((i) => i.kind)).toEqual(["question"]);
  });

  it("lists a looping agent by the page's rules, and so not in Working", () => {
    const list = [{ project: project("orch", []), now: now({ working: [dispatch("T-1", { looping: true })] }) }];
    expect(needsAttention(list).map((i) => [i.kind, i.taskId])).toEqual([["looping", "T-1"]]);
    expect(workingNow(list)).toEqual([]);
  });

  it("keeps in Working a stalled or looping agent the cut list does not show", () => {
    const n = now({
      needs_attention: { items: [item("T-1", "stalled")], total: 2 },
      working: [dispatch("T-1", { stalled: true }), dispatch("T-2", { looping: true })],
    });
    expect(workingNow([{ project: project("orch", []), now: n }]).map((r) => r.taskId)).toEqual(["T-2"]);
  });

  it("counts what the server left out", () => {
    expect(attentionHidden([{ project: listed([item("A", "blocked")], 5), now: null }])).toBe(4);
    expect(attentionHidden([{ project: listed([item("A", "blocked")], 5), now: now({ needs_attention: answer([]) }) }])).toBe(0);
    expect(attentionHidden([{ project: project("orch", []), now: now() }])).toBe(0);
  });

  it("words a reason it does not know as other, above a budget wait", () => {
    const n = now({ needs_attention: answer([item("B", "budget_wait"), item("N", "brand_new" as AttentionReason), item("C", "ci_failing")]) });
    expect(needsAttention([{ project: project("orch", []), now: n }]).map((i) => i.kind)).toEqual(["ci", "other", "budget"]);
  });
});
