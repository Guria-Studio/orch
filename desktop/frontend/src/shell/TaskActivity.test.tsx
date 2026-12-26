// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import contract from "../../../../internal/state/testdata/event-fields.json";
import type { ProjectRef, ProjectTasks, Task } from "../api";
import { setLanguage } from "../i18n";
import { ProjectActivity, TaskActivity } from "./TaskActivity";

afterEach(() => {
  cleanup();
  setLanguage("en");
  vi.unstubAllGlobals();
});

// Five edits of one file read as one repeated call: on record, no alert.
it("does not call a repeated edit a stuck agent", async () => {
  const loop = (ts: string, extra: Record<string, unknown>) => ({ ts, task_id: "T-1", event_type: "agent_looping", backend: "claude", raw: { extra } });
  const events = [loop("2026-12-22T15:41:00Z", { vague: true }), loop("2026-12-22T15:42:00Z", {})];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => Response.json(url.includes("/api/events") ? { events } : { offset: 0, exists: false, steps: [] })));
  render(<TaskActivity project={{ project_id: "p" } as ProjectRef} task={{ id: "T-1", status: "done", comments: [], last_updated: "" } as unknown as Task} />);
  const dot = (text: string) => screen.getByText(text).closest("li")?.querySelector("span > span")?.className;
  await screen.findByText("notes that the agent repeats a call; it may be ordinary work");
  expect(dot("notes that the agent repeats a call; it may be ordinary work")).toContain("bg-sky-500");
  expect(dot("says the agent looks stuck: it repeats the same call")).toContain("bg-yellow-500");
});

describe("the project's activity", () => {
  const at = "2026-12-25T10:00:00Z";
  const event = (event_type: string, extra: Record<string, unknown> = {}) => ({ ts: at, event_type, backend: "claude", raw: { extra } });
  function show(events: unknown[]) {
    vi.stubGlobal("fetch", vi.fn(async () => Response.json({ events })));
    render(<ProjectActivity project={{ project_id: "a", project_name: "Alpha", root: "/w/a", available: true, tasks: [] } as unknown as ProjectTasks} onOpenTask={() => {}} />);
  }
  const row = async (words: string) => (await screen.findByText(words)).closest("button")!;
  const dot = (b: HTMLElement) => b.querySelector("span")!.className;

  // The words and the weight are the run panel's feed's (runFeed.ts).
  it.each([
    ["finished", "La ejecución terminó", "bg-emerald-500"],
    ["stopped", "La ejecución se detuvo", "bg-yellow-500"],
    ["stuck", "La ejecución está atascada", "bg-red-500"],
    ["failed", "La ejecución falló", "bg-red-500"],
    ["a newer orch's", "La ejecución acabó", "bg-sky-500"],
  ])("says that a run ended %s in the feed's words and colour", async (reason, words, colour) => {
    setLanguage("es");
    show([event("run_ended", { reason, detail: "boom" })]);
    const b = await row(words);
    expect(dot(b)).toContain(colour);
    expect(b.title).toBe("boom");
  });

  it("says that the wait for budget is over", async () => {
    setLanguage("pt");
    show([event("budget_resumed", { waited_s: 120 })]);
    expect(dot(await row("A espera por orçamento acabou após 2 min"))).toContain("bg-sky-500");
  });

  it("has words for every event that orch writes", async () => {
    setLanguage("es");
    const written = Object.entries(contract).flatMap(([type, c]) => (c.written ? [type] : []));
    show(written.map((type) => event(type)));
    await row("La ejecución acabó");
    const said = screen.getAllByRole("button").map((b) => b.textContent ?? "");
    expect(said).toHaveLength(written.length);
    expect(written.filter((type) => said.some((s) => s.includes(type.replace(/_/g, " "))))).toEqual([]);
  });

  it("shows a type that a newer orch adds as its words", async () => {
    show([event("moon_landed"), event("run_ended", { reason: "finished" })]);
    await row("The run finished");
    expect(dot(await row("moon landed"))).toContain("bg-sky-500");
  });
});
