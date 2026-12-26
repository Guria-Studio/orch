import { describe, expect, it } from "vitest";
import type { Task } from "./api";
import { away, EVENTS_LIMIT } from "./away";
import type { RunEvent } from "./runFeed";

const since = Date.parse("2026-12-26T12:00:00Z");
const after = "2026-12-26T12:30:00Z";
const later = "2026-12-26T12:40:00+00:00";
const before = "2026-12-26T11:59:00+00:00";

const task = (id: string, status: Task["status"]) => ({ id, status }) as Task;
const ev = (event_type: string, task_id: string, ts = after, extra?: Record<string, unknown>): RunEvent => ({ ts, task_id, event_type, raw: { extra } });
const nothing = { done: [], handed: [], blocked: [], servers: [], capped: false, end: null, partial: false };

describe("away", () => {
  it("has nothing to say with no rows", () => {
    expect(away([], [task("A", "done"), task("B", "blocked")], since)).toEqual(nothing);
  });

  it.each(["success", "ci_success", "ci_no_checks", "pr_merged", "pr_auto_merged", "queue_merged", "merged_locally", "salvage_accepted"])("counts a done task finished by %s", (type) => {
    expect(away([ev(type, "A")], [task("A", "done")], since).done).toEqual(["A"]);
  });

  it("does not count as finished a success still waiting on CI, a task that is not done now, or a done one with no finishing row", () => {
    const tasks = [task("A", "in-progress"), task("B", "todo"), task("C", "done")];
    expect(away([ev("success", "A"), ev("pr_merged", "B"), ev("task_edited", "C"), ev("success", "gone")], tasks, since).done).toEqual([]);
  });

  it("counts a hand-over, not the third-attempt escalation nor a row with no cause", () => {
    const rows = [
      ev("escalate", "A", after, { cause: "stalled" }),
      ev("escalate", "B", after, { cause: "attempt" }),
      ev("escalate", "C", after, { to_route: "claude/sonnet" }),
      ev("escalate", "D", after, { cause: "a_newer_cause" }),
      ev("escalate", "E"),
    ];
    expect(away(rows, [], since).handed).toEqual(["A", "D"]);
  });

  it("counts a task blocked now that has any row after since", () => {
    const tasks = [task("A", "blocked"), task("B", "blocked"), task("C", "todo")];
    expect(away([ev("dispatch", "A"), ev("block", "B", before), ev("block", "C")], tasks, since).blocked).toEqual(["A"]);
  });

  it("ignores rows at or before since, and rows whose time does not parse", () => {
    const rows = [
      ev("success", "A", before),
      ev("success", "A", "2026-12-26T12:00:00+00:00"),
      ev("success", "A", "yesterday"),
      ev("escalate", "A", before, { cause: "ci" }),
      ev("route_paused", "A", before, { server: "http://h:1" }),
      ev("handover_capped", "A", ""),
      ev("run_ended", "-", before, { reason: "finished" }),
    ];
    expect(away(rows, [task("A", "done")], since)).toEqual(nothing);
  });

  it("names each task once, in the order it first happened", () => {
    const rows = [ev("pr_merged", "A", later), ev("success", "B"), ev("success", "A"), ev("ci_success", "A", later), ev("escalate", "C", after, { cause: "ci" }), ev("escalate", "C", later, { cause: "verify" })];
    const got = away(rows, [task("A", "done"), task("B", "done")], since);
    expect(got.done).toEqual(["B", "A"]);
    expect(got.handed).toEqual(["C"]);
  });

  it("can name one task in two kinds", () => {
    const got = away([ev("escalate", "A", after, { cause: "timeout" }), ev("success", "A", later)], [task("A", "done")], since);
    expect([got.handed, got.done]).toEqual([["A"], ["A"]]);
  });

  it("says of each server whether it is still down, by its latest row", () => {
    const rows = [
      ev("route_resumed", "A", later, { server: "http://a:1" }),
      ev("route_paused", "A", after, { server: "http://a:1" }),
      ev("route_paused", "B", later, { server: "http://b:2" }),
      ev("route_resumed", "B", after, { server: "http://b:2" }),
      ev("route_resumed", "C", after, { server: "http://c:3" }),
      ev("route_paused", "D", after),
    ];
    expect(away(rows, [], since).servers).toEqual([
      { server: "http://a:1", back: true },
      { server: "http://b:2", back: false },
      { server: "http://c:3", back: true },
    ]);
  });

  it("says the cap was reached and how the latest run ended", () => {
    const rows = [ev("run_ended", "-", later, { reason: "stuck" }), ev("handover_capped", "A"), ev("run_ended", "-", after, { reason: "finished" })];
    const got = away(rows, [], since);
    expect(got.capped).toBe(true);
    expect(got.end).toEqual({ reason: "stuck" });
  });

  it("says when a full reading does not reach back to since", () => {
    const rows = (oldest: string) => [ev("dispatch", "A", oldest), ...Array.from({ length: EVENTS_LIMIT - 1 }, () => ev("dispatch", "A"))];
    expect(EVENTS_LIMIT).toBe(1000);
    expect(away(rows(later), [], since).partial).toBe(true);
    expect(away(rows(before), [], since).partial).toBe(false);
    expect(away(rows("2026-12-26T12:00:00+00:00"), [], since).partial).toBe(false);
    expect(away(rows("garbage"), [], since).partial).toBe(true);
    expect(away([ev("dispatch", "A", later)], [], since).partial).toBe(false);
  });
});
