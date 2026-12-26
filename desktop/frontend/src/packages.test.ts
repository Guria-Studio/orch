// @vitest-environment jsdom
import { createElement } from "react";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectTasks, Task } from "./api";
import { packageCost, readInTurn, type Package } from "./packages";
import { Packages } from "./shell/Packages";

const task = (id: string, over: Partial<Task> = {}): Task => ({ id, phase: 1, title: id, status: "done", dependencies: [], last_updated: "1", ...over }) as Task;
const project = (tasks: Task[] = [task("F1.1.T1"), task("F1.1.T2")]): ProjectTasks => ({ project_id: "app", project_name: "app", root: "/x/app", available: true, in_progress: 0, blocked: 0, done: 0, tasks });
const pkg = (over: Partial<Package> = {}): Package => ({
  id: "F1.1",
  phase: 1,
  title: "Login",
  tasks: [
    { id: "F1.1.T1", title: "Form", status: "done" },
    { id: "F1.1.T2", title: "Close", status: "done" },
  ],
  ...over,
});
const diff = (path: string, lines = 1) => ({ task_id: "x", base: "main", branch: "b", files: [{ path, additions: lines, deletions: 0, patch: `@@ -0,0 +1,${lines} @@\n${"+added\n".repeat(lines)}` }] });
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

