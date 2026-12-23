import { afterEach, describe, expect, it } from "vitest";
import type { Task, TaskStatus } from "./api";
import { filterTasks, visibleColumns } from "./board";
import { setLanguage } from "./i18n";
import { awaitingCI, blockedLine, delivery, denials } from "./taskCard";

afterEach(() => setLanguage("en"));

const task = (id: string, status: TaskStatus, more: Partial<Task> = {}): Task => ({
  id, phase: 1, title: id, description: "", model: "", status, dependencies: [], files: [], last_updated: "", ...more,
});
const pr = "https://github.com/o/r/pull/7";

// What happens to a task's work after its agent exits, as its card says it:
// the run log's "waiting on CI" is a done task whose PR's checks are still
// pending, which looked finished.
describe("delivery", () => {
  it("names the PR's CI as the card shows it", () => {
    expect(delivery(task("a", "done", { pr_url: pr, ci_status: "pending" }))).toBe("ci_pending");
    expect(delivery(task("a", "in-progress", { pr_url: pr, ci_status: "pending" }))).toBe("ci_pending");
    expect(delivery(task("a", "todo", { pr_url: pr, ci_status: "failure" }))).toBe("ci_failure");
    expect(delivery(task("a", "blocked", { pr_url: pr, ci_status: "failure" }))).toBe("ci_failure");
    expect(delivery(task("a", "done", { pr_url: pr, ci_status: "success" }))).toBe("ci_success");
    expect(delivery(task("a", "done", { merged_locally: true }))).toBe("merged_locally");
  });

  it("says nothing with no PR, a skipped CI, or a failure the task is past", () => {
    expect(delivery(task("a", "done"))).toBeNull();
    expect(delivery(task("a", "done", { pr_url: pr, ci_status: "skipped" }))).toBeNull();
    expect(delivery(task("a", "done", { pr_url: pr, ci_status: "failure" }))).toBeNull();
    expect(delivery(task("a", "todo", { pr_url: pr, ci_status: "success" }))).toBeNull();
  });

  it("a done task waiting on CI is not finished", () => {
    expect(awaitingCI(task("a", "done", { pr_url: pr, ci_status: "pending" }))).toBe(true);
    expect(awaitingCI(task("a", "done", { pr_url: pr, ci_status: "success" }))).toBe(false);
    expect(awaitingCI(task("a", "in-progress", { pr_url: pr, ci_status: "pending" }))).toBe(false);
  });
});

describe("blockedLine", () => {
  it("is the block reason's first line, and the whole reason for the hover", () => {
    const t = task("a", "blocked", {
      comments: [
        { author: "orch", body: "verify failed after 2 attempts\n- `a.go:3` **nil map**", kind: "block" },
        { author: "me", body: "looking into it", kind: "operator_note" },
      ],
    });
    expect(blockedLine(t)).toEqual({ line: "verify failed after 2 attempts", full: "verify failed after 2 attempts\n- `a.go:3` **nil map**" });
  });

  it("is nothing for a task that is not blocked, or blocked with no reason", () => {
    expect(blockedLine(task("a", "todo", { comments: [{ body: "x" }] }))).toBeNull();
    expect(blockedLine(task("a", "blocked"))).toBeNull();
  });
});

describe("denials", () => {
  it("the calls refused, and whether Allow… can write claude's rules", () => {
    const calls = ["Bash(cd x && cat y)", "WebFetch"];
    expect(denials(task("a", "done", { permission_denials: { backend: "claude", calls, at: "" } }))).toEqual({ backend: "claude", calls, canAllow: true });
    expect(denials(task("a", "done", { permission_denials: { backend: "agy", calls, at: "" } }))).toEqual({ backend: "agy", calls, canAllow: false });
    expect(denials(task("a", "done"))).toBeNull();
    expect(denials(task("a", "done", { permission_denials: { backend: "claude", calls: [], at: "" } }))).toBeNull();
  });
});

describe("the list and the kanban", () => {
  it("keeps a done task waiting on CI in the list without Show done", () => {
    const ts = [task("a", "done"), task("b", "done", { pr_url: pr, ci_status: "pending" }), task("c", "todo")];
    expect(filterTasks(ts, "", false).map((t) => t.id).sort()).toEqual(["b", "c"]);
  });

  it("leaves the empty columns out, in the board's order", () => {
    expect(visibleColumns([task("a", "done"), task("b", "todo"), task("c", "todo")]).map((c) => c.status)).toEqual(["todo", "done"]);
    expect(visibleColumns([task("a", "blocked"), task("b", "backlog")]).map((c) => c.status)).toEqual(["backlog", "blocked"]);
  });
});
