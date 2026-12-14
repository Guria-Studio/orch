import { describe, expect, it, vi } from "vitest";

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Git: {} }));

import { gitRefusal, refusalText, scopeRefusal, statusView } from "./gitStatus";
import type { ScmStatus } from "./scm";
import type { ServerInfo, ServersState } from "./servers";

const status = { isRepo: true, branch: "main", staged: [], changes: [], untracked: [], conflicted: [] } as unknown as ScmStatus;
const srv = (state: string): ServersState => ({
  servers: [{ id: "devbox", name: "devbox", target: "me@devbox", state, lastContact: "10:42" } as unknown as ServerInfo],
});
const remote = "remote://devbox/srv/app";

describe("statusView", () => {
  it("keeps an offline server's last status and marks it offline", () => {
    const v = statusView(remote, status, srv("offline"));
    expect(v.status).toBe(status);
    expect(v.offline?.code).toBe("remote.offline");
    expect(v.offline?.params).toEqual({ server: "devbox", state: "offline", since: "10:42" });
  });
  it("leaves a connected server's status unmarked", () => {
    expect(statusView(remote, status, srv("connected"))).toEqual({ status, offline: null });
  });
  it("leaves a local status unchanged", () => {
    expect(statusView("/work/app", status, { servers: [] })).toEqual({ status, offline: null });
  });
});

describe("refusals", () => {
  it("yields remote.offline for an action on an offline server", () => {
    const r = gitRefusal(remote, srv("reconnecting"));
    expect(r?.code).toBe("remote.offline");
    expect(r?.action).toBe("git");
    expect(typeof refusalText(r!)).toBe("string");
  });
  it("lets local roots act", () => {
    expect(gitRefusal("/work/app", { servers: [] })).toBeNull();
    expect(scopeRefusal("search", "/work/app", { servers: [] })).toBeNull();
  });
  it("refuses quick open and search on an offline scope", () => {
    expect(scopeRefusal("quickOpen", remote, srv("offline"))?.action).toBe("quickOpen");
    expect(scopeRefusal("search", remote, srv("offline"))?.action).toBe("search");
  });
});
