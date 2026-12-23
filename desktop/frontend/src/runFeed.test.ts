import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { buildFeed, runEvents, rowText, type RunEvent } from "./runFeed";
import { parseLog } from "./runLog";

afterEach(() => setLanguage("en"));

const run = { run_id: "r-2", started_at: "2026-12-22T15:40:00Z" };
const ev = (event_type: string, task_id: string, ts: string, extra: Record<string, unknown> = {}, backend = "claude", run_id = "r-2"): RunEvent => ({
  ts,
  task_id,
  event_type,
  backend,
  raw: { run_id, extra },
});
// The host's clock is this Mac's in these tests: offset 0 is UTC.
const feed = (events: RunEvent[], log: string) => buildFeed({ events, lines: parseLog(log), offsetMin: 0 });
const texts = (events: RunEvent[], log: string) => feed(events, log).map((r) => [r.tasks.join(","), rowText(r)]);

// The owner's screen, run 9a2c5b4c: the raw log the run panel used to show.
const ownerLog = [
  "estimate: ≈ 4 tasks · ≈ $4.45 (claude $4.45) · ≈ 7m with 8 slots (critical path 7m)",
  "2026/12/22 15:47:11 INFO not merging a dependency's branch: its PR is merged, so its work is in the base task=F1.3.T1 dep=F1.1.T3 pr=https://github.com/o/r/pull/4",
  "2026/12/22 15:47:13 INFO not merging a dependency's branch: its PR is merged, so its work is in the base task=F1.4.T1 dep=F1.1.T3 pr=https://github.com/o/r/pull/4",
  "2026/12/22 15:47:14 INFO not merging a dependency's branch: its PR is merged, so its work is in the base task=F1.5.T1 dep=F1.1.T3 pr=https://github.com/o/r/pull/4",
  '2026/12/22 15:49:48 WARN the CLI denied tool calls; `orch doctor` says how to allow them if the task needs them task=F1.3.T1 denied="Bash(cd /srv && cat a; grep b; ls)"',
  "2026/12/22 15:49:53 INFO waiting on CI task=F1.3.T1",
].join("\n");

describe("runEvents: the run's own events", () => {
  it("keeps the events of the run by run_id, oldest first", () => {
    const list = [ev("dispatch", "A", "2026-12-22T15:41:00Z"), ev("dispatch", "B", "2026-12-22T15:30:00Z", {}, "claude", "r-1"), ev("success", "A", "2026-12-22T15:40:30Z")];
    expect(runEvents(list, run).map((e) => e.ts)).toEqual(["2026-12-22T15:40:30Z", "2026-12-22T15:41:00Z"]);
  });

  it("falls back to the start time for an event with no run_id", () => {
    const list = [ev("dispatch", "A", "2026-12-22T15:41:00Z", {}, "claude", ""), ev("dispatch", "B", "2026-12-22T15:30:00Z", {}, "claude", "")];
    expect(runEvents(list, run).map((e) => e.task_id)).toEqual(["A"]);
  });

  it("is empty with no run", () => {
    expect(runEvents([ev("dispatch", "A", "2026-12-22T15:41:00Z")], null)).toEqual([]);
  });
});

describe("buildFeed: the owner's run", () => {
  it("groups the repeats, translates, and drops the estimate line", () => {
    expect(texts([], ownerLog)).toEqual([
      ["F1.3.T1,F1.4.T1,F1.5.T1", "3 tasks: dependency F1.1.T3 is already merged"],
      ["F1.3.T1", "The CLI denied tool calls; `orch doctor` says how to allow them"],
      ["F1.3.T1", "PR opened; waiting on CI"],
    ]);
  });

  it("puts the denied calls in the row's detail and makes it stand out", () => {
    const denied = feed([], ownerLog)[1];
    expect(denied).toMatchObject({ severity: "warn", detail: "Bash(cd /srv && cat a; grep b; ls)" });
  });

  it("says it in Portuguese", () => {
    setLanguage("pt");
    expect(texts([], ownerLog).map((x) => x[1])).toEqual([
      "3 tarefas: a dependência F1.1.T3 já está mesclada",
      "O CLI negou chamadas de ferramentas; `orch doctor` explica como permiti-las",
      "PR aberto; aguardando a CI",
    ]);
  });

  it("says it in Spanish", () => {
    setLanguage("es");
    expect(texts([], ownerLog)[0][1]).toBe("3 tareas: la dependencia F1.1.T3 ya está fusionada");
  });

  it("interleaves the run's events with the log by time", () => {
    const events = [
      ev("dispatch", "F1.3.T1", "2026-12-22T15:47:10Z", { cli_model: "claude-sonnet-4-6", attempt: 1 }),
      ev("success", "F1.3.T1", "2026-12-22T15:49:47Z", { cost_usd: 0.42, duration_s: 157, permission_denials: ["Bash(cd /srv && cat a; grep b; ls)"] }),
      ev("pr_created", "F1.3.T1", "2026-12-22T15:49:52Z", { pr_url: "https://github.com/o/r/pull/9" }),
    ];
    expect(texts(events, ownerLog)).toEqual([
      ["F1.3.T1", "Started on claude-sonnet-4-6"],
      ["F1.3.T1,F1.4.T1,F1.5.T1", "3 tasks: dependency F1.1.T3 is already merged"],
      ["F1.3.T1", "Finished"],
      // The event's denials stand for the log's line, and pr_created for "waiting on CI": no doubles.
      ["F1.3.T1", "The CLI denied tool calls; `orch doctor` says how to allow them"],
      ["F1.3.T1", "PR opened; waiting on CI"],
    ]);
    const rows = feed(events, ownerLog);
    expect(rows.filter((r) => r.kind === "denied").map((r) => r.source)).toEqual(["event"]);
    expect(rows.filter((r) => r.kind === "ci_wait").map((r) => r.detail)).toEqual(["https://github.com/o/r/pull/9"]);
  });

  it("keeps a log line an event of another task does not cover", () => {
    const events = [ev("pr_created", "F9.T1", "2026-12-22T15:49:52Z")];
    // Kept, and next to the event saying the same of another task: one row for both.
    expect(feed(events, ownerLog).filter((r) => r.kind === "ci_wait").map((r) => [r.tasks, r.count])).toEqual([[["F9.T1", "F1.3.T1"], 2]]);
  });
});

