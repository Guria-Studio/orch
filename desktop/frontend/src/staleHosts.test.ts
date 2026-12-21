import { describe, expect, it } from "vitest";
import type { HostState } from "../bindings/github.com/Guria-Studio/orch/desktop/models";
import type { ServerInfo } from "./servers";
import type { HostGroupModel, SidebarModel } from "./sidebarModel";
import { emptyOverviews, type Overviews } from "./sidebarSnapshot";
import { withLastKnown } from "./staleHosts";

const srv = (id: string, state: string): ServerInfo => ({ id, name: id, target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });
const servers = (...s: ServerInfo[]) => ({ servers: s });

const group = (host: string, marker: string, over: Partial<HostGroupModel> = {}): HostGroupModel => ({
  host,
  label: host === "local" ? "This Mac" : host,
  stale: false,
  projects: [{ root: `/${marker}`, name: marker } as unknown as HostGroupModel["projects"][number]],
  ...over,
});
const model = (...groups: HostGroupModel[]): SidebarModel => ({ groups });
const hostState = (host: string, ok: boolean, errorCode?: string): HostState => ({ host, ok, errorCode }) as HostState;
const overviews = (hosts: HostState[], staleSince: Record<string, string> = {}): Overviews => ({
  ...emptyOverviews(),
  hosts: new Map(hosts.map((h) => [h.host, h])),
  staleSince: new Map(Object.entries(staleSince)),
});

const markers = (m: SidebarModel, host: string) => m.groups.find((g) => g.host === host)?.projects.map((p) => p.name);

describe("withLastKnown", () => {
  const live = model(group("local", "live-local"), group("devbox", "live-devbox", { state: "connected" }));
  const last = model(group("local", "old-local"), group("devbox", "old-devbox", { state: "connected" }));

  it("keeps the live group of a connected server that answers ok", () => {
    const out = withLastKnown(live, last, overviews([hostState("devbox", true)]), servers(srv("devbox", "connected")));
    expect(out).toBe(live);
    expect(out.groups[1].stale).toBe(false);
  });

  it("a connected server with no snapshot answer yet is not stale", () => {
    expect(withLastKnown(live, last, emptyOverviews(), servers(srv("devbox", "connected")))).toBe(live);
  });

  it("a disconnected server gets its last-known group, stale since staleSince", () => {
    const o = overviews([hostState("devbox", false, "remote.offline")], { devbox: "2026-12-18T10:00:00Z" });
    const out = withLastKnown({ groups: [live.groups[0], { ...live.groups[1], state: "offline" }] }, last, o, servers(srv("devbox", "offline")));
    const g = out.groups[1];
    expect(markers(out, "devbox")).toEqual(["old-devbox"]);
    expect(g.stale).toBe(true);
    expect(g.since).toBe("2026-12-18T10:00:00Z");
    expect(g.state).toBe("offline"); // the dot says what is true now
    expect(markers(out, "local")).toEqual(["live-local"]);
  });

  it("a server that is not in the list at all counts as away", () => {
    const out = withLastKnown(live, last, emptyOverviews(), servers(), "2026-12-18T09:00:00Z");
    expect(markers(out, "devbox")).toEqual(["old-devbox"]);
    expect(out.groups[1].since).toBe("2026-12-18T09:00:00Z"); // staleSince missing: the saved time
  });

  it("a server whose HostState is remote.protocol is treated the same", () => {
    const o = overviews([hostState("devbox", false, "remote.protocol")], { devbox: "2026-12-18T11:00:00Z" });
    const out = withLastKnown(live, last, o, servers(srv("devbox", "connected")));
    expect(markers(out, "devbox")).toEqual(["old-devbox"]);
    expect(out.groups[1]).toMatchObject({ stale: true, since: "2026-12-18T11:00:00Z" });
  });

  it("staleSince wins over the saved time", () => {
    const o = overviews([hostState("devbox", false)], { devbox: "2026-12-18T10:00:00Z" });
    const out = withLastKnown(live, last, o, servers(srv("devbox", "offline")), "2026-12-17T00:00:00Z");
    expect(out.groups[1].since).toBe("2026-12-18T10:00:00Z");
  });

  it("with no last-known group the live one stays, marked stale", () => {
    const o = overviews([hostState("devbox", false)], { devbox: "2026-12-18T10:00:00Z" });
    const out = withLastKnown(live, model(group("local", "old-local")), o, servers(srv("devbox", "offline")));
    expect(markers(out, "devbox")).toEqual(["live-devbox"]);
    expect(out.groups[1]).toMatchObject({ stale: true, since: "2026-12-18T10:00:00Z" });
    expect(withLastKnown(live, null, o, servers(srv("devbox", "offline"))).groups[1].stale).toBe(true);
  });

  it("the local group is never stale", () => {
    const o = overviews([hostState("local", false, "x")], { local: "2026-12-18T10:00:00Z" });
    const out = withLastKnown(live, last, o, servers());
    expect(out.groups[0]).toBe(live.groups[0]);
    expect(out.groups[0].stale).toBe(false);
  });

  it("reconnecting replaces the stale group with the live one", () => {
    const away = overviews([hostState("devbox", false)], { devbox: "2026-12-18T10:00:00Z" });
    expect(withLastKnown(live, last, away, servers(srv("devbox", "offline"))).groups[1].stale).toBe(true);
    const back = overviews([hostState("devbox", true)]);
    const out = withLastKnown(live, last, back, servers(srv("devbox", "connected")));
    expect(markers(out, "devbox")).toEqual(["live-devbox"]);
    expect(out.groups[1].stale).toBe(false);
    expect(out.groups[1].since).toBeUndefined();
  });
});
