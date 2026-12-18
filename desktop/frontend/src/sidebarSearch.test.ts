import { describe, expect, it } from "vitest";
import type { Workspace } from "./api";
import type { Conversation } from "./chat";
import type { FolderOverview } from "./models";
import { sidebarMatches } from "./sidebarSearch";
import { emptyOverviews, type Overviews } from "./sidebarSnapshot";

const ws = (root: string, name: string): Workspace => ({ root, name, project: null });
const chat = (id: string, projectId: string, title: string) => ({ id, projectId, root: projectId, title, busy: false }) as unknown as Conversation;
const overview = (root: string, worktrees: { taskId: string; root: string; branch: string }[]) => ({ root, orch: true, worktrees }) as unknown as FolderOverview;
const withOverviews = (...os: FolderOverview[]): Overviews => ({ ...emptyOverviews(), byRoot: new Map(os.map((o) => [o.root, o])) });

const app = ws("/me/app", "app");
const api = ws("/me/api", "api");
const remote = ws("remote://ab12cd34/srv/web", "web");

describe("sidebarMatches", () => {
  it("an empty or blank query is null", () => {
    expect(sidebarMatches("", [app], [], emptyOverviews())).toBeNull();
    expect(sidebarMatches("   ", [app], [], emptyOverviews())).toBeNull();
  });

  it("a project's name matches self", () => {
    const hits = sidebarMatches("ap", [app, api], [], emptyOverviews());
    expect(hits?.get("/me/app")?.self).toBe(true);
    expect(hits?.get("/me/api")?.self).toBe(true);
    expect(sidebarMatches("app", [app, api], [], emptyOverviews())?.has("/me/api")).toBe(false);
  });

  it("an untitled conversation matches its fallback title", () => {
    const hits = sidebarMatches("new conv", [app], [chat("c1", "/me/app", "")], emptyOverviews());
    expect([...(hits?.get("/me/app")?.conversations ?? [])]).toEqual(["c1"]);
    expect(hits?.get("/me/app")?.self).toBe(false);
  });

  it("a branch substring matches that worktree's root", () => {
    const o = withOverviews(overview("/me/app", [{ taskId: "F1.T1", root: "/wt/f1", branch: "orch/F1.T1" }, { taskId: "F2.T1", root: "/wt/f2", branch: "feat/login" }]));
    const hits = sidebarMatches("login", [app], [], o);
    expect([...(hits?.get("/me/app")?.worktrees ?? [])]).toEqual(["/wt/f2"]);
  });

  it("a task id matches its worktree", () => {
    const o = withOverviews(overview("/me/app", [{ taskId: "F1.T1", root: "/wt/f1", branch: "x" }, { taskId: "F2.T1", root: "/wt/f2", branch: "y" }]));
    const hits = sidebarMatches("f2.t1", [app], [], o);
    expect([...(hits?.get("/me/app")?.worktrees ?? [])]).toEqual(["/wt/f2"]);
  });

  it("a remote project's worktree matches by branch", () => {
    const o = withOverviews(overview(remote.root, [{ taskId: "R1", root: "remote://ab12cd34/wt/r1", branch: "fix/ssh" }]));
    const hits = sidebarMatches("ssh", [app, remote], [], o);
    expect([...(hits?.get(remote.root)?.worktrees ?? [])]).toEqual(["remote://ab12cd34/wt/r1"]);
    expect(hits?.has("/me/app")).toBe(false);
  });

  it("a match is case-insensitive", () => {
    const hits = sidebarMatches("FIX THE", [app], [chat("c1", "/me/app", "Fix the build")], emptyOverviews());
    expect(hits?.get("/me/app")?.conversations.has("c1")).toBe(true);
  });

  it("a string nothing matches gives an empty map", () => {
    const hits = sidebarMatches("zzz", [app, remote], [chat("c1", "/me/app", "hello")], withOverviews(overview("/me/app", [{ taskId: "T", root: "/wt", branch: "b" }])));
    expect(hits).not.toBeNull();
    expect(hits?.size).toBe(0);
  });
});
