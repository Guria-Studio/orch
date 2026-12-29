import { afterEach, describe, expect, it, vi } from "vitest";
import type { Task } from "./api";
import { setLanguage, t } from "./i18n";
import "./i18n/runfeed";
import { nextRun, notAsked, problemText, readReview, runOptions } from "./nextRun";

const task = (id: string, more: Partial<Task> = {}): Task => ({
  id, phase: 1, title: id, description: "", model: "", status: "todo", dependencies: [], files: [], last_updated: "", ...more,
});
const advice = [{ kind: "estimate.missing", value: 0, limit: 0 }];

describe("nextRun", () => {
  it("counts only the todo tasks", () => {
    const rest = (["backlog", "in-progress", "done", "blocked"] as const).map((status) => task(status, { status, task_size: "small", advice }));
    const got = nextRun([task("A", { task_size: "small" }), task("B"), ...rest]);
    expect(got).toEqual({ todo: 2, small: 1, review: [] });
  });

  it("names the small ones and the advised ones, in the tasks' order", () => {
    const b = task("B", { advice });
    const c = task("C", { task_size: "small", advice });
    const got = nextRun([task("A", { task_size: "small" }), b, c]);
    expect(got).toEqual({ todo: 3, small: 2, review: [b, c] });
  });

  it("has nothing to show when no todo task is small or advised", () => {
    expect(nextRun([])).toBeNull();
    expect(nextRun([task("A"), task("B", { advice: [] }), task("C", { status: "done", task_size: "small", advice })])).toBeNull();
  });
});

const problem = (code: string, route = "", detail = "") => ({ code, route, detail });

describe("problemText", () => {
  afterEach(() => setLanguage("en"));

  it.each([
    [problem("model_not_listed", "qwen"), "qwen: no key in this environment, or the model is gone"],
    [problem("program_missing", "qwen"), "qwen: the program is not installed"],
    [problem("ocr_not_ready"), "OCR is not installed, too old or not approved (`orch approve ocr`): another AI will review and spend its quota"],
    [problem("review_model_not_listed", "", "verify.review_model: opencode does not list qwen/q3"), "The review model qwen/q3 is no longer listed: another AI may review"],
    [problem("base_dirty"), "The work branch has uncommitted changes: joining tasks can fail. Commit them first"],
    // A newer orch's: its own words.
    [problem("something_new", "", "the disk is full"), "the disk is full"],
  ])("says %o", (p, words) => {
    expect(problemText(p, t)).toBe(words);
  });

  it.each([
    ["es", "qwen: el programa no está instalado"],
    ["pt", "qwen: o programa não está instalado"],
  ] as const)("says it in %s", (lang, words) => {
    setLanguage(lang);
    expect(problemText(problem("program_missing", "qwen"), t)).toBe(words);
  });
});

