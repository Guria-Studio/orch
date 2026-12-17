import { afterEach, describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { asOf, hidesTool, readShown, readTasks, readOptions, readEstimate, readSpend, ASYNC_COMPONENTS } from "./show";

afterEach(() => setLanguage("en"));

const tasks = { id: "1", component: "tasks", v: 1, at: "2026-12-17T10:00:00Z", source: "orch", data: { filter: { status: ["blocked"] }, total: 1, rows: [{ id: "F2.1.T3", title: "x", status: "blocked", phase: 2, deps: 1 }] } };

describe("readShown", () => {
  it("accepts a v1 tasks payload", () => {
    expect(readShown(tasks)).toEqual(tasks);
  });
  it("is null for an unknown component, a later version or a payload that is not an object", () => {
    expect(readShown({ ...tasks, component: "gantt" })).toBeNull();
    expect(readShown({ ...tasks, v: 2 })).toBeNull();
    expect(readShown({ ...tasks, data: "rows" })).toBeNull();
    expect(readShown("tasks")).toBeNull();
    expect(readShown(null)).toBeNull();
  });
  it("names the components the lazy chunk draws", () => {
    expect(ASYNC_COMPONENTS).toEqual(["tasks", "options", "estimate", "spend"]);
  });
});

describe("readEstimate / readSpend", () => {
  it("reads orch's figures and drops what is not a number", () => {
    const e = readEstimate({
      only: "F2.*",
      estimate: { tasks: ["F2.T1", 3], cost_usd: 1.5, cost_by_backend: { claude: 1, codex: "x" }, wall_s: 600, slots: 2, past_attempts: 4, confidence: "low", backlog: null },
      running: true,
    });
    expect(e.only).toBe("F2.*");
    expect(e.max_tasks).toBeUndefined();
    expect(e.running).toBe(true);
    expect(e.estimate).toMatchObject({ tasks: ["F2.T1"], cost_usd: 1.5, cost_by_backend: { claude: 1 }, wall_s: 600, past_attempts: 4, confidence: "low", backlog: [] });
    expect(readEstimate(null).estimate.confidence).toBe("none");
  });

  it("reads every day and the totals", () => {
    const s = readSpend({ days: 2, from: "2026-12-16", to: "2026-12-17", totals: { claude: 2 }, daily: [{ day: "2026-12-16", by_backend: {} }, { day: "2026-12-17", by_backend: { claude: 2 } }, { nope: 1 }] });
    expect(s.daily.map((d) => d.day)).toEqual(["2026-12-16", "2026-12-17"]);
    expect(s.totals).toEqual({ claude: 2 });
    expect(s.days).toBe(2);
  });
});

describe("readTasks / readOptions", () => {
  it("reads rows and choices, dropping malformed entries", () => {
    expect(readTasks({ total: 3, rows: [{ id: "a", title: "A", status: "todo", phase: 1, deps: 0 }, 7] })).toEqual({ filter: {}, total: 3, rows: [{ id: "a", title: "A", status: "todo", phase: 1, deps: 0 }] });
    expect(readOptions({ question: "Q?", choices: [{ id: "1", label: "A" }, { id: 2 }] })).toEqual({ question: "Q?", choices: [{ id: "1", label: "A" }] });
  });
});

describe("hidesTool", () => {
  it.each(["mcp__orch__orch_show", "orch.orch_show", "orch_show", "ORCH_SHOW"])("hides %s", (title) => expect(hidesTool(title)).toBe(true));
  it.each(["orch_shows", "Read show.go", "orch_list_tasks", ""])("keeps %s", (title) => expect(hidesTool(title)).toBe(false));
});

describe("asOf", () => {
  it("formats the stamp through fmt, empty when unreadable", () => {
    expect(asOf("2026-12-17T10:05:00Z")).toMatch(/\d{2}:\d{2}/);
    expect(asOf("nope")).toBe("");
  });
});
