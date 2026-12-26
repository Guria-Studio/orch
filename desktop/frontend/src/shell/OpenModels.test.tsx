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

let models: () => Response;
let router: unknown;
const fetched: string[] = [];
function stub() {
  router = routes;
  fetched.length = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      fetched.push(url);
      return url.endsWith("/api/router") ? json(router) : models();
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
    vi.stubGlobal("fetch", vi.fn(async (url: string) => json(url.endsWith("/api/router") ? routes : url.endsWith("/api/packages") ? [] : answer)));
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
