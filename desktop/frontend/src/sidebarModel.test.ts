import { describe, expect, it } from "vitest";
import type { Workspace } from "./api";
import type { FolderOverview } from "./models";
import type { ServerInfo } from "./servers";
import { buildSidebar, type SidebarInput } from "./sidebarModel";
import type { SearchHits } from "./sidebarSearch";
import { emptyOverviews } from "./sidebarSnapshot";

const srv = (id: string, name: string): ServerInfo => ({ id, name, target: "u@h", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });

const LOCAL = "/Users/me/app";
const REMOTE = "remote://devbox/srv/api";

const workspaces: Workspace[] = [
  { root: REMOTE, name: "api", project: null },
  { root: LOCAL, name: "app", project: null },
];

function input(extra: Partial<SidebarInput> = {}): SidebarInput {
  return {
    workspaces,
    overviews: emptyOverviews(),
    conversations: [],
    servers: { servers: [srv("devbox", "devbox")] },
    hits: null,
    expanded: new Set(),
    dismissed: {},
    now: 0,
    localLabel: "This Mac",
    ...extra,
  };
}

const overviewOn = (root: string, branch: string) => ({ root, checkout: { branch, repo: true, worktree: false }, orch: false, worktrees: [], prs: { state: "ok" } }) as unknown as FolderOverview;

describe("buildSidebar", () => {
  it("groups a local and a server folder", () => {
    const m = buildSidebar(input());
    expect(m.groups.map((g) => [g.host, g.label])).toEqual([
      ["local", "This Mac"],
      ["devbox", "devbox"],
    ]);
    expect(m.groups[0].projects.map((p) => p.root)).toEqual([LOCAL]);
    expect(m.groups[1].projects.map((p) => p.root)).toEqual([REMOTE]);
  });

  it("checkout row carries the overview's branch", () => {
    const overviews = { ...emptyOverviews(), byRoot: new Map([[LOCAL, overviewOn(LOCAL, "develop")]]) };
    const p = buildSidebar(input({ overviews })).groups[0].projects[0];
    expect(p.checkout.key).toBe(`checkout:${LOCAL}`);
    expect(p.checkout.branch).toBe("develop");
    expect(p.checkout.repo).toBe(true);
    expect(p.prState).toBe("ok");
  });

  it("a folder without an overview has no branch and a pending PR state", () => {
    const p = buildSidebar(input()).groups[0].projects[0];
    expect(p.checkout.branch).toBe("");
    expect(p.checkout.repo).toBe(false);
    expect(p.prState).toBe("pending");
  });

  it("search hits filter projects", () => {
    const hits: SearchHits = new Map([[REMOTE, { self: true, conversations: new Set(), worktrees: new Set() }]]);
    const m = buildSidebar(input({ hits }));
    expect(m.groups.map((g) => g.host)).toEqual(["devbox"]);
    expect(m.groups[0].projects.map((p) => p.root)).toEqual([REMOTE]);
  });

  const T7_ROOT = `${LOCAL}/.orch/worktrees/T7`;
  const withOverview = (o: FolderOverview) => ({ ...emptyOverviews(), byRoot: new Map([[LOCAL, o]]) });
  const orchOverview = (orch: boolean, worktrees: unknown[]) =>
    ({ root: LOCAL, checkout: { branch: "develop", repo: true, worktree: false }, orch, worktrees, prs: { state: "ok" } }) as unknown as FolderOverview;

  it("an orch project lists its task worktrees as rows", () => {
    const o = orchOverview(true, [{ taskId: "T7", root: T7_ROOT, branch: "orch/T7", legacy: false, headAt: "" }]);
    const p = buildSidebar(input({ overviews: withOverview(o) })).groups[0].projects[0];
    expect(p.worktrees).toHaveLength(1);
    const row = p.worktrees[0];
    expect(row).toMatchObject({ kind: "worktree", branch: "orch/T7", taskId: "T7", root: T7_ROOT, projectRoot: LOCAL, repo: true });
    expect(row.agents).toEqual([]);
    expect(p.hidden).toEqual([]);
    expect(p.showHint).toBe(false);
  });

  it("a plain folder gets no worktree rows", () => {
    const o = orchOverview(false, [{ taskId: "T7", root: T7_ROOT, branch: "orch/T7", legacy: false, headAt: "" }]);
    expect(buildSidebar(input({ overviews: withOverview(o) })).groups[0].projects[0].worktrees).toEqual([]);
  });

  it("a project without an overview has no worktree rows and keeps its checkout row", () => {
    const p = buildSidebar(input()).groups[0].projects[0];
    expect(p.worktrees).toEqual([]);
    expect(p.checkout.key).toBe(`checkout:${LOCAL}`);
  });
});
