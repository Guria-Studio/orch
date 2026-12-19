import { describe, expect, it } from "vitest";
import { canAct, guardedActions, hostTone, initialServers, needsAnswer, remoteGuard, serversAction, serversReducer, serverToasts, stateOf, type ServerInfo } from "./servers";

const info = (over: Partial<ServerInfo> = {}): ServerInfo => ({
  id: "ab12cd34", name: "box", target: "u@h", state: "connecting", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...over,
});

describe("serversReducer", () => {
  it("adds a server on its first event and updates it by id after", () => {
    let s = serversReducer(initialServers, info());
    expect(s.servers).toHaveLength(1);
    s = serversReducer(s, info({ state: "connected" }));
    s = serversReducer(s, info({ id: "ee55ff66", name: "other" }));
    expect(s.servers.map((x) => x.id)).toEqual(["ab12cd34", "ee55ff66"]);
    expect(s.servers[0].state).toBe("connected");
  });
  it("does not mutate the previous state", () => {
    const s0 = serversReducer(initialServers, info());
    serversReducer(s0, info({ state: "offline" }));
    expect(s0.servers[0].state).toBe("connecting");
  });
});

describe("stateOf", () => {
  const s = serversReducer(initialServers, info({ state: "reconnecting" }));
  it("returns the server's state for a remote root", () => {
    expect(stateOf("remote://ab12cd34/srv/app", s)).toBe("reconnecting");
  });
  it("returns none for a local root and for an unknown server", () => {
    expect(stateOf("/Users/me/app", s)).toBeUndefined();
    expect(stateOf("remote://zzzz/srv", s)).toBeUndefined();
  });
});

describe("canAct", () => {
  const at = (state: string) => serversReducer(initialServers, info({ state, lastContact: "2026-12-13T10:00:00Z" }));
  it("is ok for a local root and for a connected server", () => {
    expect(canAct("/Users/me/app", initialServers)).toEqual({ ok: true });
    expect(canAct("remote://ab12cd34/srv/app", at("connected"))).toEqual({ ok: true });
  });
  it("refuses a reconnecting or offline server's root with its params", () => {
    for (const state of ["reconnecting", "offline"]) {
      expect(canAct("remote://ab12cd34/srv/app", at(state))).toEqual({
        ok: false,
        code: "remote.offline",
        params: { server: "box", state, since: "2026-12-13T10:00:00Z" },
      });
    }
  });
  it("refuses a server not heard of as offline", () => {
    expect(canAct("remote://zzzz/srv", initialServers)).toEqual({
      ok: false, code: "remote.offline", params: { server: "zzzz", state: "offline", since: "" },
    });
  });
});

describe("remoteGuard", () => {
  const at = (state: string) => serversReducer(initialServers, info({ state, lastContact: "2026-12-13T10:00:00Z" }));
  const remote = "remote://ab12cd34/srv/app";
  it("refuses every guarded action on an offline server's root, with its params", () => {
    for (const state of ["connecting", "reconnecting", "offline"]) {
      for (const action of guardedActions) {
        expect(remoteGuard(action, remote, at(state))).toEqual({
          ok: false, action, code: "remote.offline", params: { server: "box", state, since: "2026-12-13T10:00:00Z" },
        });
      }
    }
  });
  it("allows every guarded action on local roots and connected servers", () => {
    for (const action of guardedActions) {
      expect(remoteGuard(action, "/Users/me/app", at("offline"))).toEqual({ ok: true });
      expect(remoteGuard(action, remote, at("connected"))).toEqual({ ok: true });
    }
  });
  it("covers save, git, search, quick open and new terminal", () => {
    expect([...guardedActions]).toEqual(["save", "git", "search", "quickOpen", "newTerminal"]);
  });
});

