// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { setLanguage } from "../i18n";
import RunReview from "./RunReview";

type Body = Record<string, unknown>;
const estimate = { tasks: ["T1", "T2"], cost_usd: 1.25, wall_s: 600, confidence: "medium" };
const serve = (over: Body = {}) => {
  const by: Body = {
    "/api/estimate": estimate,
    "/api/preflight": [{ code: "program_missing", route: "qwen", detail: "" }],
    "/api/quota": { providers: [{ backend: "claude", windows: [{ window: "five_hour", utilization: 0.4, resets_at: 0 }] }] },
    ...over,
  };
  const read = vi.fn(async (url: string) => {
    const key = Object.keys(by).find((k) => url.includes(k));
    const body = key ? by[key] : undefined;
    return { ok: body !== undefined && body !== "fail", status: body === "fail" ? 500 : body === undefined ? 404 : 200, json: async () => body };
  });
  vi.stubGlobal("fetch", read);
  return read;
};

const mount = () => {
  const onStart = vi.fn();
  const onCancel = vi.fn();
  render(<RunReview base="/p/app" onStart={onStart} onCancel={onCancel} />);
  return { onStart, onCancel };
};
const start = () => screen.getByRole("button", { name: "Start" });

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  setLanguage("en");
});

describe("RunReview", () => {
  it("shows the tasks, the cost, the time, the quota and the problems, which block nothing", async () => {
    serve();
    const { onStart } = mount();
    const sheet = screen.getByRole("dialog", { name: "Before the run" });
    await screen.findByText("qwen: the program is not installed");
    for (const words of ["2 tasks", "$1.25", "10m", "Confidence: medium", "claude", "5h 40%"]) expect(sheet.textContent).toContain(words);
    fireEvent.click(start());
    expect(onStart).toHaveBeenCalledWith({ small: false, stop_after_s: 0 });
  });

  it("starts with the options chosen, and reads again for the small tasks", async () => {
    const read = serve();
    const { onStart } = mount();
    await screen.findByText("2 tasks");
    fireEvent.click(screen.getByRole("checkbox", { name: "Only small tasks" }));
    await vi.waitFor(() => expect(read.mock.calls.map(([u]) => u)).toContain("/p/app/api/preflight?only_small=true"));
    fireEvent.change(screen.getByRole("spinbutton", { name: "Stop starting tasks after (hours)" }), { target: { value: "2" } });
    fireEvent.click(start());
    expect(onStart).toHaveBeenCalledWith({ small: true, stop_after_s: 7200 });
  });

  // #1062
  const gap = { "/api/preflight": [{ code: "claude_commands_missing", route: "", detail: "", commands: ["pnpm test"] }] };

  it("names claude's missing commands and opens the permissions, starting nothing", async () => {
    serve(gap);
    const onPermissions = vi.fn();
    const onStart = vi.fn();
    const onCancel = vi.fn();
    render(<RunReview base="/p/app" onStart={onStart} onCancel={onCancel} onPermissions={onPermissions} asked={async () => []} />);
    await screen.findByText(/not allowed to run pnpm test/);
    fireEvent.click(screen.getByRole("button", { name: "Project permissions" }));
    expect(onPermissions).toHaveBeenCalledTimes(1);
    expect(onStart).not.toHaveBeenCalled();
  });

  it("leaves to the permissions card what it is about to ask", async () => {
    serve(gap);
    render(<RunReview base="/p/app" onStart={vi.fn()} onCancel={vi.fn()} onPermissions={vi.fn()} asked={async () => ["Bash(pnpm test)"]} />);
    await screen.findByText("2 tasks");
    expect(screen.queryByText(/not allowed to run/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Project permissions" })).toBeNull();
  });

  it("shows the review when the permissions' read fails", async () => {
    serve(gap);
    render(<RunReview base="/p/app" onStart={vi.fn()} onCancel={vi.fn()} onPermissions={vi.fn()} asked={() => Promise.reject(new Error("offline"))} />);
    expect(await screen.findByText("2 tasks")).toBeTruthy();
    expect(screen.getByText(/not allowed to run/)).toBeTruthy();
  });

  it("does not wait for a slow permissions' read, and drops what it then names", async () => {
    serve(gap);
    let answer: (rules: string[]) => void = () => {};
    const slow = new Promise<string[]>((resolve) => (answer = resolve));
    render(<RunReview base="/p/app" onStart={vi.fn()} onCancel={vi.fn()} onPermissions={vi.fn()} asked={() => slow} />);
    expect(await screen.findByText("2 tasks")).toBeTruthy();
    expect(screen.getByText(/not allowed to run/)).toBeTruthy();
    await act(async () => answer(["Bash(pnpm test)"]));
    expect(screen.queryByText(/not allowed to run/)).toBeNull();
  });

  it("says when nothing is ready", async () => {
    serve({ "/api/estimate": { ...estimate, tasks: [] }, "/api/preflight": [] });
    mount();
    expect(await screen.findByText("Nothing is ready to run")).toBeTruthy();
  });

  it("says a read failed and still lets the person start", async () => {
    serve({ "/api/preflight": "fail" });
    const { onStart } = mount();
    expect((await screen.findByRole("alert")).textContent).toContain("Could not check the run: HTTP 500");
    fireEvent.click(start());
    expect(onStart).toHaveBeenCalledTimes(1);
  });

  it("Cancel and Escape start nothing", async () => {
    serve();
    const { onStart, onCancel } = mount();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(onCancel).toHaveBeenCalledTimes(2);
    expect(onStart).not.toHaveBeenCalled();
  });
});
