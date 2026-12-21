import { describe, expect, it } from "vitest";
import type { ServerInfo } from "./servers";
import { serverItem, serverLabel, serverText, terminalsItem, terminalsLabel, terminalsText } from "./statusBarServer";

const srv = (id: string, name: string, state: string, extra: Partial<ServerInfo> = {}): ServerInfo => ({
  id,
  name,
  target: `me@${name}`,
  state,
  step: "",
  progress: 0,
  lastContact: "",
  os: "",
  arch: "",
  home: "",
  ...extra,
});

describe("serverItem", () => {
  it("is null with no server configured", () => {
    expect(serverItem("/Users/me/app", [])).toBeNull();
    expect(serverItem("remote://devbox/srv/app", [])).toBeNull();
  });

  it("names the server of a remote root and its state", () => {
    const i = serverItem("remote://devbox/srv/app", [srv("devbox", "devbox", "reconnecting")]);
    expect(i).toMatchObject({ kind: "remote", id: "devbox", name: "devbox", state: "reconnecting", reason: "" });
  });

  it("carries the reason of an offline server", () => {
    const i = serverItem("remote://devbox/srv/app", [srv("devbox", "devbox", "offline", { error: "connection refused" })]);
    expect(i).toMatchObject({ kind: "remote", state: "offline", reason: "connection refused" });
  });

  it("counts the connected servers for a local root", () => {
    const servers = [srv("a", "a", "connected"), srv("b", "b", "connected"), srv("c", "c", "offline")];
    expect(serverItem("/Users/me/app", servers)).toEqual({ kind: "local", connected: 2, total: 3 });
  });

  it("reads a server it has not heard of as offline", () => {
    expect(serverItem("remote://ghost/x", [srv("a", "a", "connected")])).toMatchObject({ kind: "remote", name: "ghost", state: "offline" });
  });
});

describe("labels", () => {
  it("says the state word beside the server's name", () => {
    const i = serverItem("remote://devbox/srv", [srv("devbox", "devbox", "reconnecting")])!;
    expect(serverText(i)).toBe("devbox reconnecting");
    expect(serverLabel(i)).toContain("reconnecting");
  });

  it("says the summary for a local root and puts the reason in an offline label", () => {
    const servers = [srv("a", "a", "connected"), srv("b", "b", "connected"), srv("c", "c", "offline", { error: "no route" })];
    expect(serverText(serverItem("/x", servers)!)).toBe("2/3 servers");
    expect(serverLabel(serverItem("remote://c/x", servers)!)).toContain("no route");
  });
});

describe("terminalsItem", () => {
  it("counts the window's terminals for a local root", () => {
    const i = terminalsItem("/Users/me/app", 2, null)!;
    expect(i).toEqual({ kind: "local", count: 2, asOf: null, stale: false });
    expect(terminalsText(i)).toBe("2 terminals");
  });

  it("counts the server's sessions for a remote root, and nothing before it was read", () => {
    expect(terminalsItem("remote://devbox/srv", 5, null)).toBeNull();
    const i = terminalsItem("remote://devbox/srv", 5, { count: 3, asOf: 1_700_000_000_000, stale: false })!;
    expect(i).toMatchObject({ kind: "remote", count: 3 });
    expect(terminalsText(i)).toBe("3 sessions");
  });

  it("adds 'as of' to a stale count only", () => {
    const fresh = terminalsItem("remote://devbox/srv", 0, { count: 3, asOf: 1_700_000_000_000, stale: false })!;
    const stale = terminalsItem("remote://devbox/srv", 0, { count: 3, asOf: 1_700_000_000_000, stale: true })!;
    expect(terminalsLabel(fresh)).toBe("3 sessions");
    expect(terminalsLabel(stale)).toContain("as of");
  });
});
