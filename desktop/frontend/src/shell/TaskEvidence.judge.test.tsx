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
      "LookSays why it failedno · 94% sure",
      "FineSaves the <img src=x> nameyes · 93% sure",
      "UnsureWorks offlinenot seen: the part of the change that was sent does not show it",
      "UnsureWas a test deleted, skipped or weakened?not sure",
      "InfoIs the reviewer's point visible? Nil map writeyes · 90% sure",
    ]);
    // An icon and a word, not the colour alone.
    for (const row of within(el).getAllByRole("listitem")) expect(row.querySelector("svg[aria-hidden]")).toBeTruthy();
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
    expect(rows(await block())).toEqual(["FineSavesyes · 90% sure · on part of the change"]);
  });

  it("counts a weakened test as a concern, and a kept one as fine", async () => {
    show({ answers: [{ id: "c1", kind: "criterion", text: "Saves", p: 0.9, answer: "yes" }, { id: "weakened", kind: "tests", text: "", p: 0.9, answer: "yes" }] });
    expect(rows(await block())).toEqual(["LookWas a test deleted, skipped or weakened?yes · 90% sure", "FineSavesyes · 90% sure"]);
    cleanup();
    show({ answers: [{ id: "weakened", kind: "tests", text: "", p: 0.1, answer: "no" }] });
    expect(rows(await block())).toEqual(["FineWas a test deleted, skipped or weakened?no · 90% sure"]);
  });

  it("labels the reviewer's point as information, and no answer as unsure", async () => {
    setLanguage("es");
    show({ answers: [{ id: "f1", kind: "finding", text: "x", p: 0.9, answer: "yes" }, { id: "f2", kind: "finding", text: "y", p: 0.5, answer: "unsure" }] });
    const list = rows(await screen.findByRole("group", { name: /Opinión del juez/ }));
    expect(list[0].startsWith("Dato")).toBe(true);
    expect(list[1].startsWith("No sabe")).toBe(true);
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
    ["es", "Opinión del juez (typesafe/jev-1.16) · no bloquea", "no visto: la parte del cambio que se envió no lo muestra"],
    ["pt", "Opinião do juiz (typesafe/jev-1.16) · não bloqueia", "não visto: a parte da mudança que foi enviada não mostra isso"],
  ] as const)("speaks %s", async (lang, title, notSeen) => {
    setLanguage(lang);
    show({});
    expect(within(await screen.findByRole("group", { name: title })).getByText(notSeen)).toBeTruthy();
  });
});

describe("what kept it from running", () => {
  const secret = { unavailable: "the change holds a secret", answers: null };
  const sentence = (where: string) => `The judge did not run: something in ${where} looks like a key or a password. Nothing was sent.`;

  it.each([
    ["title", "the title"],
    ["description", "the description"],
    ["spec section", "the spec section"],
    ["criteria", "the criteria"],
    ["file names", "the file names"],
    ["diff", "the changes"],
    ["a secret or protected file", "a secret or protected file"],
    ["a review finding", "a review finding"],
  ])("says where it looked like one: %s", async (where, words) => {
    show({ ...secret, secret_in: [where] });
    expect(within(await block()).getByText(sentence(words))).toBeTruthy();
  });

  it("names every place, and a new one as it comes, as text", async () => {
    const view = show({ ...secret, secret_in: ["title", "<img src=x>"] });
    expect(within(await block()).getByText(sentence("the title, <img src=x>"))).toBeTruthy();
    expect(view.container.querySelector("img")).toBeNull();
  });

  it("says it in Spanish", async () => {
    setLanguage("es");
    show({ ...secret, secret_in: ["diff"] });
    expect(await screen.findByText("El juez no corrió: algo en los cambios parece una clave o una contraseña. No se envió nada.")).toBeTruthy();
  });

  it("keeps the old words when the place is not told", async () => {
    show(secret);
    expect(within(await block()).getByText("no answer: the change holds a secret, so nothing was sent")).toBeTruthy();
  });
});

describe("a finding held back", () => {
  it("is a row that was not asked, with the reason and no answer", async () => {
    show({ answers: [{ id: "f2", kind: "finding", text: "not asked: it holds what looks like a secret", answer: "not_seen", held: true }] });
    const el = await block();
    expect(rows(el)).toEqual(["Not askedA reviewer's pointit holds what looks like a secret"]);
  });
});
