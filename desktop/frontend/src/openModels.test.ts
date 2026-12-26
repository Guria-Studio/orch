import { afterEach, describe, expect, it } from "vitest";
import { setLanguage, t } from "./i18n";
import "./i18n/openModels";
import { causeWords, hasSmallRoute, idleWarning, paysRows, stateKey, type OpenServer } from "./openModels";
import type { Metrics, MetricsRow } from "./delivery";

afterEach(() => setLanguage("en"));

const server = (over: Partial<OpenServer> = {}): OpenServer => ({ server: "http://10.0.0.2:8000", state: "up", routes: ["pi/small"], running: 0, pending: 0, idle_s: 600, ...over });

describe("the state of an open model's server", () => {
  it("says answering or down, and nothing for a state it does not know", () => {
    expect(t(stateKey("up")!)).toBe("Server answering");
    expect(t(stateKey("down")!)).toBe("Server down");
    expect(stateKey("warming")).toBeNull();
  });

  it("warns after ten minutes unused, on a server that answers and runs nothing", () => {
    expect(idleWarning(server())).toBe("The server has been unused for 10m. If you pay by the hour, turn it off");
    for (const quiet of [server({ idle_s: 599 }), server({ idle_s: null }), server({ running: 1 }), server({ state: "down" })]) expect(idleWarning(quiet)).toBeNull();
  });

  it("is shown for a project with a small route only", () => {
    expect(hasSmallRoute({ routes: [{ task_size: "small" }, {}] })).toBe(true);
    expect(hasSmallRoute({ routes: [{}] })).toBe(false);
    expect(hasSmallRoute({})).toBe(false);
  });
});

describe("why a task was handed over", () => {
  it.each([
    ["attempt", "the agent kept failing"],
    ["verify", "checks kept failing"],
    ["failed", "the agent kept failing"],
    ["timeout", "it ran out of time"],
    ["stalled", "cut while silent"],
    ["looping", "cut while repeating itself"],
    ["ci", "CI kept failing"],
    ["something new", "it could not do it"],
  ])("%s", (cause, words) => expect(causeWords(cause)).toBe(words));

  it("is said in the app's language", () => {
    setLanguage("es");
    expect(causeWords("attempt")).toBe("el agente siguió fallando");
  });
});

const row = (over: Partial<MetricsRow> = {}): MetricsRow =>
  ({ key: "pi/local/qwen", attempts: 14, tasks: 12, done_tasks: 12, first_attempt: 9, first_attempt_rate: 0.75, handed_over: 3, cost_per_finished_usd: 0.4, estimated_per_finished_usd: 0, agent_s_per_finished: 90, unpriced_attempts: 0, ...over }) as MetricsRow;
const metrics = (...rows: MetricsRow[]): Metrics => ({ total: row(), by_route: rows, by_tier: [] });
const router = { routes: [{ backend: "pi", cli_model: "local/qwen", task_size: "small" }, { backend: "claude", cli_model: "sonnet" }] };

describe("whether the open model pays off", () => {
  it("lists the open model first, with what a finished task cost and took", () => {
    const rows = paysRows(metrics(row({ key: "claude/sonnet", handed_over: 0 }), row()), router)!;
    expect(rows.map((r) => [r.model, r.open])).toEqual([["pi/local/qwen", true], ["claude/sonnet", false]]);
    expect(rows[0]).toMatchObject({ finished: 12, firstTry: 0.75, handed: 3, cost: 0.4, estimated: 0, noPrice: false, agentS: 90, note: null });
  });

  it("draws no conclusion from fewer than ten finished tasks", () => {
    expect(paysRows(metrics(row({ done_tasks: 9 })), router)![0].note).toBe("few");
    expect(paysRows(metrics(row({ done_tasks: 10 })), router)![0].note).toBeNull();
  });

  it("has no cost or time where nothing finished", () => {
    expect(paysRows(metrics(row({ done_tasks: 0, cost_per_finished_usd: 0, agent_s_per_finished: 0 })), router)![0]).toMatchObject({ cost: null, agentS: null, firstTry: null, note: "few" });
  });

  it("tells a model that only takes hand-overs, and one with no attempt", () => {
    expect(paysRows(metrics(row({ tasks: 0, done_tasks: 0 })), router)![0].note).toBe("receives");
    expect(paysRows(metrics(row({ tasks: 0, done_tasks: 0, attempts: 0 })), router)![0].note).toBe("no_attempt");
  });

  it("says no price for an incomplete cost, and not a zero that is only unpriced", () => {
    expect(paysRows(metrics(row({ unpriced_attempts: 2 })), router)![0]).toMatchObject({ cost: 0.4, noPrice: true });
    expect(paysRows(metrics(row({ unpriced_attempts: 2, cost_per_finished_usd: 0 })), router)![0]).toMatchObject({ cost: null, noPrice: true });
    // A model priced at 0 on purpose costs 0.
    expect(paysRows(metrics(row({ cost_per_finished_usd: 0 })), router)![0]).toMatchObject({ cost: 0, noPrice: false });
  });

  it("is null for an orch older than the figures", () => {
    const old = { key: "pi/x", attempts: 1, tasks: 1, done_tasks: 1 } as MetricsRow;
    expect(paysRows({ total: old, by_route: [old], by_tier: [] }, router)).toBeNull();
    expect(paysRows({ total: old, by_route: null, by_tier: null }, router)).toBeNull();
  });
});
