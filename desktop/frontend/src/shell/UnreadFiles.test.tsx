// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "../api";
import { setLanguage } from "../i18n";
import { TaskChanges } from "./TaskChanges";
import { TaskEvidence } from "./TaskEvidence";

// The files Open Code Review did not read, and who else read the change, on
// the two places of a task that show its review.

const project: ProjectTasks = { project_id: "app", project_name: "app", root: "/app", available: true, in_progress: 0, blocked: 1, done: 0, tasks: [] };
const task = { id: "T1", title: "t", status: "blocked", last_updated: "", merged_locally: false, dependencies: [] } as unknown as Task;
const record = { not_read: [{ file: "a.png", reason: "binary" }, { file: "b.go", reason: "too_large" }, { file: "<img src=x>", reason: "binary" }], second_reviewer: "claude" };

function serve(routes: Record<string, unknown>) {
  vi.stubGlobal("fetch", vi.fn((url: string) => {
    const hit = Object.entries(routes).find(([path]) => url.split("?")[0].endsWith(path));
    const body = JSON.stringify(hit?.[1] ?? {});
    return Promise.resolve({ ok: !!hit, status: hit ? 200 : 404, text: () => Promise.resolve(body), json: () => Promise.resolve(JSON.parse(body)) });
  }));
}
const changes = (extra: object) => {
  serve({ "/diff": { task_id: "T1", base: "main", branch: "orch/T1", files: [] }, "/api/events": { events: [{ ts: "2026-12-02T10:00:00Z", event_type: "verify_passed", task_id: "T1", raw: { extra: { attempt: 1, reviewer: "ocr", ...extra } } }] } });
  return render(<TaskChanges project={project} task={task} onChanged={() => {}} />);
};
const evidence = (review: object) => {
  serve({ "/tests/evidence/T1": { version: 1, task_id: "T1", title: "t", run_id: "r", attempt: 1, head_sha: "abc", verified_at: "2026-12-02T10:00:00Z", verdict: "passed", checks: [], review: { reviewer: "ocr", blocking: 0, findings: [], ...review } } });
  return render(<TaskEvidence project={project} taskId="T1" />);
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  setLanguage("en");
});

describe.each([
  ["the Changes panel", changes],
  ["the evidence", evidence],
])("%s", (_, show) => {
  it("says how many files were not read, which, and who also read the change", async () => {
    const view = show(record);
    await screen.findByText("3 files were not read by Open Code Review. claude also reviewed the change.");
    expect(view.container.textContent).toContain("a.png, b.go, <img src=x>");
    expect(view.container.querySelector("img")).toBeNull();
  });

  it("names nobody else when nobody else read it", async () => {
    show({ not_read: [{ file: "a.png", reason: "binary" }] });
    await screen.findByText("1 file was not read by Open Code Review.");
  });

  it.each([
    ["es", "Open Code Review no leyó 3 archivos. claude también revisó el cambio."],
    ["pt", "O Open Code Review não leu 3 arquivos. claude também revisou a mudança."],
  ] as const)("says it in %s", async (lang, words) => {
    setLanguage(lang);
    show(record);
    await screen.findByText(words);
  });
});