// #1062
describe("claude's commands", () => {
  afterEach(() => setLanguage("en"));
  const gap = (code: string, commands: string[]) => ({ ...problem(code, "", "engine words"), commands });

  it.each([
    ["en", "claude_commands_missing", "Claude agents are not allowed to run pnpm test, pnpm build. Fix it in the project's permissions or with `orch claude-permissions`."],
    ["es", "claude_commands_missing", "Los agentes claude no tienen permiso para ejecutar pnpm test, pnpm build. Se arregla en los permisos del proyecto o con `orch claude-permissions`."],
    ["pt", "claude_commands_missing", "Os agentes claude não têm permissão para executar pnpm test, pnpm build. Resolva nas permissões do projeto ou com `orch claude-permissions`."],
    ["en", "claude_commands_manual", "Claude agents are not allowed to run pnpm test, pnpm build, and orch adds no rule for that. Add it to .claude/settings.json and approve it, or change the check."],
    ["es", "claude_commands_manual", "Los agentes claude no tienen permiso para ejecutar pnpm test, pnpm build, y orch no agrega una regla para eso. Agrégala en .claude/settings.json y apruébala, o cambia la comprobación."],
    ["pt", "claude_commands_manual", "Os agentes claude não têm permissão para executar pnpm test, pnpm build, e o orch não cria regra para isso. Adicione em .claude/settings.json e aprove, ou mude a verificação."],
    ["en", "claude_commands_refused", "Claude's deny or ask rules refuse pnpm test, pnpm build. Remove the rule or change the check."],
    ["es", "claude_commands_refused", "Las reglas deny o ask de claude rechazan pnpm test, pnpm build. Quita la regla o cambia la comprobación."],
    ["pt", "claude_commands_refused", "As regras deny ou ask do claude recusam pnpm test, pnpm build. Remova a regra ou mude a verificação."],
  ] as const)("in %s says %s", (lang, code, words) => {
    setLanguage(lang);
    expect(problemText(gap(code, ["pnpm test", "pnpm build"]), t)).toBe(words);
  });

  it("shows hidden characters of a command", () => {
    expect(problemText(gap("claude_commands_missing", ["pnpm\u202etest"]), t)).not.toContain("\u202e");
  });

  it("drops what the permissions card is about to ask, and nothing else", () => {
    const both = [gap("claude_commands_missing", ["pnpm test", "pnpm build"]), gap("claude_commands_refused", ["pnpm lint"]), problem("base_dirty")];
    expect(notAsked(both, [])).toEqual(both);
    expect(notAsked(both, ["Bash(pnpm test)", "Bash(pnpm lint)"])).toEqual([gap("claude_commands_missing", ["pnpm build"]), both[1], both[2]]);
    expect(notAsked(both, ["Bash(pnpm test)", "Bash(pnpm build)"])).toEqual([both[1], both[2]]);
  });
});

describe("runOptions", () => {
  it.each([
    [false, "", { small: false, stop_after_s: 0 }],
    [true, "2", { small: true, stop_after_s: 7200 }],
    [false, "1.5", { small: false, stop_after_s: 5400 }],
    [false, "-1", { small: false, stop_after_s: 0 }],
    [false, "x", { small: false, stop_after_s: 0 }],
  ] as const)("of %s and %j", (small, hours, want) => {
    expect(runOptions(small, hours)).toEqual(want);
  });
});

describe("readReview", () => {
  const estimate = { tasks: ["T1"], cost_usd: 1, wall_s: 60, confidence: "low" };
  const quota = { providers: [{ backend: "claude", windows: [] }] };
  const serve = (by: Record<string, unknown>) =>
    vi.fn(async (url: string) => {
      const key = Object.keys(by).find((k) => url.includes(k));
      const body = key ? by[key] : undefined;
      return { ok: body !== undefined, status: body === undefined ? 404 : 200, json: async () => body } as Response;
    });

  it("reads the estimate, the problems and the quota", async () => {
    const get = serve({ "/api/estimate": estimate, "/api/preflight": [problem("base_dirty")], "/api/quota": quota });
    expect(await readReview("/p/app", false, get)).toEqual({ estimate, problems: [problem("base_dirty")], quota: quota.providers, error: "" });
  });

  it("asks for the small tasks only when asked to", async () => {
    const get = serve({ "/api/estimate": estimate, "/api/preflight": [], "/api/quota": quota });
    await readReview("/p/app", true, get);
    expect(get.mock.calls.map(([u]) => u).sort()).toEqual(["/p/app/api/estimate?only_small=true", "/p/app/api/preflight?only_small=true", "/p/app/api/quota"]);
  });

  it("an older orch, with no preflight, shows the rest and no error", async () => {
    const got = await readReview("/p/app", false, serve({ "/api/estimate": estimate }));
    expect(got).toEqual({ estimate, problems: [], quota: [], error: "" });
  });

  it("says what failed and keeps what was read", async () => {
    const get = vi.fn(async (url: string) => {
      if (url.includes("preflight")) return { ok: false, status: 500, json: async () => ({}) } as Response;
      if (url.includes("estimate")) throw new Error("connection refused");
      return { ok: true, status: 200, json: async () => quota } as Response;
    });
    const got = await readReview("/p/app", false, get);
    expect(got).toMatchObject({ estimate: null, problems: [], quota: quota.providers });
    expect(got.error).toContain("connection refused");
  });
});
