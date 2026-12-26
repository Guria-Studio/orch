// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks } from "../api";
import type { RouterAnswer } from "../routeList";
import { ProjectSettings } from "./ProjectPanels";
import { RouteList } from "./RouteList";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const project = (id: string, server?: string): ProjectTasks => ({ project_id: id, root: `/Users/me/${id}`, project_name: id, available: true, in_progress: 0, blocked: 0, done: 0, server, tasks: [] });

const answer = (more: Partial<RouterAnswer> = {}): RouterAnswer => ({
  path: "/Users/me/app/.orchestrator/model_router.yaml",
  routes: [
    { key: "pi/qwen", backend: "pi", cli_model: "qwen3-coder", task_size: "small", skills_off: "all" },
    { key: "claude/sonnet", backend: "claude", cli_model: "claude-sonnet" },
  ],
  ...more,
});

const json = (body: unknown) => new Response(JSON.stringify(body));
const serve = (body: unknown) => {
  const fetch = vi.fn(async (_url: string) => json(body));
  vi.stubGlobal("fetch", fetch);
  return fetch;
};

describe("RouteList", () => {
  it("draws the routes in the order of the answer, with the model on hover", async () => {
    const fetch = serve(answer());
    render(<RouteList project={project("app", "ab12")} onOpenFile={() => {}} />);
    const rows = await screen.findAllByRole("listitem");
    expect(rows.map((r) => r.textContent)).toEqual(["pi/qwenpiSmall", "claude/sonnetclaudeNormal"]);
    expect(rows.map((r) => r.getAttribute("title"))).toEqual(["qwen3-coder", "claude-sonnet"]);
    expect(fetch).toHaveBeenCalledWith("/r/ab12/p/app/api/router");
  });

  it("says under a small route that its skills stay on", async () => {
    serve(answer({ routes: [{ key: "g", backend: "gemini", cli_model: "pro", task_size: "small", skills_off: "none" }] }));
    render(<RouteList project={project("app")} onOpenFile={() => {}} />);
    expect((await screen.findByRole("listitem")).textContent).toContain("gemini cannot turn skills off: they stay on.");
  });

  it("shows the answer's error instead of an empty list", async () => {
    serve(answer({ routes: [], error: "model_router.yaml: invalid YAML" }));
    render(<RouteList project={project("app")} onOpenFile={() => {}} />);
    expect(await screen.findByText("model_router.yaml: invalid YAML")).toBeTruthy();
    expect(screen.queryByText("This project has no routes.")).toBeNull();
  });

  it("says a project has no routes", async () => {
    serve(answer({ routes: [] }));
    render(<RouteList project={project("app")} onOpenFile={() => {}} />);
    expect(await screen.findByText("This project has no routes.")).toBeTruthy();
  });

  it("shows why a refused read gave nothing", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response("operator only", { status: 403 })));
    render(<RouteList project={project("app")} onOpenFile={() => {}} />);
    expect(await screen.findByText("operator only")).toBeTruthy();
  });

  it("opens the file by its path inside the folder", async () => {
    serve(answer());
    const onOpenFile = vi.fn();
    render(<RouteList project={project("app")} onOpenFile={onOpenFile} />);
    fireEvent.click(await screen.findByRole("button", { name: "model_router.yaml" }));
    expect(onOpenFile).toHaveBeenCalledWith(".orchestrator/model_router.yaml");
  });

  it("has no button for a file outside the folder", async () => {
    serve(answer({ path: "/Users/me/elsewhere/model_router.yaml" }));
    render(<RouteList project={project("app")} onOpenFile={() => {}} />);
    await screen.findAllByRole("listitem");
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("does not draw another project's late answer", async () => {
    const pending = new Map<string, (r: Response) => void>();
    vi.stubGlobal("fetch", vi.fn((url: string) => new Promise<Response>((done) => pending.set(url, done))));
    const { rerender } = render(<RouteList project={project("old")} onOpenFile={() => {}} />);
    rerender(<RouteList project={project("app")} onOpenFile={() => {}} />);
    await act(async () => pending.get("/p/app/api/router")!(json(answer())));
    await act(async () => pending.get("/p/old/api/router")!(json(answer({ routes: [{ key: "stale", backend: "pi", cli_model: "x" }] }))));
    expect(screen.getAllByRole("listitem")).toHaveLength(2);
    expect(screen.queryByText("stale")).toBeNull();
  });
});

describe("ProjectSettings", () => {
  it("lists the routes under the values of config.yaml", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => json(url.endsWith("/api/router") ? answer() : { path: "/Users/me/app/.orchestrator/config.yaml", values: {} })),
    );
    render(<ProjectSettings project={project("app")} onOpenFile={() => {}} />);
    expect(await screen.findByText("pi/qwen")).toBeTruthy();
    expect(screen.getByText("Routes")).toBeTruthy();
  });
});
