import { describe, expect, it } from "vitest";
import type { Workspace } from "./api";
import { isMissing, type KnownRoots } from "./knownRoots";

const ws = (root: string): Workspace => ({ root, name: root, project: null });
const known = (patch: Partial<KnownRoots> = {}): KnownRoots => ({
  workspaces: [ws("/w/a"), ws("remote://ab12cd34/srv/far")],
  opened: new Map(),
  localRead: true,
  remoteRead: true,
  ...patch,
});

describe("isMissing", () => {
  it.each([
    ["a folder of this Mac", "/w/a", false],
    ["one no longer added", "/w/gone", true],
    ["a folder inside an added one", "/w/a/sub", true],
    ["a server folder", "remote://ab12cd34/srv/far", false],
    ["the same path on another server", "remote://ffffffff/srv/far", true],
    ["the same path on this Mac", "/srv/far", true],
    ["a task's worktree", "/w/a.worktrees/T1", false],
    ["a task's worktree, the older layout", "/w/a/.worktrees/T1", false],
    ["a task's worktree on a server", "remote://ab12cd34/srv/far.worktrees/T1", false],
    ["the worktree of a project no longer added", "/w/gone.worktrees/T1", true],
    ["no folder at all", "", false],
  ])("%s", (_, root, want) => expect(isMissing(root, known())).toBe(want));

  it("a worktree opened this session goes with its project", () => {
    const opened = new Map([["/elsewhere/T1", { projectRoot: "/w/a", taskId: "T1" }]]);
    expect(isMissing("/elsewhere/T1", known({ opened }))).toBe(false);
    expect(isMissing("/elsewhere/T1", known({ opened, workspaces: [] }))).toBe(true);
  });

  it("says nothing of a host whose folders were not read", () => {
    expect(isMissing("/w/gone", known({ localRead: false }))).toBe(false);
    expect(isMissing("remote://ab12cd34/srv/gone", known({ localRead: false }))).toBe(true);
    expect(isMissing("remote://ab12cd34/srv/gone", known({ remoteRead: false }))).toBe(false);
    expect(isMissing("/w/gone", known({ remoteRead: false }))).toBe(true);
  });
});
