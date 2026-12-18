import { describe, expect, it } from "vitest";
import type { Workspace } from "./api";
import type { ServerInfo } from "./models";
import { groupProjects } from "./sidebarHosts";
import type { SidebarInput } from "./sidebarModel";
import { emptyOverviews } from "./sidebarSnapshot";

const proj = (root: string, name: string, extra: Partial<Workspace> = {}): Workspace => ({ root, name, project: { root } as never, ...extra });
const plain = (root: string, name: string, reason?: string): Workspace => ({ root, name, project: null, reason });
const server = (id: string, name: string, state: string): ServerInfo => ({ id, name, state }) as ServerInfo;

const input = (workspaces: Workspace[], servers: ServerInfo[] = [], over: Partial<SidebarInput> = {}): SidebarInput => ({
  workspaces,
  overviews: emptyOverviews(),
  conversations: [],
  servers: { servers },
  hits: null,
  expanded: new Set(),
  dismissed: {},
  now: 0,
  localLabel: "This Mac",
  ...over,
});

describe("groupProjects", () => {
  it("puts This Mac with 3 projects above devbox with 2", () => {
    const g = groupProjects(
      input(
        [proj("/a", "a"), proj("remote://devbox/x", "x"), proj("/b", "b"), proj("remote://devbox/y", "y"), proj("/c", "c")],
        [server("devbox", "devbox", "connected")],
      ),
    );
    expect(g.map((x) => [x.label, x.projects.length])).toEqual([["This Mac", 3], ["devbox", 2]]);
    expect(g[1].state).toBe("connected");
  });

  it("keeps the order of the servers' first folders", () => {
    const g = groupProjects(
      input([proj("remote://two/a", "a"), proj("remote://one/b", "b")], [server("one", "One", "connected"), server("two", "Two", "connected")]),
    );
    expect(g.map((x) => x.label)).toEqual(["Two", "One"]);
  });

  it("marks an offline server and each of its projects", () => {
    const g = groupProjects(input([proj("remote://d/a", "a"), plain("remote://d/b", "b")], [server("d", "d", "offline")]));
    expect(g[0].state).toBe("offline");
    expect(g[0].projects.map((p) => p.warning)).toEqual(["remote.offline", "remote.offline"]);
  });

  it("uses an invalid tasks.json reason verbatim", () => {
    const g = groupProjects(input([plain("/a", "a", "invalid tasks.json: line 3")]));
    expect(g[0].projects[0].warning).toBe("invalid tasks.json: line 3");
  });

  it("gives a plain folder no warning", () => {
    const g = groupProjects(input([plain("/a", "a", "no tasks.json in /a")]));
    expect(g[0].projects[0].warning).toBeNull();
    expect(g[0].projects[0].orch).toBe(false);
  });

  it("turns an overview errorCode into the warning", () => {
    const overviews = emptyOverviews();
    overviews.byRoot.set("/a", { root: "/a", errorCode: "files.denied" } as never);
    const g = groupProjects(input([proj("/a", "a")], [], { overviews }));
    expect(g[0].projects[0].warning).toBe("files.denied");
  });

  it("marks a project orch", () => {
    expect(groupProjects(input([proj("/a", "a")]))[0].projects[0].orch).toBe(true);
  });

  it("fills the avatar from the name", () => {
    expect(groupProjects(input([proj("/a", "my-app")]))[0].projects[0].avatar.initials).toBe("MA");
  });

  it("keeps only hits and drops an emptied group", () => {
    const hits = new Map([["/a", {}]]) as never;
    const g = groupProjects(input([proj("/a", "a"), proj("/b", "b"), proj("remote://d/c", "c")], [server("d", "d", "connected")], { hits }));
    expect(g.map((x) => x.label)).toEqual(["This Mac"]);
    expect(g[0].projects.map((p) => p.root)).toEqual(["/a"]);
  });
});
