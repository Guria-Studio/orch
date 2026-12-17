// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TasksTable } from "./TasksTable";
import { ShowActionsContext, type ShowActions } from "./actions";

afterEach(cleanup);

const shown = (data: object) => ({ id: "s1", component: "tasks", v: 1, at: "2026-12-17T10:00:00Z", source: "orch" as const, data });
const rows = [
  { id: "F2.1.T3", title: "Wire the bridge", status: "blocked", phase: 2, deps: 1 },
  { id: "F2.1.T4", title: "<img src=x onerror=alert(1)>", status: "in-progress", phase: 2, deps: 0 },
  { id: "F2.1.T5", title: "[x](javascript:alert(1))", status: "done", phase: 2, deps: 3 },
];
const actions = (over: Partial<ShowActions> = {}): ShowActions => ({ conversationId: "c1", project: "/p/demo", root: "/r/demo", blocked: "", openTask: vi.fn(), runRequest: vi.fn(), draft: vi.fn(), ...over });
const draw = (data: object, a = actions()) => {
  render(
    <ShowActionsContext.Provider value={a}>
      <TasksTable shown={shown(data)} />
    </ShowActionsContext.Provider>,
  );
  return a;
};

describe("TasksTable", () => {
  it("shows each row's status as a word, and agent-looking text as text", () => {
    draw({ filter: {}, total: 3, rows });
    expect(screen.getByText("Blocked")).toBeTruthy();
    expect(screen.getByText("In progress")).toBeTruthy();
    expect(screen.getByText("Done")).toBeTruthy();
    expect(screen.getByText("<img src=x onerror=alert(1)>")).toBeTruthy();
    expect(screen.getByText("[x](javascript:alert(1))")).toBeTruthy();
    expect(document.querySelector("img")).toBeNull();
    expect(document.querySelector("a")).toBeNull();
  });

  it("opens a task from its row", () => {
    const a = draw({ filter: {}, total: 3, rows });
    fireEvent.click(screen.getByRole("row", { name: "Open F2.1.T3" }));
    expect(a.openTask).toHaveBeenCalledWith("/p/demo", "F2.1.T3");
  });

  it("says how many more matched than it shows", () => {
    draw({ filter: {}, total: 53, rows });
    expect(screen.getByText("and 50 more")).toBeTruthy();
  });

  it("names the status of an empty filter", () => {
    draw({ filter: { status: ["blocked"] }, total: 0, rows: [] });
    expect(screen.getByText("No blocked tasks")).toBeTruthy();
  });

  it("disables opening while the conversation's server is offline, and names why", () => {
    const a = draw({ filter: {}, total: 3, rows }, actions({ blocked: "build-box is offline" }));
    const row = screen.getByRole("row", { name: "Open F2.1.T3" });
    expect(row.getAttribute("aria-disabled")).toBe("true");
    fireEvent.click(row);
    expect(a.openTask).not.toHaveBeenCalled();
    expect(screen.getByText("build-box is offline")).toBeTruthy();
  });
});
