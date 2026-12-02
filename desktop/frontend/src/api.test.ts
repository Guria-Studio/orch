import { afterEach, describe, expect, it } from "vitest";
import { ago, canInitOrch, toWorkspaces, type ProjectTasks } from "./api";
import { setLanguage, type Lang } from "./i18n";

afterEach(() => setLanguage("en"));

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

describe("ago", () => {
  const now = Date.parse("2026-12-02T12:00:00Z");
  const at = (secondsAgo: number) => new Date(now - secondsAgo * 1000).toISOString();
  // Compact, for the narrow "updated" columns, in the window's language.
  it.each([
    ["en", ["now", "3m", "2h", "5d"]],
    ["es", ["ahora", "3min", "2h", "5d"]],
    ["pt", ["agora", "3min", "2h", "5d"]],
  ] as [Lang, string[]][])("says how long ago in %s", (lang, want) => {
    setLanguage(lang);
    expect([at(10), at(180), at(7200), at(5 * 86400)].map((iso) => ago(iso, now))).toEqual(want);
    expect(ago("", now)).toBe("");
  });
});
