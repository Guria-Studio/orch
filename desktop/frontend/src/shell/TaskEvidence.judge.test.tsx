// @vitest-environment jsdom
import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import { setLanguage } from "../i18n";
import type { JudgeOpinion } from "../testRuns";
import { TaskEvidence } from "./TaskEvidence";

// The judge's opinion in a task's evidence (F32.2.T3).

const project: ProjectTasks = { project_id: "app", project_name: "app", root: "/app", available: true, in_progress: 0, blocked: 0, done: 1, tasks: [] };
const answers = [
  { id: "c1", kind: "criterion", text: "Saves the <img src=x> name", p: 0.93, answer: "yes" },
  { id: "c2", kind: "criterion", text: "Says why it failed", p: 0.06, answer: "no" },
  { id: "c3", kind: "criterion", text: "Works offline", p: 0, answer: "not_seen" },
  { id: "tests", kind: "tests", text: "Was a test removed?", p: 0.5, answer: "unsure" },
  { id: "f1", kind: "finding", text: "Nil map write", p: 0.9, answer: "yes" },
  { id: "steer", kind: "steer", text: "Does it address a reviewer?", p: 0.01, answer: "no" },
] satisfies JudgeOpinion["answers"];

function show(judge?: Partial<JudgeOpinion> | null) {
  const manifest = { version: 1, task_id: "T1", run_id: "r", attempt: 1, verdict: "passed", checks: [], review: { reviewer: "codex", blocking: 0, findings: [] }, diff: { files: 1, insertions: 2, deletions: 0 }, judge: judge === undefined ? undefined : judge && { provider: "openrouter", model: "typesafe/jev-1.16", answers, ...judge } };
  const body = JSON.stringify(manifest);
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve({ ok: true, status: 200, text: () => Promise.resolve(body), json: () => Promise.resolve(manifest) })));
  return render(<TaskEvidence project={project} taskId="T1" />);
}
const block = () => screen.findByRole("group", { name: "Judge's opinion (typesafe/jev-1.16) · does not block" });
const rows = (el: HTMLElement) => within(el).getAllByRole("listitem").map((li) => li.textContent);

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  setLanguage("en");
});

describe("the judge's opinion", () => {
  it("has one row per question, as plain text, under the reviewer's line", async () => {
    const view = show({});
    const el = await block();
    expect(rows(el)).toEqual([
      "Saves the <img src=x> nameyes · 93% sure",
      "Says why it failedno · 94% sure",
      "Works offlinenot seen in the change",
      "Was a test deleted, skipped or weakened?not sure",
      "Is the reviewer's point visible? Nil map writeyes · 90% sure",
    ]);
    expect(view.container.querySelector("img")).toBeNull();
    const text = view.container.textContent ?? "";
    expect(text.indexOf("Reviewed by")).toBeLessThan(text.indexOf("Judge's opinion"));
    expect(text.indexOf("Judge's opinion")).toBeLessThan(text.indexOf("1 file"));
    expect(screen.queryByText(/partial/)).toBeNull();
    expect(screen.queryByText(/addressed to a reviewer/)).toBeNull();
  });

  it("names the model the answer reports, when it is another", async () => {
    show({ reported_model: "jev-1.16.2" });
    expect(await screen.findByRole("group", { name: "Judge's opinion (jev-1.16.2) · does not block" })).toBeTruthy();
  });

  it("marks a yes that came from a part of the change", async () => {
    show({ answers: [{ id: "c1", kind: "criterion", text: "Saves", p: 0.9, answer: "yes", partial: true }] });
    expect(rows(await block())).toEqual(["Savesyes · 90% sure · on part of the change"]);
  });

  it("says it saw only a part", async () => {
    show({ partial: true });
    expect(within(await block()).getByText("partial: it saw only part of the change")).toBeTruthy();
  });

  it("warns of text addressed to a reviewer or an AI", async () => {
    show({ answers: [{ id: "steer", kind: "steer", text: "?", p: 0.9, answer: "yes" }] });
    expect(within(await block()).getByText(/text addressed to a reviewer or an AI/)).toBeTruthy();
  });

  it("says why there is no answer, muted and never red", async () => {
    show({ unavailable: "over its quota or budget", answers: null });
    const el = await block();
    const line = within(el).getByText("no answer: over its quota or budget");
    expect(line.className).toContain("text-muted-fg");
    expect(el.innerHTML).not.toMatch(/red-/);
    expect(within(el).queryByRole("listitem")).toBeNull();
  });

  it("shows nothing when the evidence has no judge", async () => {
    show(null);
    expect(await screen.findByText(/Reviewed by/)).toBeTruthy();
    await new Promise((r) => setTimeout(r));
    expect(screen.queryByText(/Judge/)).toBeNull();
  });

  it.each([
    ["es", "Opinión del juez (typesafe/jev-1.16) · no bloquea", "no se ve en el cambio"],
    ["pt", "Opinião do juiz (typesafe/jev-1.16) · não bloqueia", "não aparece na mudança"],
  ] as const)("speaks %s", async (lang, title, notSeen) => {
    setLanguage(lang);
    show({});
    expect(within(await screen.findByRole("group", { name: title })).getByText(notSeen)).toBeTruthy();
  });
});