describe("buildFeed: events", () => {
  it("a retry dispatch names its attempt", () => {
    expect(texts([ev("dispatch", "T", "2026-12-22T15:41:00Z", { cli_model: "gpt-5", attempt: 2 })], "")).toEqual([["T", "Attempt 2 started on gpt-5"]]);
  });

  it("a finished attempt shows its time and cost", () => {
    const [r] = feed([ev("success", "T", "2026-12-22T15:41:00Z", { cost_usd: 0.4, duration_s: 125 })], "");
    expect(r).toMatchObject({ severity: "ok", detail: "2m 5s · $0.40" });
  });

  it("a failure is an error with its reason", () => {
    const [r] = feed([ev("fail", "T", "2026-12-22T15:41:00Z", { reason: "exit 1: boom" })], "");
    expect([r.severity, rowText(r), r.detail]).toEqual(["err", "Failed", "exit 1: boom"]);
  });

  it("budget waits name the provider and group across tasks", () => {
    const rows = feed([ev("budget_skip", "A", "2026-12-22T15:41:00Z"), ev("budget_skip", "B", "2026-12-22T15:41:01Z")], "");
    expect(rows.map((r) => [r.tasks, rowText(r), r.count, r.severity])).toEqual([[["A", "B"], "Waiting for claude's budget", 2, "warn"]]);
  });

  it("says the agent finished when its work goes into the verify", () => {
    const rows = feed([ev("verify_started", "T", "2026-12-22T15:41:00Z", { attempt: 1, agent_duration_s: 72 })], "");
    expect(rows.map((r) => [rowText(r), r.severity])).toEqual([["The agent finished; the local verify started", "info"]]);
  });

  it("an event type it does not know still shows, in its own words", () => {
    expect(texts([ev("brand_new_thing", "T", "2026-12-22T15:41:00Z")], "")).toEqual([["T", "brand new thing"]]);
  });

  it("does not group repeats that are not next to each other", () => {
    const events = [ev("budget_skip", "A", "2026-12-22T15:41:00Z"), ev("dispatch", "C", "2026-12-22T15:41:01Z"), ev("budget_skip", "B", "2026-12-22T15:41:02Z")];
    expect(feed(events, "").map((r) => r.count)).toEqual([1, 1, 1]);
  });
});

describe("buildFeed: lines it has no words for", () => {
  it("a slog line keeps its message and its attributes, readably, without the date and level", () => {
    const rows = feed([], '2026/12/22 15:50:00 WARN reading CI status failed; will retry next poll task=T-7 err="gh: 502 Bad Gateway"');
    expect(rows.map((r) => [r.tasks, rowText(r), r.detail, r.severity])).toEqual([[["T-7"], "reading CI status failed; will retry next poll", 'err=gh: 502 Bad Gateway', "warn"]]);
  });

  it("an ERROR line is an error", () => {
    expect(feed([], "2026/12/22 15:50:00 ERROR mark done failed task=T err=locked")[0].severity).toBe("err");
  });

  it("a plain text line shows as it is", () => {
    const rows = feed([], "note: this repository has no git remote — each task's work stays on its local orch/<task-id> branch");
    expect(rows.map((r) => [rowText(r), r.severity])).toEqual([["note: this repository has no git remote — each task's work stays on its local orch/<task-id> branch", "muted"]]);
  });

  it("the same unknown line for several tasks in a row is one row", () => {
    const log = ["2026/12/22 15:50:00 WARN something odd task=A why=x", "2026/12/22 15:50:01 WARN something odd task=B why=x"].join("\n");
    expect(feed([], log).map((r) => [r.tasks, r.count])).toEqual([[["A", "B"], 2]]);
  });

  it("the same line for one task twice is one row counted twice", () => {
    const log = ["2026/12/22 15:50:00 WARN something odd task=A", "2026/12/22 15:50:01 WARN something odd task=A"].join("\n");
    expect(feed([], log).map((r) => [r.tasks, r.count])).toEqual([[["A"], 2]]);
  });

  it("an untimed line stays after the line before it", () => {
    const log = ["2026/12/22 15:50:00 INFO waiting on CI tasks=2", "  continued", "2026/12/22 15:52:00 WARN orch run has made no progress"].join("\n");
    const events = [ev("dispatch", "X", "2026-12-22T15:51:00Z", { cli_model: "m" })];
    expect(texts(events, log).map((x) => x[1])).toEqual(["Waiting on CI for 2 tasks", "continued", "Started on m", "orch run has made no progress"]);
  });
});