describe("serversReducer detail", () => {
  it("an installing event keeps its step, progress and url", () => {
    const s = serversReducer(initialServers, info({ step: "installing", progress: 0.4, url: "https://x/y" }));
    expect(s.servers[0]).toMatchObject({ step: "installing", progress: 0.4, url: "https://x/y" });
  });
  it("an upgrade ask is kept until an event without it answers it", () => {
    const ask = { from: "v1", to: "v2", sessions: [] };
    let s = serversReducer(initialServers, info({ upgrade: ask }));
    s = serversReducer(s, info({ upgrade: ask, progress: 0.1 }));
    expect(s.servers[0].upgrade).toEqual(ask);
    s = serversReducer(s, info());
    expect(s.servers[0].upgrade).toBeUndefined();
  });
  it("keeps notices and the offline reason", () => {
    const s = serversReducer(initialServers, info({ state: "offline", errorCode: "ssh.dns", params: { host: "h" }, notices: [{ code: "n.x" }] }));
    expect(s.servers[0]).toMatchObject({ errorCode: "ssh.dns", params: { host: "h" }, notices: [{ code: "n.x" }] });
  });
});

describe("serverToasts", () => {
  it("says a new error once, with the server's name, its code and the Go text as detail", () => {
    const failed = info({ state: "offline", errorCode: "test.no_key", error: "cannot resolve h", params: { host: "h" } }); // no code.* key: the Go text shows
    expect(serverToasts(info(), failed)).toEqual([
      { kind: "error", text: "box: cannot resolve h", detail: "cannot resolve h", code: "test.no_key", params: { host: "h" } },
    ]);
    // The same error again (another event of the same server) says nothing.
    expect(serverToasts(failed, { ...failed, step: "x" })).toEqual([]);
    // Another error, or the same code with other params, is new.
    expect(serverToasts(failed, { ...failed, params: { host: "g" } })).toHaveLength(1);
    expect(serverToasts(failed, { ...failed, errorCode: "ssh.auth" })).toHaveLength(1);
  });

  it("says each notice the server did not have before, as a warning", () => {
    const one = info({ state: "connected", notices: [{ code: "n.a", params: null }] });
    expect(serverToasts(info(), one)).toMatchObject([{ kind: "warning", code: "n.a", text: "box: n.a" }]);
    expect(serverToasts(one, one)).toEqual([]);
    const two = info({ state: "connected", notices: [{ code: "n.a" }, { code: "n.b" }] });
    expect(serverToasts(one, two).map((t) => t.code)).toEqual(["n.b"]);
  });

  it("says what a server heard of for the first time carries, and nothing for a quiet one", () => {
    expect(serverToasts(undefined, info({ errorCode: "ssh.dns", error: "x" }))).toHaveLength(1);
    expect(serverToasts(undefined, info())).toEqual([]);
  });
});

describe("serversAction", () => {
  it("adds and updates on a server event, and drops a removed server", () => {
    let s = serversAction(initialServers, { type: "server", info: info() });
    s = serversAction(s, { type: "server", info: info({ id: "ee55ff66" }) });
    s = serversAction(s, { type: "server", info: info({ state: "connected" }) });
    expect(s.servers.map((x) => [x.id, x.state])).toEqual([["ab12cd34", "connected"], ["ee55ff66", "connecting"]]);
    s = serversAction(s, { type: "removed", id: "ab12cd34" });
    expect(s.servers.map((x) => x.id)).toEqual(["ee55ff66"]);
    expect(serversAction(s, { type: "removed", id: "nope" }).servers).toHaveLength(1);
  });
});

describe("hostTone", () => {
  it("reads connected as online, connecting and reconnecting as connecting, the rest as offline", () => {
    expect(hostTone("connected")).toBe("online");
    expect(hostTone("connecting")).toBe("connecting");
    expect(hostTone("reconnecting")).toBe("connecting");
    expect(hostTone("offline")).toBe("offline");
    expect(hostTone(undefined)).toBe("offline");
    expect(hostTone("weird")).toBe("offline");
  });
});

describe("needsAnswer", () => {
  it("is true for an approval to open or an update to answer, false otherwise", () => {
    expect(needsAnswer(info({ state: "connecting", step: "approving" }))).toBe(true);
    expect(needsAnswer(info({ state: "connecting", step: "installing" }))).toBe(false);
    expect(needsAnswer(info({ state: "offline", upgrade: { from: "v1", to: "v2", sessions: [] } }))).toBe(true);
    expect(needsAnswer(info({ state: "connected" }))).toBe(false);
  });
});
