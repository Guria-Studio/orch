import { afterEach, describe, expect, it } from "vitest";
import { ago, canInitOrch, folderServers, forFolders, loadAll, projectBase, toWorkspaces, type LoadDeps, type ProjectTasks } from "./api";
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

  // A folder this Mac added on a server is a workspace like a local one: its
  // orch project when the server's portfolio has it, else a plain folder
  // (its server not connected yet, or not read), named by its last segment.
  it("lists this Mac's server folders, with their project when the server sent it", () => {
    const far = { ...project("far", "remote://ab12cd34/srv/far"), server: "ab12cd34" };
    const ws = toWorkspaces([project("api", "/c/api"), far], [{ root: "remote://ab12cd34/srv/site", reason: "no tasks.json — not an orch project" }], [
      { server: "ab12cd34", path: "/srv/far" },
      { server: "ab12cd34", path: "/srv/site" },
      { server: "ef56ab78", path: "/srv/app" },
    ]);
    expect(ws.map((w) => [w.name, w.root, w.project?.project_id ?? null])).toEqual([
      ["api", "/c/api", "api"],
      ["app", "remote://ef56ab78/srv/app", null],
      ["far", "remote://ab12cd34/srv/far", "far"],
      ["site", "remote://ab12cd34/srv/site", null],
    ]);
    expect(canInitOrch(ws.find((w) => w.name === "site")!)).toBe(true); // orch init runs on the server
    expect(canInitOrch(ws.find((w) => w.name === "app")!)).toBe(false); // nothing known about it yet
  });
});

describe("folderServers", () => {
  it("is each server holding one of this Mac's folders, once, in order", () => {
    expect(folderServers([{ server: "b", path: "/x" }, { server: "a", path: "/y" }, { server: "b", path: "/z" }])).toEqual(["b", "a"]);
    expect(folderServers([])).toEqual([]);
  });
});

