import { describe, expect, it } from "vitest";
import type { Task } from "./api";
import { fixedRate, jobGraph, needsPerson, pipelineStages, placeFindings, prLabel, prTasks, verdicts, type CiConfig, type CiWorkflow } from "./delivery";

const ev = (event_type: string, extra: Record<string, unknown>) => ({ ts: "2026-12-02T10:00:00Z", event_type, raw: { extra } });

describe("verdicts", () => {
  it("reads a verify's structured findings, reviewer and commands", () => {
    const [v] = verdicts([
      ev("dispatch", {}),
      ev("verify_failed", { attempt: 2, reason: "x", sent_back: true, reviewer: "codex", commands: [{ command: "make test", duration_s: 3 }], findings: [{ severity: "blocker", file: "a.go", line: 7, title: "nil map", detail: "write panics" }] }),
    ]);
    expect(v).toMatchObject({ attempt: 2, passed: false, sentBack: true, structured: true, reviewer: "codex" });
    expect(v.findings).toEqual([{ file: "a.go", line: 7, severity: "blocker", title: "nil map", detail: "write panics" }]);
    expect(v.commands).toEqual([{ command: "make test", duration_s: 3 }]);
  });

  it("parses an older verify_failed's findings out of its reason", () => {
    const [v] = verdicts([ev("verify_failed", { reason: "review blocks:\n- `a.go:12` **unchecked error**\n- **no test**\n- just prose", sent_back: false })]);
    expect(v.structured).toBe(false);
    expect(v.sentBack).toBe(false);
    expect(v.findings).toEqual([
      { file: "a.go", line: 12, title: "unchecked error" },
      { file: undefined, line: undefined, title: "no test" },
    ]);
  });
});

describe("the newer fields of a verify event", () => {
  it("reads a finding's level and category, and the verdict's fallback and files", () => {
    const [v] = verdicts([ev("verify_failed", { review_fallback: "ocr is not installed", needs_person: ["a.spec.ts", "b.spec.ts"], findings: [{ severity: "blocking", level: "critical", category: "security", title: "t" }] })]);
    expect(v.findings[0]).toMatchObject({ level: "critical", category: "security" });
    expect(v.fallback).toBe("ocr is not installed");
    expect(v.needsPerson).toEqual(["a.spec.ts", "b.spec.ts"]);
  });

  it("has nothing for an older event", () => {
    const [v] = verdicts([ev("verify_failed", { findings: [{ severity: "blocking", title: "t" }] })]);
    expect([v.findings[0].level, v.findings[0].category, v.fallback]).toEqual([undefined, undefined, undefined]);
    expect(v.needsPerson).toEqual([]);
  });

  it("drops a level it does not know, and what is not a file name", () => {
    const [v] = verdicts([ev("verify_failed", { needs_person: [1, "", "a.ts"], findings: [{ level: "apocalyptic", title: "t" }] })]);
    expect(v.findings[0].level).toBeUndefined();
    expect(v.needsPerson).toEqual(["a.ts"]);
    expect(verdicts([ev("verify_failed", { needs_person: "a.ts" })])[0].needsPerson).toEqual([]);
  });

  it("keeps a finding's markup as the text it is", () => {
    const text = '<img src=x onerror="alert(1)"> **bold**';
    const [v] = verdicts([ev("verify_failed", { findings: [{ title: text, detail: text, category: text }] })]);
    expect(v.findings[0]).toMatchObject({ title: text, detail: text, category: text });
  });
});

describe("needsPerson", () => {
  const stopped = ev("verify_failed", { needs_person: ["a.spec.ts"] });

  it("is the newest verdict's files while the task is blocked", () => {
    expect(needsPerson(verdicts([stopped]), "blocked")).toEqual(["a.spec.ts"]);
  });

  it("is empty once the task moved on, or a later check ran", () => {
    expect(needsPerson(verdicts([stopped]), "todo")).toEqual([]);
    expect(needsPerson(verdicts([stopped, ev("verify_passed", {})]), "blocked")).toEqual([]);
    expect(needsPerson([], "blocked")).toEqual([]);
  });
});