// The dashboard: what /api/packages and each task's diff answer.
function serve(packages: () => Response, diffs: Record<string, () => Response> = {}) {
  const asked: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      asked.push(url);
      const m = /\/api\/task\/([^/]+)\/diff$/.exec(url);
      if (m) return diffs[decodeURIComponent(m[1])]?.() ?? json({ detail: "on no branch here" }, 404);
      return packages();
    }),
  );
  return asked;
}
const show = (p = project(), onSelect = () => {}) => render(createElement(Packages, { project: p, onSelect }));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("Delivery view", () => {
  it("says it is loading, then that there are no packages", async () => {
    serve(() => json([]));
    show();
    expect(screen.getByText("Reading the packages…")).toBeTruthy();
    expect(await screen.findByText("No packages yet")).toBeTruthy();
  });

  it("shows an error with a retry that reads again", async () => {
    let ok = false;
    serve(() => (ok ? json([]) : json({ detail: "boom" }, 500)));
    show();
    expect(await screen.findByText("Could not read the packages: boom")).toBeTruthy();
    ok = true;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("No packages yet")).toBeTruthy();
  });

  it("calls a 404 an older orch", async () => {
    serve(() => json({ error: "not found" }, 404));
    show();
    expect(await screen.findByText("This server's orch is too old for this view")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });

  it("shows nothing for what is absent, and never a zero", async () => {
    serve(() => json([pkg()]));
    show();
    const box = await screen.findByRole("region", { name: "F1.1 Login" });
    expect(within(box).getByText("No verdict yet")).toBeTruthy();
    expect(box.textContent).not.toMatch(/blocking|E2E|Cost|\$|Not reviewed|Another reviewer/);
    expect(screen.queryByText("Does not include Open Code Review")).toBeNull();
  });

  it("shows findings, reasons, E2E, cost and the verdict, agents' text as text", async () => {
    serve(() =>
      json([
        pkg({
          title: "<b>Login</b>",
          verdict: "Verdict: <img src=x> **ready**",
          tasks: [
            { id: "F1.1.T1", title: "Form", status: "done", findings: { blocking: 1, minor: 2 }, review_fallback: "ocr is not installed", e2e: { result: "passed", suite: "smoke", counts: { passed: 3, failed: 0, flaky: 0, skipped: 0 } }, cost_usd: 0.5, cost_estimated: true, cost_partial: true },
            { id: "F1.1.T2", title: "Close", status: "blocked", review_unavailable: "no reviewer", e2e: { result: "needs_person" }, cost_partial: true },
          ],
        }),
      ]),
    );
    show();
    const box = await screen.findByRole("region", { name: "F1.1 <b>Login</b>" });
    for (const text of [
      "1 blocking, 2 minor",
      "Another reviewer was used: ocr is not installed",
      "E2E passed · Smoke flows · 3 passed · 0 failed",
      "Cost: $0.50 · estimated · partial",
      "Not reviewed: no reviewer",
      "E2E needs a person",
      "Cost: unknown",
      "Verdict: <img src=x> **ready**",
    ])
      expect(within(box).getByText(text)).toBeTruthy();
    expect(box.querySelector("img, b, strong")).toBeNull();
    expect(screen.getByText("Does not include Open Code Review")).toBeTruthy();
  });

  it("opens one task's diff, and the task itself", async () => {
    const onSelect = vi.fn();
    const asked = serve(() => json([pkg()]), { "F1.1.T1": () => json(diff("a.go")) });
    show(project(), onSelect);
    fireEvent.click(await screen.findByRole("button", { name: "Diff of F1.1.T1" }));
    expect(await screen.findByText("a.go")).toBeTruthy();
    expect(asked.filter((u) => u.endsWith("/diff"))).toEqual(["/p/app/api/task/F1.1.T1/diff"]);
    fireEvent.click(screen.getByRole("button", { name: "F1.1.T1" }));
    expect(onSelect).toHaveBeenCalledWith("F1.1.T1");
  });

  it("shows the full diff task by task, saying which has none", async () => {
    serve(() => json([pkg()]), { "F1.1.T1": () => json(diff("a.go")) });
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Full diff" }));
    expect(await screen.findByText("a.go")).toBeTruthy();
    expect(await screen.findByText("No diff for F1.1.T2")).toBeTruthy();
    expect(screen.getByText("added")).toBeTruthy(); // a small file opens by itself
  });

  it("leaves a very large file closed until asked for", async () => {
    serve(() => json([pkg()]), { "F1.1.T1": () => json(diff("big.go", 5000)) });
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Full diff" }));
    const file = await screen.findByRole("button", { name: /big\.go/ });
    expect(file.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText("added")).toBeNull();
  });

  it("tells a dropped read from a task with no diff", async () => {
    serve(() => json([pkg()]), { "F1.1.T1": () => json({ detail: "server is offline" }, 502) });
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Full diff" }));
    expect(await screen.findByText("Couldn't read the changes: server is offline")).toBeTruthy();
    expect(screen.queryByText("No diff for F1.1.T1")).toBeNull();
  });

  it("reads again when a task changes, keeping what is open", async () => {
    let title = "Login";
    serve(() => json([pkg({ title })]), { "F1.1.T1": () => json(diff("a.go")) });
    const view = show();
    fireEvent.click(await screen.findByRole("button", { name: "Full diff" }));
    await screen.findByText("a.go");
    title = "Sign in";
    view.rerender(createElement(Packages, { project: project([task("F1.1.T1", { last_updated: "2" }), task("F1.1.T2")]), onSelect: () => {} }));
    expect(await screen.findByText("F1.1 · Sign in")).toBeTruthy();
    expect(screen.getByText("a.go")).toBeTruthy();
  });

  it("keeps what it had when a later read fails", async () => {
    let up = true;
    serve(() => (up ? json([pkg()]) : json({ detail: "server is offline" }, 502)));
    const view = show();
    await screen.findByText("F1.1 · Login");
    up = false;
    view.rerender(createElement(Packages, { project: project([task("F1.1.T1", { last_updated: "2" })]), onSelect: () => {} }));
    expect(await screen.findByText("Could not read the packages: server is offline")).toBeTruthy();
    expect(screen.getByText("F1.1 · Login")).toBeTruthy();
  });
});

describe("packageCost", () => {
  it("adds what is known and says when it is not all of it", () => {
    const t = { id: "a", title: "", status: "done" as const };
    expect(packageCost([t])).toBeNull();
    expect(packageCost([{ ...t, cost_usd: 1, cost_estimated: true }, { ...t, cost_usd: 2 }])).toEqual({ cost_usd: 3, cost_estimated: true, cost_partial: false });
    expect(packageCost([{ ...t, cost_usd: 1 }, t])).toEqual({ cost_usd: 1, cost_estimated: false, cost_partial: true });
    expect(packageCost([{ ...t, cost_usd: 1 }, { ...t, status: "todo" }])).toEqual({ cost_usd: 1, cost_estimated: false, cost_partial: false });
  });
});

describe("readInTurn", () => {
  it("reads one after another and stops when the person leaves", async () => {
    const seen: string[] = [];
    let flying = 0;
    const left = new AbortController();
    await readInTurn(["a", "b", "c"], left.signal, async (id) => {
      expect(++flying).toBe(1);
      await Promise.resolve();
      flying--;
      seen.push(id);
      if (id === "b") left.abort();
    });
    await waitFor(() => expect(seen).toEqual(["a", "b"]));
  });
});
