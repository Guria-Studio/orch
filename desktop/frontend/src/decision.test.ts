import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Task, TaskComment } from "./api";
import { clearDecisions, decide, decisionText, nextStep, recordedDecision, shownDecision } from "./decision";
import { t as tr } from "./i18n";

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
    const old = task("todo", [block, { author: "operator", body: "todo", at: "2026-12-26T22:00:00Z" }]);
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

const url = "/p/app/api/task/T1";
const record = (decision: string, body: string, via = "desktop") => by(decision, body, via, { kind: "operator_decision" });
const note = (body: string): TaskComment => ({ author: "operator", body, kind: "operator_note" });
const engine = (body: string): TaskComment => ({ author: "orch", body });

describe("a stop, hold or send back of a running task", () => {
  const earlier = [block, by("unblocked", "todo"), dispatched];

  it.each([
    ["held", "blocked", [note("wait"), record("held", "wait"), engine("held by the operator")], "wait"],
    ["held, with no note", "blocked", [record("held", "held"), engine("held by the operator")], ""],
    ["stopped", "in-progress", [record("stopped", "stopped"), engine("stopped by the operator; dispatching it again"), dispatched], ""],
    ["sent back", "todo", [note("rename it"), note("sent back by the operator"), record("sent_back", "rename it"), engine("stopped by the operator; dispatching it again")], "rename it"],
    ["held, the record written after the run acted", "blocked", [engine("held by the operator"), record("held", "held")], ""],
  ] as const)("is %s, past the engine's own note", (name, status, since, said) => {
    expect(recordedDecision(task(status, [...earlier, ...since]))).toMatchObject({ kind: name.split(",")[0].replace(" ", "_"), note: said });
  });

  it("shows no older decision once an orch that recorded nothing has stopped it", () => {
    expect(recordedDecision(task("blocked", [...earlier, note("wait"), engine("held by the operator")]))).toBeNull();
  });

  it("sent back with no run keeps the note", () => {
    expect(recordedDecision(task("todo", [note("rename it"), note("sent back by the operator"), by("sent_back", "stopped by the operator")]))?.note).toBe("rename it");
  });
});

describe("a merge that was only queued", () => {
  const queued = [block, record("merge_queued", "https://github.com/o/r/pull/7")];

  it("says so on a task the database calls done, and never that it is done", () => {
    const d = shownDecision(task("done", queued));
    expect(d).toMatchObject({ kind: "merge_queued" });
    expect(nextStep(task("done", queued), d!, [], null)?.key).toBe("merge_queued");
  });

  it("is what an approve becomes when the server says it queued", async () => {
    const done = task("done", [block]);
    await decide(url, done, "approved", "", async () => "queued", () => "merge_queued");
    expect(shownDecision(done, url)).toMatchObject({ kind: "merge_queued" });
  });

  it("ends once the merge is recorded", () => {
    expect(shownDecision(task("done", [...queued, engine("PR merged: u")]))).toBeNull();
  });

  it("an approve on its way claims no next step", async () => {
    const t1 = task("blocked", [block]);
    await decide(url, t1, "approved", "", async () => {});
    expect(nextStep(t1, shownDecision(t1, url)!, [], null)).toBeNull();
  });
});

describe("whose decision it is", () => {
  const blocked = task("blocked", [block]);

  it("stops being this window's once another one of the same kind comes", async () => {
    await decide(url, blocked, "unblocked", "", async () => {});
    const served = [block, by("unblocked", "todo", "desktop")];
    expect(shownDecision(task("todo", served), url)?.mine).toBe(true);
    const later = [...served, engine("tests fail"), by("unblocked", "todo", "cli", { at: "2026-12-26T23:00:00Z" })];
    expect(shownDecision(task("todo", later), url)?.mine).toBe(false);
  });

  it("is the server's to say when it says", async () => {
    await decide(url, blocked, "unblocked", "", async () => {});
    expect(shownDecision(task("todo", [block, by("unblocked", "todo", "cli")]), url)?.mine).toBe(false);
  });

  it("does not claim an older orch's next one", async () => {
    await decide(url, blocked, "unblocked", "", async () => {});
    const served = [block, { author: "operator", body: "todo", at: "2026-12-26T22:00:00Z" }];
    expect(shownDecision(task("todo", served), url)?.mine).toBe(true);
    const later = [...served, engine("tests fail"), { author: "operator", body: "todo", at: "2026-12-26T23:00:00Z" }];
    expect(shownDecision(task("todo", later), url)?.mine).toBe(false);
  });

  it("is an agent's, never a person's, over MCP", () => {
    const d = shownDecision(task("todo", [block, by("unblocked", "todo", "mcp", { author: "agent" })]))!;
    expect(d).toMatchObject({ agent: true, mine: false });
    expect(decisionText(tr, d, null).line).toMatch(/^An agent unblocked it/);
  });

  it("is not read off an agent's `orch task set`", () => {
    expect(recordedDecision(task("todo", [block, { author: "agent", body: "manual set via orch task set" }]))).toBeNull();
  });
});

describe("when it was decided", () => {
  const at = (when: string) => decisionText(tr, { kind: "unblocked", note: "", at: when, via: "", mine: true, agent: false, status: "todo" }, null).line;

  // A fixed clock: the runner's own day and zone decide nothing.
  it.each([
    ["the same day", "2026-12-26T23:00:00", "2026-12-26T09:05:00", /^You unblocked it · 09:05$/],
    ["across midnight", "2026-12-27T00:01:00", "2026-12-26T23:59:00", /^You unblocked it · Dec 26,? 23:59$/],
  ])("is the time on %s, with the date once it is another day", (_, now, when, line) => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date(now));
    expect(at(when)).toMatch(line);
    vi.useRealTimers();
  });
});

// The poller does not watch a queued merge, so its words must not go stale.
it("says of a queued merge only what stays true after the forge merges it", () => {
  const d = { kind: "merge_queued", note: "", at: "", via: "desktop", mine: true, agent: false, status: "done" } as const;
  expect(decisionText(tr, d, { key: "merge_queued" }).next).toBe("Merge queued; it merges when its checks pass");
});
