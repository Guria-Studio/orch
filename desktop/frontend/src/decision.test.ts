import { beforeEach, describe, expect, it } from "vitest";
import type { Task, TaskComment } from "./api";
import { clearDecisions, decide, nextStep, recordedDecision, shownDecision } from "./decision";

const task = (status: Task["status"], comments: TaskComment[] = [], more: Partial<Task> = {}): Task => ({
  id: "T1", phase: 1, title: "t", description: "", model: "", status, dependencies: [], files: [], last_updated: "", comments, ...more,
});
const block: TaskComment = { author: "orch", body: "needs ffmpeg", at: "2026-12-26T21:00:00Z" };
const by = (decision: string, body: string, via = "desktop", more: Partial<TaskComment> = {}): TaskComment => ({
  author: "operator", body, decision, via, at: "2026-12-26T22:50:00Z", ...more,
});
const dispatched: TaskComment = { author: "orch", body: "dispatched to claude/opus", at: "2026-12-26T22:51:00Z" };

beforeEach(clearDecisions);

describe("the decision a task's trail records", () => {
  it.each([
    ["unblocked", [block, by("unblocked", "todo")], "unblocked", ""],
    ["unblocked with a note", [block, by("unblocked", "the API is up")], "unblocked", "the API is up"],
    ["answered", [block, by("", "You asked: which? — the operator answered: the small one", "", { decision: undefined, kind: "operator_answer" }), by("answered", "answered by the operator")], "answered", "the small one"],
    ["sent back", [by("", "rename it", "", { decision: undefined, kind: "operator_note" }), by("sent_back", "sent back by the operator")], "sent_back", "rename it"],
    ["sent back by line comments", [by("sent_back", "Review comments:\n- a.go:3 rename", "desktop", { kind: "review_comments" })], "sent_back", "- a.go:3 rename"],
    ["allowed", [block, by("allowed", "Bash(ffmpeg:*)\nWebFetch", "desktop", { kind: "permissions_allowed" })], "allowed", "ffmpeg, WebFetch"],
    ["running again after it", [block, by("unblocked", "todo"), dispatched], "unblocked", ""],
  ])("%s", (_, comments, kind, note) => {
    expect(recordedDecision(task("todo", comments))).toMatchObject({ kind, note, mine: true });
  });

  it("is not yours when someone else or an agent decided", () => {
    expect(recordedDecision(task("todo", [by("unblocked", "todo", "cli")]))?.mine).toBe(false);
    expect(recordedDecision(task("todo", [by("unblocked", "todo", "mcp", { author: "claude" })]))?.mine).toBe(false);
  });

  it("ends at the task's next outcome, and a done task has none", () => {
    expect(recordedDecision(task("blocked", [by("unblocked", "todo"), dispatched, { author: "orch", body: "tests fail" }]))).toBeNull();
    expect(shownDecision(task("done", [by("approved", "accepted")]))).toBeNull();
  });

  // An orch older than the fields: the operator's words are what is left.
  it.each([
    [{ body: "answered by the operator" }, "todo", "answered"],
    [{ body: "todo" }, "todo", "unblocked"],
    [{ body: "the API is up" }, "todo", "unblocked"],
    [{ body: "sent back by the operator" }, "todo", "sent_back"],
    [{ body: "held by the operator" }, "blocked", "held"],
    [{ body: "E2E test change approved", kind: "e2e_approval" }, "todo", "approved_tests"],
    [{ body: "reset", author: "orch-reset" }, "todo", "todo"],
  ] as const)("reads %j of an older orch, without saying who", (c, status, kind) => {
    expect(recordedDecision(task(status, [block, { author: "operator", ...c }]))).toMatchObject({ kind, mine: false });
  });

  it("leaves an older orch's block reason alone", () => {
    expect(recordedDecision(task("blocked", [{ author: "operator", body: "wait for the API" }]))).toBeNull();
  });
});

describe("a decision just taken", () => {
  const url = "/p/app/api/task/T1";
  const blocked = task("blocked", [block]);

  it("shows at once, and goes away when the call fails", async () => {
    let fail = (_: Error) => {};
    const call = decide(url, blocked, "unblocked", "", () => new Promise<void>((_, reject) => (fail = reject)));
    expect(shownDecision(blocked, url)).toMatchObject({ kind: "unblocked", mine: true, status: "todo" });
    fail(new Error("no"));
    await expect(call).rejects.toThrow("no");
    expect(shownDecision(blocked, url)).toBeNull();
  });

  it("gives way to what the server recorded, still yours when the server does not say who", async () => {
    await decide(url, blocked, "unblocked", "", async () => {});
    const old = task("todo", [block, { author: "operator", body: "todo" }]);
    expect(shownDecision(old, url)).toMatchObject({ kind: "unblocked", mine: true });
    const moved = task("blocked", [block, by("unblocked", "todo"), { author: "orch", body: "tests fail" }]);
    expect(shownDecision(moved, url)).toBeNull();
  });
});

describe("what happens now", () => {
  const dep = { ...task("todo"), id: "T0" };
  it.each([
    [task("todo"), "todo", "live", "queued"],
    [task("todo"), "todo", "idle", "relaunch"],
    [task("todo", [], { dependencies: ["T0"] }), "todo", "live", "waiting"],
    [task("in-progress"), "in-progress", "live", "running"],
    [task("blocked"), "blocked", "live", "still_blocked"],
    [task("backlog"), "backlog", "idle", "backlog"],
  ] as const)("%#", (t, status, run, key) => {
    expect(nextStep(t, { kind: "unblocked", status }, [dep, t], { status: run })?.key).toBe(key);
  });

  it("says rules allowed during a run apply to the next attempt", () => {
    expect(nextStep(task("in-progress"), { kind: "allowed", status: "in-progress" }, [], undefined)?.key).toBe("next_attempt");
  });
});

describe("allow and try again", () => {
  it("the move that follows allowing rules is that same decision", () => {
    const moved: TaskComment = { author: "operator", body: "queued again with the permissions allowed", via: "desktop", at: "2026-12-26T22:50:01Z" };
    expect(recordedDecision(task("todo", [block, by("allowed", "Bash(ffmpeg:*)", "desktop", { kind: "allowed" }), moved]))).toMatchObject({ kind: "allowed", note: "ffmpeg" });
  });
});
