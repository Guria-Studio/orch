import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { boardMark, buildFeed, deniedTasks, failedTasks, runEvents, rowText, type RunEvent } from "./runFeed";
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
      ["F1.3.T1", "Agent finished"],
      // The event's denials stand for the log's line, and pr_created for "waiting on CI": no doubles.
      ["F1.3.T1", "had 1 denied call"],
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

describe("buildFeed: the fields the engine writes", () => {
  const at = "2026-12-22T15:41:00Z";
  const one = (type: string, extra: Record<string, unknown> = {}, task = "T", backend = "claude") => {
    const [r] = feed([ev(type, task, at, extra, backend)], "");
    return r;
  };
  const clock = (iso: string) => new Intl.DateTimeFormat("en-US", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(new Date(iso));
  const said = (r: ReturnType<typeof one>) => [rowText(r), r.detail];

  it("an escalation shows the routes", () => {
    expect(one("escalate", { from_route: "claude/sonnet", to_route: "claude/opus" }).detail).toBe("claude/sonnet → claude/opus");
    expect(one("escalate", { to_route: "claude/opus" }).detail).toBe("→ claude/opus");
    expect(one("escalate").detail).toBeUndefined();
  });

  it("a CI retry shows its attempt", () => {
    expect(said(one("ci_failure_retry", { attempt: 2, pr_url: "u" }))).toEqual(["CI failed; sent back to the agent (retry 2)", undefined]);
    expect(rowText(one("ci_failure_retry"))).toBe("CI failed; sent back to the agent");
  });

  it("a conflict says whether the agent got it back, with its reason", () => {
    expect(said(one("ci_conflict_retry", { agent: true, reason: "conflicts in a.go; sent to the agent" }))).toEqual([
      "The PR conflicts with its base; sent back to the agent",
      "conflicts in a.go; sent to the agent",
    ]);
    expect(said(one("ci_conflict_retry", { agent: false, reason: "merged main cleanly and pushed" }))).toEqual([
      "orch brought the PR up to date with its base",
      "merged main cleanly and pushed",
    ]);
  });

  it("a stalled agent and a reconciled dispatch give their reason", () => {
    expect(one("agent_stalled", { reason: "its log has been silent for 10m0s" }).detail).toBe("its log has been silent for 10m0s");
    expect(one("reconciled", { reason: "process is gone", pid: 4 }).detail).toBe("process is gone");
  });

  it("a type with one field for it does not fall back to another", () => {
    expect(one("fail", { error: "no" }).detail).toBeUndefined();
    expect(one("pr_auto_merge_failed", { error: "not mergeable" }).detail).toBe("not mergeable");
    expect(one("model_mismatch", { detail: "asked opus, ran sonnet" }).detail).toBe("asked opus, ran sonnet");
    expect(one("brand_new_thing", { error: "e" }).detail).toBe("e");
  });

  it("a pause has no chip and says when the first provider is back", () => {
    const r = one("budget_pause", { reset_at: "2026-12-22T16:00:00Z", wait_seconds: 1140 }, "-", "all");
    expect(r.tasks).toEqual([]);
    expect(rowText(r)).toBe(`Every provider is out of budget; the first one is back at ${clock("2026-12-22T16:00:00Z")}`);
    expect(rowText(one("budget_pause", {}, "-", "all"))).toBe("Every provider is out of budget; waiting for one to reset");
  });

  it("a reset on another day names the day", () => {
    expect(rowText(one("budget_pause", { reset_at: "2026-12-26T16:00:00Z" }, "-", "all"))).toContain("Dec 26");
  });

  it("a deferred task says when its provider is back", () => {
    expect(rowText(one("budget_skip", { reset_at: "2026-12-22T16:00:00Z" }))).toBe(`Waiting for claude's budget, back at ${clock("2026-12-22T16:00:00Z")}`);
    expect(rowText(one("budget_skip", { reset_at: "" }))).toBe("Waiting for claude's budget");
  });

  it("the end of a wait says how long it took", () => {
    expect(rowText(one("budget_resumed", { waited_s: 125 }, "-", "all"))).toBe("The wait for budget is over after 2m 5s");
    expect(rowText(one("budget_resumed", {}, "-", "all"))).toBe("The wait for budget is over");
  });

  it("the run's end has words per reason, its detail and no chip", () => {
    const rows = ["finished", "stopped", "stuck", "failed", "new_one"].map((reason) => one("run_ended", { reason, detail: reason === "finished" ? "" : "why" }, "?", ""));
    expect(rows.map((r) => [rowText(r), r.severity, r.detail, r.tasks.length])).toEqual([
      ["The run finished", "ok", undefined, 0],
      ["The run was stopped", "warn", "why", 0],
      ["The run is stuck", "err", "why", 0],
      ["The run failed", "err", "why", 0],
      ["The run ended", "info", "why", 0],
    ]);
  });

  it("gives words to the types that showed as raw names", () => {
    expect(said(one("id_spoof_detected", { reason: "called task-finish.sh 'B-9'" }))).toEqual(["It reported another task's id; the result is not trusted", "called task-finish.sh 'B-9'"]);
    const alert = one("budget_alert", { level: "near", pct_of_cap: 82.4 }, "budget:claude");
    expect([...said(alert), alert.tasks]).toEqual(["claude is close to its budget cap", "82%", []]);
    expect(rowText(one("budget_alert", { level: "capped" }, "budget:claude"))).toBe("claude is out of budget");
    expect(said(one("spec_ref_warning", { problem: "file_missing", file: "specs/a.md" }))).toEqual(["Its spec file is missing", "specs/a.md"]);
    expect(said(one("spec_ref_warning", { problem: "anchor_missing", file: "specs/a.md" }))).toEqual(["Its spec file has no heading for the task", "specs/a.md"]);
    expect(said(one("e2e_report", { passed: 3, failed: 1 }))).toEqual(["E2E tests: 3 passed, 1 failed", undefined]);
    expect(rowText(one("e2e_report"))).toBe("The E2E tests reported");
    expect(said(one("salvage_accepted", { from: "orch/T-old" }))).toEqual(["Work from an earlier attempt was accepted", "orch/T-old"]);
    expect(said(one("task_added", { source: "cli" }))).toEqual(["Task added", "cli"]);
    expect(said(one("task_edited", { source: "cli", fields: ["model", "title"] }))).toEqual(["Task edited", "model, title"]);
    expect(said(one("knowledge_edited", { action: "add", lesson: "L-1" }, "?"))).toEqual(["A project lesson changed", "add L-1"]);
    expect(said(one("knowledge_used", { lessons: ["L-1", "L-2"] }))).toEqual(["Its prompt carried project lessons", "L-1, L-2"]);
  });

  it("reads denied calls on an outcome only", () => {
    expect(feed([ev("operator_stop", "T", at, { permission_denials: ["Bash(x)"] })], "").map((r) => r.kind)).toEqual(["operator_stop", "denied"]);
    expect(feed([ev("block", "T", at, { permission_denials: ["Bash(x)"] })], "").map((r) => r.kind)).toEqual(["block"]);
  });
});

describe("buildFeed: one row for a wait", () => {
  const line = '2026/12/22 15:41:00 INFO every provider is capped; waiting for the window to reset sleeping=30s resets_at=2026-12-22T16:00:00Z';
  const pause = ev("budget_pause", "-", "2026-12-22T15:41:00Z", { reset_at: "2026-12-22T16:00:00Z" }, "all");

  it("the log line and the event give one row", () => {
    expect(feed([pause], line).map((r) => [r.kind, r.source])).toEqual([["budget_pause", "event"]]);
  });

  it("the log line alone still gives one, in the same words", () => {
    const rows = feed([], line);
    expect(rows.map((r) => [r.kind, r.severity, r.tasks])).toEqual([["budget_pause", "warn", []]]);
    expect(rowText(rows[0])).toBe(rowText(feed([pause], "")[0]));
  });

  it("an event naming a task does not cover a line naming none", () => {
    const events = [ev("pr_created", "F9.T1", "2026-12-22T15:41:00Z")];
    expect(feed(events, "2026/12/22 15:42:00 WARN auto-merge failed; the PR is green and still open").map((r) => r.source)).toEqual(["event", "log"]);
  });
});

describe("buildFeed: the words that depend on how it happened", () => {
  const at = "2026-12-22T15:41:00Z";
  const one = (type: string, extra: Record<string, unknown>) => feed([ev(type, "T", at, extra)], "")[0];

  it("a local conflict speaks of no PR, a failed verify of a clean merge", () => {
    expect(rowText(one("ci_conflict_retry", { agent: true, local: true }))).toBe("It conflicts with its base; sent back to the agent");
    expect(rowText(one("ci_conflict_retry", { agent: true, verify_failed: true }))).toBe("Its base merged cleanly but the local verify failed; sent back to the agent");
  });

  it("only a near alert shows the percent", () => {
    expect(one("budget_alert", { level: "capped", pct_of_cap: 12 }).detail).toBeUndefined();
  });

  it("a wait that is no duration still makes a sentence", () => {
    expect(rowText(one("budget_resumed", { waited_s: -3 }))).toBe("The wait for budget is over");
  });

  it.each([
    ["es", ["a las"]],
    ["pt", ["às"]],
  ] as const)("a reset on another day reads well in %s", (lang, wrong) => {
    setLanguage(lang);
    for (const type of ["budget_pause", "budget_skip"]) {
      const text = rowText(one(type, { reset_at: "2026-12-26T16:00:00Z" }));
      expect(text).toContain("26");
      expect(text).not.toContain(wrong[0]);
    }
  });

  it("a looping agent is one row, and its log line alone says so", () => {
    const line = "2026/12/22 15:41:00 WARN the agent may be stuck: it made the same call 5 times in its last 8: Bash ls; pwd; `orch task stop --id ID` ends the attempt task=T";
    const loop = ev("agent_looping", "T", at, { call: "Bash ls; pwd" });
    expect(feed([loop], line).map((r) => [r.kind, r.source])).toEqual([["agent_looping", "event"]]);
    const [alone] = feed([], line);
    expect([alone.kind, rowText(alone), alone.detail]).toEqual(["agent_looping", "The agent seems to repeat itself", "it made the same call 5 times in its last 8: Bash ls; pwd"]);
  });

  it("a repeated call that may be ordinary work is no warning, in the event and in its log line", () => {
    const line = "2026/12/22 15:41:00 INFO the agent repeats a call, which may be ordinary work: it made the same call 5 times in its last 20: Edit a.go task=T";
    const edits = ev("agent_looping", "T", at, { call: "Edit a.go", vague: true });
    const words = "The agent repeats a call; it may be ordinary work";
    expect(feed([edits], line).map((r) => [r.source, r.severity, rowText(r), r.detail])).toEqual([["event", "info", words, "Edit a.go"]]);
    expect(feed([], line).map((r) => [r.kind, r.severity, rowText(r), r.detail])).toEqual([["agent_looping", "info", words, "it made the same call 5 times in its last 20: Edit a.go"]]);
  });

  it("an agent that moves again is one row, after a silence or a loop", () => {
    const why = "it no longer repeats the same call: Bash make test";
    const line = `2026/12/22 15:41:00 INFO the agent is moving again: ${why} task=T`;
    expect(feed([ev("agent_resumed", "T", at, { reason: why })], line).map((r) => [r.source, rowText(r), r.detail])).toEqual([["event", "The agent is moving again", why]]);
    expect(feed([], line).map((r) => [r.kind, rowText(r), r.detail])).toEqual([["agent_resumed", "The agent is moving again", why]]);
    expect(one("agent_resumed", { silent_s: 720 }).detail).toBeUndefined();
  });
});

describe("buildFeed: failures and hand-overs", () => {
  const at = "2026-12-22T15:41:00Z";
  const one = (type: string, extra: Record<string, unknown> = {}) => feed([ev(type, "T", at, extra)], "")[0];
  const routes = { from_route: "pi/qwen-local", to_route: "claude/sonnet" };

  it.each([
    ["verify", "Handed over: checks kept failing", "Traspasada: las comprobaciones siguieron fallando", "Repassada: as verificações continuaram falhando"],
    ["failed", "Handed over: the agent kept failing", "Traspasada: el agente siguió fallando", "Repassada: o agente continuou falhando"],
    ["timeout", "Handed over: out of time", "Traspasada: se acabó el tiempo", "Repassada: o tempo acabou"],
    ["stalled", "Cut: silent agent, handed over", "Cortada: agente en silencio, traspasada", "Cortada: agente em silêncio, repassada"],
    ["looping", "Cut: repeating itself, handed over", "Cortada: en bucle, traspasada", "Cortada: em loop, repassada"],
    ["ci", "Handed over: CI kept failing", "Traspasada: la CI siguió fallando", "Repassada: a CI continuou falhando"],
  ])("an escalation for %s says why, with the routes", (cause, en, es, pt) => {
    for (const [lang, words] of [["en", en], ["es", es], ["pt", pt]] as const) {
      setLanguage(lang);
      const r = one("escalate", { ...routes, cause });
      expect([rowText(r), r.detail, r.severity]).toEqual([words, "pi/qwen-local → claude/sonnet", "warn"]);
    }
  });

  // A row from before F29 has no cause; "attempt" is the third-attempt escalation.
  it.each([undefined, "attempt", "a newer orch's", "toString"])("an escalation with cause %s reads as before", (cause) => {
    const r = one("escalate", { ...routes, cause, attempt: 3, failure_class: "other", reason: "boom" });
    expect([rowText(r), r.detail, r.severity]).toEqual(["Escalated to another model", "pi/qwen-local → claude/sonnet", "warn"]);
  });

  const server = "http://127.0.0.1:8080";
  it.each([
    [undefined, "Model server down, waiting", "Servidor del modelo caído, esperando", "Servidor do modelo fora do ar, aguardando"],
    ["down", "Model server down, waiting", "Servidor del modelo caído, esperando", "Servidor do modelo fora do ar, aguardando"],
    ["key", "Model server rejects the key, waiting", "El servidor del modelo rechaza la clave, esperando", "O servidor do modelo recusa a chave, aguardando"],
    ["failing", "Model server keeps failing, waiting", "El servidor del modelo sigue fallando, esperando", "O servidor do modelo continua falhando, aguardando"],
  ])("a paused route with reason %s names the server", (reason, en, es, pt) => {
    for (const [lang, words] of [["en", en], ["es", es], ["pt", pt]] as const) {
      setLanguage(lang);
      const r = one("route_paused", { server, routes: ["pi/qwen-local"], reason });
      expect([rowText(r), r.detail, r.severity]).toEqual([words, server, "warn"]);
    }
  });

  it("says that a server is back", () => {
    for (const [lang, words] of [["en", "Going on with the model server"], ["es", "Se retoma el servidor del modelo"], ["pt", "Retomando o servidor do modelo"]] as const) {
      setLanguage(lang);
      const r = one("route_resumed", { server, routes: ["pi/qwen-local"], waited_s: 90 });
      expect([rowText(r), r.detail, r.severity]).toEqual([words, server, "info"]);
    }
  });

  it("says that the hand-over cap was reached, with the routes it knows", () => {
    for (const [lang, words] of [["en", "Hand-over cap reached"], ["es", "Tope de traspasos alcanzado"], ["pt", "Limite de repasses atingido"]] as const) {
      setLanguage(lang);
      const r = one("handover_capped", { from_route: "pi/qwen-local", route: "claude/sonnet", cause: "verify", count: 3, after_s: 60 });
      expect([rowText(r), r.detail, r.severity]).toEqual([words, "pi/qwen-local → claude/sonnet", "err"]);
    }
    // No route could have taken it.
    expect(one("handover_capped", { from_route: "pi/qwen-local", route: "" }).detail).toBe("pi/qwen-local");
  });
});

describe("buildFeed: what the person reads", () => {
  const at = "2026-12-22T15:41:00Z";

  // "Done"/"Concluída" read as if the task were finished, and the local verify may reject the work.
  it("says the agent finished, not that the task is done", () => {
    const rows = () => feed([ev("success", "T", at)], "").map(rowText);
    expect(rows()).toEqual(["Agent finished"]);
    setLanguage("es");
    expect(rows()).toEqual(["El agente terminó"]);
    setLanguage("pt");
    expect(rows()).toEqual(["O agente terminou"]);
  });

  it("counts the denied calls and keeps them for the row to reveal", () => {
    const calls = ["Bash(a, b)", "Bash(c)", "Bash(d)", "Bash(e)", "Bash(f)"];
    const [, denied] = feed([ev("success", "F0.T1", at, { permission_denials: calls })], "");
    expect(rowText(denied)).toBe("had 5 denied calls");
    expect(denied.calls).toEqual(calls);
  });

  it("does not merge the denials of different tasks into one row", () => {
    const same = { permission_denials: ["Bash(x)"] };
    const rows = feed([ev("operator_stop", "A", at, same), ev("operator_stop", "B", at, same)], "").filter((r) => r.kind === "denied");
    expect(rows.map((r) => r.tasks)).toEqual([["A"], ["B"]]);
    expect(deniedTasks(rows)).toBe(2);
  });

  it("counts a task denied twice once", () => {
    const same = (id: string) => ev("fail", id, at, { permission_denials: ["Bash(x)"] });
    expect(deniedTasks(feed([same("A"), ev("dispatch", "A", at), same("A")], ""))).toBe(1);
  });
});

describe("boardMark: what the board has to have seen", () => {
  const at = "2026-12-22T15:41:00Z";

  it("moves on a dispatch and on an outcome, not on the run's chatter", () => {
    const first = [ev("dispatch", "A", at)];
    expect(boardMark([])).toBe("");
    expect(boardMark(first)).not.toBe("");
    expect(boardMark([...first, ev("agent_waiting", "A", at), ev("knowledge_used", "A", at)])).toBe(boardMark(first));
    expect(boardMark([...first, ev("success", "A", at)])).not.toBe(boardMark(first));
    expect(boardMark([...first, ev("dispatch", "B", at)])).not.toBe(boardMark(first));
  });
});

describe("failedTasks", () => {
  const ev = (event_type: string, task_id: string, minute: number): RunEvent => ({ ts: `2026-12-22T15:${10 + minute}:00Z`, task_id, event_type });
  const failed = (events: RunEvent[]) => failedTasks(buildFeed({ events, lines: [], offsetMin: 0 }));

  it("counts a task that failed or failed its verify, once", () => {
    expect(failed([ev("fail", "A", 0), ev("verify_failed", "A", 1), ev("verify_failed", "B", 2), ev("dispatch", "C", 3)])).toBe(2);
  });

  it("drops one that has succeeded since", () => {
    expect(failed([ev("fail", "A", 0), ev("dispatch", "A", 1), ev("success", "A", 2)])).toBe(0);
  });
});