describe("forFolders", () => {
  // A server's portfolio covers every client's folders on it; the window keeps
  // only this Mac's (the router refuses the others). Local rows stay as they are.
  it("keeps a server's rows only for the folders this Mac added there", () => {
    const loaded = {
      projects: [project("api", "/c/api"), { ...project("mine", "remote://s1/srv/mine"), server: "s1" }, { ...project("theirs", "remote://s1/srv/theirs"), server: "s1" }],
      unavailable: [{ root: "/c/site", reason: "r" }, { root: "remote://s1/srv/plain", reason: "r" }, { root: "remote://s1/srv/other", reason: "r" }],
    };
    const out = forFolders(loaded, [{ server: "s1", path: "/srv/mine" }, { server: "s1", path: "/srv/plain" }]);
    expect(out.projects.map((p) => p.project_id)).toEqual(["api", "mine"]);
    expect(out.unavailable.map((u) => u.root)).toEqual(["/c/site", "remote://s1/srv/plain"]);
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

describe("projectBase", () => {
  it("is /p/<id> for a local project and /r/<sid>/p/<id> for a remote one", () => {
    expect(projectBase({ project_id: "api" })).toBe("/p/api");
    expect(projectBase({ project_id: "api", server: "s1" })).toBe("/r/s1/p/api");
    expect(projectBase({ project_id: "a b", server: "s/1" })).toBe("/r/s%2F1/p/a%20b");
  });
});

describe("loadAll", () => {
  const row = (id: string) => ({ project_id: id, project_name: id, root: `/c/${id}`, available: true, in_progress: 0, blocked: 0, done: 0 });
  const task = { id: "T1" };
  // A fake dashboard: url -> body, or a function for the ones that misbehave.
  const fake = (routes: Record<string, unknown>) =>
    (async (url: string) => {
      const r = routes[url];
      if (r === undefined) return null;
      return typeof r === "function" ? await (r as () => Promise<unknown>)() : r;
    }) as LoadDeps["get"];
  const never = new AbortController().signal;
  const deps = (get: LoadDeps["get"], deadline: (sid: string) => AbortSignal = () => never): LoadDeps => ({ get, deadline });

  it("lists the local and the answering server's projects, tagged by server, when another rejects", async () => {
    const get = fake({
      "/api/portfolio": { projects: [row("local")], unavailable: null },
      "/p/local/api/tasks": { tasks: [task] },
      "/r/ok/api/portfolio": { projects: [row("far")], unavailable: null },
      "/r/ok/p/far/api/tasks": { tasks: [task] },
      "/r/bad/api/portfolio": () => Promise.reject(new Error("link down")),
    });
    const out = await loadAll(["ok", "bad"], deps(get));
    expect(out.projects.map((p) => [p.project_id, p.server ?? null, p.tasks.length])).toEqual([
      ["local", null, 1],
      ["far", "ok", 1],
    ]);
  });

  it("skips a server past its deadline without holding the rest", async () => {
    const slow = new AbortController();
    const get = fake({
      "/api/portfolio": { projects: [row("local")], unavailable: null },
      "/p/local/api/tasks": { tasks: [] },
      "/r/slow/api/portfolio": () => new Promise(() => {}), // never answers and ignores the signal
      "/r/ok/api/portfolio": { projects: [row("far")], unavailable: null },
      "/r/ok/p/far/api/tasks": { tasks: [] },
    });
    const pending = loadAll(["slow", "ok"], deps(get, (sid) => (sid === "slow" ? slow.signal : never)));
    slow.abort(); // the injected deadline passes
    const out = await pending;
    expect(out.projects.map((p) => p.project_id)).toEqual(["local", "far"]);
  });

  // A server folder that is not an orch project comes back as unavailable,
  // its root qualified by the bridge: kept, so the window can offer orch init.
  it("keeps a server's plain folders beside the local ones", async () => {
    const get = fake({
      "/api/portfolio": { projects: [], unavailable: [{ root: "/c/site", reason: "no tasks.json" }] },
      "/r/ok/api/portfolio": { projects: [], unavailable: [{ root: "remote://ok/srv/plain", reason: "no tasks.json" }] },
    });
    const out = await loadAll(["ok"], deps(get));
    expect(out.unavailable.map((u) => u.root)).toEqual(["/c/site", "remote://ok/srv/plain"]);
  });

  // Only a list that was really read can say a folder is not in it (#980):
  // the portfolio answers nothing with no folders saved, or when none of those
  // saved would open (the status says why), but also when the read failed.
  it.each<[string, Record<string, unknown>, { paths: string[]; error?: string } | null, boolean]>([
    ["the portfolio answered", { "/api/portfolio": { projects: [], unavailable: null } }, { paths: ["/c/a"] }, true],
    ["it serves nothing and no folder is saved", {}, { paths: [] }, true],
    ["it serves nothing because none of those saved opened", {}, { paths: ["/c/a"], error: "matched no directories" }, true],
    ["it answers nothing and those saved did open", {}, { paths: ["/c/a"] }, false],
    ["the saved list was not read either", {}, null, false],
  ])("this Mac's folders count as read when %s: %#", async (_, routes, saved, want) => {
    expect((await loadAll([], { ...deps(fake(routes)), saved: async () => saved })).read).toBe(want);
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

// What the window shows when a read fails, or answers with an older copy.
describe("loadAll, last known", () => {
  const SID = "ab12cd34";
  const t1 = { id: "T1", status: "in-progress" };
  const row = (root: string, more = {}) => ({ project_id: "a", project_name: "a", root, available: true, in_progress: 0, blocked: 0, done: 0, ...more });
  type Answers = Record<string, unknown>;
  // A url answers its value, null when it has none; offline marks those the
  // bridge served from its cache.
  const deps = (answers: Answers, offline: Record<string, string> = {}, asked: string[] = []): LoadDeps => ({
    get: async <T,>(url: string, _signal?: AbortSignal, onOffline?: (since: string) => void) => {
      asked.push(url);
      if (offline[url]) onOffline?.(offline[url]);
      return (answers[url] ?? null) as T | null;
    },
    deadline: () => new AbortController().signal,
    saved: async () => ({ paths: ["/c/a"] }),
  });
  const local = (tasks: unknown[] | null): Answers => ({
    "/api/portfolio": { projects: [row("/c/a", { in_progress: 3, blocked: 2, done: 1 })] },
    ...(tasks && { "/p/a/api/tasks": { tasks } }),
  });
  const remote = (tasks: unknown[]): Answers => ({ [`/r/${SID}/api/portfolio`]: { projects: [row(`remote://${SID}/srv/a`)] }, [`/r/${SID}/p/a/api/tasks`]: { tasks } });

  it("counts from the tasks the cards are drawn from", async () => {
    const got = await loadAll([], deps(local([t1, { id: "T2", status: "done" }])));
    expect(got.projects[0]).toMatchObject({ in_progress: 1, blocked: 0, done: 1 });
    expect(got.projects[0].staleSince).toBeUndefined();
  });

  it("keeps the last tasks when their read fails, with when they were read", async () => {
    const first = await loadAll([], deps(local([t1])));
    const next = await loadAll([], deps(local(null)), first);
    expect(next.projects[0].tasks).toEqual([t1]);
    expect(next.projects[0]).toMatchObject({ in_progress: 1, staleSince: first.projects[0].readAt });
    const again = await loadAll([], deps(local([t1])), next);
    expect(again.projects[0].staleSince).toBeUndefined();
  });

  it("says nothing is known of tasks never read, and counts none", async () => {
    const got = await loadAll([], deps(local(null)));
    expect(got.projects[0]).toMatchObject({ tasks: [], in_progress: 0, blocked: 0, staleSince: "" });
  });

  it("keeps the last rows of a server, or of this Mac, whose portfolio read fails", async () => {
    const first = await loadAll([SID], deps({ ...local([t1]), ...remote([t1]) }));
    const next = await loadAll([SID], deps({}), first);
    expect(next.projects.map((p) => [p.root, p.tasks.length, typeof p.staleSince])).toEqual([
      ["/c/a", 1, "string"],
      [`remote://${SID}/srv/a`, 1, "string"],
    ]);
  });

  it("dates a copy the bridge kept from when the server went", async () => {
    const since = "2026-12-28T10:00:00Z";
    const got = await loadAll([SID], deps(remote([t1]), { [`/r/${SID}/p/a/api/tasks`]: since }));
    expect(got.projects[0].staleSince).toBe(since);
  });

  it("asks a server only for the tasks of this Mac's folders", async () => {
    const asked: string[] = [];
    const answers = {
      [`/r/${SID}/api/portfolio`]: { projects: [row(`remote://${SID}/srv/a`), { ...row(`remote://${SID}/srv/other`), project_id: "other" }] },
    };
    await loadAll([SID], deps(answers, {}, asked), undefined, [`remote://${SID}/srv/a`]);
    expect(asked.filter((u) => u.endsWith("/api/tasks"))).toEqual([`/r/${SID}/p/a/api/tasks`]);
  });
});
