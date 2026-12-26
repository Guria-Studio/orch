import { describe, expect, it } from "vitest";
import { artifacts, byAttention, fileURL, findingCounts, kindOf, readEvidence, reportPath, suiteKey, traceCommand, type E2ETest } from "./testRuns";

const test = (title: string, status: E2ETest["status"], extra: Partial<E2ETest> = {}): E2ETest => ({ title, file: "a.spec.ts", line: 1, status, duration_ms: 10, retries: 0, ...extra });
const run = { run_id: "run 1", task_id: "F1-001", attempt: 2 };

describe("run URLs", () => {
  it("spells a run's report and files under the project's API", () => {
    expect(reportPath(run)).toBe("tests/run%201/F1-001/2");
    expect(fileURL({ project_id: "my proj" }, run, "login flow/shot #1.png")).toBe("/p/my%20proj/api/tests/run%201/F1-001/2/files/login%20flow/shot%20%231.png");
  });
});

describe("byAttention", () => {
  it("puts failed first, then flaky, passed and skipped, keeping the report's order within each", () => {
    const tests = [test("p1", "passed"), test("s", "skipped"), test("f1", "failed"), test("fl", "flaky"), test("p2", "passed"), test("f2", "failed")];
    expect(byAttention(tests).map((t) => t.title)).toEqual(["f1", "f2", "fl", "p1", "p2", "s"]);
  });

  it("leaves a status it does not know at the end", () => {
    const odd = test("odd", "timedOut" as E2ETest["status"]);
    expect(byAttention([odd, test("f", "failed")]).map((t) => t.title)).toEqual(["f", "odd"]);
  });
});

describe("artifacts", () => {
  it("is empty for a test whose attachments arrive as null", () => {
    expect(artifacts(test("t", "passed", { attachments: null }))).toEqual([]);
    expect(artifacts(test("t", "passed"))).toEqual([]);
  });

  it("keeps what was kept, images first, then videos and traces, and drops the rest", () => {
    const t = test("t", "failed", {
      attachments: [
        { name: "trace", content_type: "application/zip", path: "t/trace.zip", source: "test-results/t/trace.zip" },
        { name: "video", content_type: "video/webm", path: "t/video.webm", source: "test-results/t/video.webm" },
        { name: "error-context", content_type: "text/markdown", path: "t/error-context.md", source: "test-results/t/error-context.md" },
        { name: "screenshot", content_type: "image/png", path: "t/shot.png", source: "test-results/t/shot.png" },
        { name: "screenshot", content_type: "image/png", path: "", source: "test-results/t/lost.png" },
        { name: "after", content_type: "image/png", path: "t/after.png", source: "test-results/t/after.png" },
      ],
    });
    expect(artifacts(t).map((a) => `${a.kind}:${a.path}`)).toEqual(["image:t/shot.png", "image:t/after.png", "video:t/video.webm", "trace:t/trace.zip"]);
  });

  it("falls back on the extension when the content type says nothing", () => {
    const t = test("t", "failed", { attachments: [{ name: "clip", content_type: "", path: "t/clip.WEBM", source: "x" }] });
    expect(artifacts(t).map((a) => a.kind)).toEqual(["video"]);
  });
});

describe("kindOf", () => {
  it("names a path by its extension", () => {
    expect(kindOf("a/b.png")).toBe("image");
    expect(kindOf("a/b.webm")).toBe("video");
    expect(kindOf("a/trace.zip")).toBe("trace");
    expect(kindOf("a/notes.md")).toBeUndefined();
    expect(kindOf("no-extension")).toBeUndefined();
  });
});

describe("traceCommand", () => {
  it("is Playwright's viewer on the file the test left", () => {
    expect(traceCommand("test-results/t/trace.zip")).toBe("npx playwright show-trace test-results/t/trace.zip");
  });
});

describe("readEvidence", () => {
  it("reads a version 1 manifest", () => {
    const m = { version: 1, task_id: "F1-001", run_id: "r", attempt: 1, verdict: "passed", checks: [] };
    expect(readEvidence(m)).toBe(m);
  });

  it("treats a manifest it cannot read as no evidence", () => {
    expect(readEvidence(null)).toBeNull();
    expect(readEvidence({ version: 2, checks: [] })).toBeNull();
    expect(readEvidence({ version: 1, checks: null })).toBeNull();
  });
});

describe("findingCounts", () => {
  it("splits a review's findings into the blocking ones and the rest", () => {
    const findings = [{ severity: "blocker", title: "a" }, { severity: "minor", title: "b" }, { severity: "minor", title: "c" }];
    expect(findingCounts({ blocking: 1, findings })).toEqual({ blocking: 1, minor: 2 });
  });

  it("counts no minor findings when the list arrives as null", () => {
    expect(findingCounts({ blocking: 0, findings: null })).toEqual({ blocking: 0, minor: 0 });
  });
});

describe("suiteKey", () => {
  it("labels the two suites", () => {
    expect([suiteKey("smoke"), suiteKey("full")]).toEqual(["tests.suite_smoke", "tests.suite_full"]);
  });

  it("has no label for an old run, or a suite it does not know", () => {
    expect([suiteKey(undefined), suiteKey(""), suiteKey("nightly"), suiteKey("toString")]).toEqual([undefined, undefined, undefined, undefined]);
  });
});

describe("the newer fields of the evidence", () => {
  const manifest = (over: object) => ({ version: 1, task_id: "T1", run_id: "r", attempt: 1, verdict: "passed", checks: [], ...over });

  it("keeps the suite and why the first reviewer did not run", () => {
    const e = readEvidence(manifest({ e2e: { passed: 3, failed: 0, suite: "smoke" }, review: { blocking: 0, findings: [], review_fallback: "no key" } }));
    expect([e?.e2e?.suite, e?.review?.review_fallback]).toEqual(["smoke", "no key"]);
  });

  it("reads a manifest without them as before", () => {
    const e = readEvidence(manifest({ e2e: { passed: 3, failed: 0 }, review: { blocking: 0, findings: [] } }));
    expect([e?.e2e?.suite, e?.review?.review_fallback]).toEqual([undefined, undefined]);
  });
});