describe("placeFindings", () => {
  it("takes the latest verdict's findings: by changed file, the rest loose", () => {
    const all = verdicts([
      ev("verify_failed", { findings: [{ file: "old.go", line: 1, title: "from an earlier attempt" }] }),
      ev("verify_failed", { findings: [{ file: "a.go", line: 3, title: "one" }, { file: "gone.go", title: "two" }, { title: "three" }] }),
    ]);
    const { byFile, loose } = placeFindings(all, ["a.go", "b.go"]);
    expect([...byFile.keys()]).toEqual(["a.go"]);
    expect(byFile.get("a.go")!.map((f) => f.title)).toEqual(["one"]);
    expect(loose.map((f) => f.title)).toEqual(["two", "three"]);
  });

  it("is empty with no verdict", () => {
    expect(placeFindings([], ["a.go"])).toEqual({ byFile: new Map(), loose: [] });
  });
});

const config: CiConfig = { worktree_mode: true, base_branch: "", provider: "github", host: "", auto_pr: true, ci_max_retries: 0, ci_poll_interval_s: 0, auto_merge: false, test_command: "" };
const workflow = (over: Partial<CiWorkflow> = {}): CiWorkflow => ({
  file: "go.yml",
  name: "Go",
  triggers: ["pull_request"],
  runs_on_pull_requests: true,
  jobs: [
    { id: "lint", name: "Lint", needs: null, steps: ["checkout", "lint"] },
    { id: "test", name: "", needs: [], steps: null },
    { id: "release", name: "Release", needs: ["lint", "test", "elsewhere"], steps: [] },
  ],
  ...over,
});

describe("pipelineStages", () => {
  const states = (c: CiConfig, w: CiWorkflow[]) => pipelineStages({ config: c, workflows: w, warnings: [] }).map((s) => `${s.key}:${s.state}`);

  it("is on through checks and retry with PRs, and waits for a person without auto-merge", () => {
    expect(states(config, [workflow()])).toEqual(["branch:on", "pr:on", "checks:on", "retry:on", "merge:off"]);
    const checks = pipelineStages({ config, workflows: [workflow()], warnings: [] })[2];
    expect(checks.detail).toBe("orch waits on 3 jobs from 1 workflow, asking every 30s.");
  });

  it("says the checks are missing when no workflow runs on pull requests", () => {
    expect(states(config, [workflow({ runs_on_pull_requests: false })])[2]).toBe("checks:missing");
  });

  it("turns everything after the branch off without worktrees", () => {
    expect(states({ ...config, worktree_mode: false, auto_merge: true }, [workflow()])).toEqual(["branch:off", "pr:off", "checks:off", "retry:off", "merge:off"]);
  });
});

describe("jobGraph", () => {
  it("puts a job to the right of the jobs it needs, and draws no edge to an unknown one", () => {
    const { drawing: d } = jobGraph(workflow());
    expect(d.pos.get("release")!.x).toBeGreaterThan(d.pos.get("lint")!.x);
    expect(d.pos.get("lint")!.x).toBe(d.pos.get("test")!.x);
    expect(d.edges.map((e) => `${e.source}>${e.target}`).sort()).toEqual(["lint>release", "test>release"]);
  });

  it("takes a workflow with no jobs", () => {
    expect(jobGraph(workflow({ jobs: null })).jobs).toEqual([]);
  });
});

describe("prTasks", () => {
  const task = (id: string, status: Task["status"], ci_status?: string, pr = true): Task => ({
    id, phase: 1, title: id, description: "", model: "", status, dependencies: [], files: [], last_updated: "", ci_status, pr_url: pr ? `https://github.com/o/r/pull/${id.length}` : undefined,
  });

  it("lists failures first, then running, and keeps done tasks as history", () => {
    const { active, finished } = prTasks([task("b", "in-progress", "pending"), task("c", "blocked", "failure"), task("a", "in-progress"), task("d", "done", "failure"), task("e", "todo", undefined, false)]);
    expect(active.map((x) => x.id)).toEqual(["c", "a", "b"]);
    expect(finished.map((x) => x.id)).toEqual(["d"]);
  });
});

describe("prLabel", () => {
  it("is #n for a GitHub PR, else the URL's last segment", () => {
    expect(prLabel("https://github.com/o/r/pull/277")).toBe("#277");
    expect(prLabel("https://gitlab.com/o/r/-/merge_requests/9")).toBe("9");
  });
});

describe("fixedRate", () => {
  it("is the fixed share of the settled findings, undefined with none", () => {
    expect(fixedRate({ findings_fixed: 3, findings_ignored: 1 })).toBe(0.75);
    expect(fixedRate({ findings_fixed: 0, findings_ignored: 0 })).toBeUndefined();
  });
});
