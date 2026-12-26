// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import { setLanguage } from "../i18n";
import { OpenModels, type Scheduler } from "./OpenModels";
import { Packages } from "./Packages";

const project = { project_id: "app", project_name: "app", root: "/Users/me/app", tasks: [] } as unknown as ProjectTasks;
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Git: {}, Files: {} }));
vi.mock("@wailsio/runtime", () => ({ Browser: {}, Clipboard: {}, Events: { On: () => () => {} } }));

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const routes = { routes: [{ key: "pi/small", backend: "pi", cli_model: "local/qwen", task_size: "small" }] };
const server = { server: "http://10.0.0.2:8000", state: "up", routes: ["pi/small"], running: 0, pending: 2, idle_s: 900 };
const answer = { servers: [server], handovers: [{ task: "T4", from: "pi/small", to: "claude/sonnet", cause: "verify", at: "2026-12-26T09:00:00Z" }] };

const figures = { attempts: 14, tasks: 12, done_tasks: 12, first_attempt: 9, first_attempt_rate: 0.75, handed_over: 3, cost_per_finished_usd: 0.4, estimated_per_finished_usd: 0.1, agent_s_per_finished: 90, unpriced_attempts: 0 };
const paid = { total: figures, by_route: [{ ...figures, key: "pi/local/qwen" }], by_tier: [] };

let models: () => Response;
let metrics: () => Response;
let router: unknown;
const fetched: string[] = [];
function stub() {
  router = routes;
  metrics = () => json(paid);
  fetched.length = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      fetched.push(url);
      return url.endsWith("/api/router") ? json(router) : url.endsWith("/api/agent-metrics") ? metrics() : models();
    }),
  );
}

// A clock the test turns by hand.
let tick: () => void = () => {};
const scheduler: Scheduler = { every: (_ms, fn) => ((tick = fn), () => {}) };
const hidden = (yes: boolean) => Object.defineProperty(document, "visibilityState", { configurable: true, value: yes ? "hidden" : "visible" });
const flush = () => act(async () => {});
const mount = async (onSelect = vi.fn()) => {
  render(<OpenModels project={project} onSelect={onSelect} scheduler={scheduler} />);
  await flush();
  await flush();
  return onSelect;
};
const asks = () => fetched.filter((u) => u.endsWith("/api/open-models")).length;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  hidden(false);
  setLanguage("en");
});

describe("the open models panel", () => {
  it("says each server's state and tasks, the idle warning and the hand-overs", async () => {
    stub();
    models = () => json(answer);
    const onSelect = await mount();
    expect(screen.getByRole("heading", { name: "Open models" })).toBeTruthy();
    expect(screen.getByText("Server answering")).toBeTruthy();
    expect(screen.getByText("0 running · 2 waiting")).toBeTruthy();
    expect(screen.getByText("The server has been unused for 15m. If you pay by the hour, turn it off")).toBeTruthy();
    expect(screen.getByText("T4 went from pi/small to claude/sonnet: checks kept failing")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /T4 went from/ }));
    expect(onSelect).toHaveBeenCalledWith("T4");
    expect(fetched).toContain("/p/app/api/open-models");
  });

  it("says plainly that a server is down and what orch does meanwhile", async () => {
    stub();
    models = () => json({ servers: [{ ...server, state: "down" }], handovers: [] });
    await mount();
    expect(screen.getByText("Server down")).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toMatch(/A run keeps these tasks waiting.*no attempt.*not moved to another model/);
    expect(screen.queryByText(/unused for/)).toBeNull();
    expect(screen.getByText("No task has been handed over")).toBeTruthy();
  });

  it("has a state for no server to check, in three languages", async () => {
    stub();
    models = () => json({ servers: [], handovers: [] });
    await mount();
    expect(screen.getByText(/No server address to check/)).toBeTruthy();
    act(() => setLanguage("es"));
    expect(screen.getByRole("heading", { name: "Modelos abiertos" })).toBeTruthy();
    act(() => setLanguage("pt"));
    expect(screen.getByRole("heading", { name: "Modelos abertos" })).toBeTruthy();
  });

  it("says the server's orch is too old", async () => {
    stub();
    models = () => json({ detail: "Not Found" }, 404);
    await mount();
    expect(screen.getByText("This server's orch is too old for this view")).toBeTruthy();
  });

  it("says why a read failed and reads again on Refresh", async () => {
    stub();
    models = () => json({ detail: "could not read the project's open models" }, 500);
    await mount();
    expect(screen.getByRole("alert").textContent).toBe("Could not read the models: could not read the project's open models");
    models = () => json(answer);
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    await flush();
    await flush();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByText("Server answering")).toBeTruthy();
  });

  it("is a section of the Delivery view", async () => {
    stub();
    vi.stubGlobal("fetch", vi.fn(async (url: string) => json(url.endsWith("/api/router") ? routes : url.endsWith("/api/packages") ? [] : url.endsWith("/api/agent-metrics") ? paid : answer)));
    render(<Packages project={project} onSelect={() => {}} />);
    expect(await screen.findByRole("heading", { name: "Open models" })).toBeTruthy();
  });

  it("is not there for a project with no small route", async () => {
    stub();
    router = { routes: [{ key: "claude/opus" }] };
    models = () => json(answer);
    await mount();
    expect(screen.queryByRole("heading", { name: "Open models" })).toBeNull();
    expect(asks()).toBe(0);
  });

  it("refreshes while shown, and not while the window is hidden", async () => {
    stub();
    models = () => json(answer);
    await mount();
    expect(asks()).toBe(1);
    await act(async () => tick());
    await flush();
    expect(asks()).toBe(2);
    hidden(true);
    await act(async () => tick());
    await flush();
    expect(asks()).toBe(2);
  });
});

