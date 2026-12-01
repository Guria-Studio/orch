import { describe, expect, it } from "vitest";
import { canInitOrch, toWorkspaces, type ProjectTasks } from "./api";

const project = (id: string, root: string, available = true): ProjectTasks => ({
  project_id: id, project_name: "", root, available, in_progress: 0, blocked: 0, done: 0, tasks: [],
});

describe("toWorkspaces", () => {
  // The folders a person adds are workspaces whether or not they are orch
  // projects: a plain repo is listed (and can hold conversations), with no
  // orch side.
  it("lists plain folders beside orch projects, by name", () => {
    const ws = toWorkspaces([project("api", "/c/api")], [{ root: "/c/landing", reason: "no tasks.json — not an orch project" }]);
    expect(ws.map((w) => [w.name, w.root, w.project?.project_id ?? null])).toEqual([
      ["api", "/c/api", "api"],
      ["landing", "/c/landing", null],
    ]);
  });

  it("keeps an orch project that would not open as a folder, with its reason", () => {
    const [w] = toWorkspaces([{ ...project("x", "/c/x", false), reason: "config load failed" }], []);
    expect(w.project).toBeNull();
    expect(w.reason).toBe("config load failed");
  });
});

describe("canInitOrch", () => {
  // Setting orch up is offered on a plain folder only: an orch project that
  // would not open must be fixed, not initialized over.
  it("offers it on a folder with no tasks.json, never on a project", () => {
    const [plain] = toWorkspaces([], [{ root: "/c/site", reason: "no tasks.json — not an orch project" }]);
    const [broken] = toWorkspaces([{ ...project("x", "/c/x", false), reason: "config load failed" }], []);
    const [ok] = toWorkspaces([project("api", "/c/api")], []);
    expect([canInitOrch(plain), canInitOrch(broken), canInitOrch(ok)]).toEqual([true, false, false]);
  });
});