describe("does the open model pay off", () => {
  const cells = () => screen.getAllByRole("cell").map((c) => c.textContent);

  it("says per model what a finished task cost and took, and how many went to a stronger one", async () => {
    stub();
    models = () => json(answer);
    await mount();
    expect(screen.getByRole("heading", { name: "Does the open model pay off?" })).toBeTruthy();
    expect(screen.getAllByRole("columnheader").map((c) => c.textContent)).toEqual(["Model", "Cost per finished task", "Agent time per finished task", "Sent to a stronger model", "Finished", "Right the first time"]);
    expect(cells()).toEqual(["pi/local/qwenOpen model", "$0.40$0.10 of it estimated", "1m 30s", "3", "12", "75%"]);
    expect(screen.getByText(/counts on the model it started on/)).toBeTruthy();
  });

  it("says too few tasks, no price, and estimated", async () => {
    stub();
    models = () => json(answer);
    metrics = () => json({ ...paid, by_route: [{ ...figures, key: "pi/local/qwen", done_tasks: 4, unpriced_attempts: 1, estimated_per_finished_usd: 0.4 }] });
    await mount();
    expect(cells().slice(0, 2)).toEqual(["pi/local/qwenOpen modelToo few tasks to compare", "$0.40estimatedno price"]);
  });

  it("has an empty, an old-orch and an error state, and keeps the servers", async () => {
    stub();
    models = () => json(answer);
    metrics = () => json({ total: { ...figures, attempts: 0 }, by_route: [], by_tier: [] });
    await mount();
    expect(screen.getByText("No attempts recorded yet")).toBeTruthy();
    cleanup();
    metrics = () => json({ total: { attempts: 1 }, by_route: [{ key: "pi/x" }], by_tier: [] });
    await mount();
    expect(screen.getByText("This server's orch is too old for this view")).toBeTruthy();
    cleanup();
    metrics = () => json({ detail: "could not read the project's metrics" }, 500);
    await mount();
    expect(screen.getByRole("alert").textContent).toBe("Could not read the figures: could not read the project's metrics");
    expect(screen.getByText("Server answering")).toBeTruthy();
  });

  it("is said in Spanish", async () => {
    stub();
    models = () => json(answer);
    await mount();
    act(() => setLanguage("es"));
    expect(screen.getByRole("heading", { name: "¿Conviene el modelo abierto?" })).toBeTruthy();
    expect(screen.getByRole("columnheader", { name: "Pasaron a un modelo más fuerte" })).toBeTruthy();
  });
});
