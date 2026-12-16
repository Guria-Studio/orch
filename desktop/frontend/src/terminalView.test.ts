import { describe, expect, it } from "vitest";
import { initialServers, serversReducer, type ServerInfo } from "./servers";
import { eventParts, exitMsg, inputGate, isRemoteId, offlineNotice, remoteLabel, terminalServer } from "./terminalView";

const info = (over: Partial<ServerInfo> = {}): ServerInfo => ({
  id: "ab12cd34", name: "box", target: "u@h", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...over,
});
const with1 = (over: Partial<ServerInfo> = {}) => serversReducer(initialServers, info(over));

describe("eventParts", () => {
  it("puts the gap marker before the data it precedes", () => {
    const parts = eventParts({ id: "ab12cd34:1", data: "aGk=", gap: 4096 });
    expect(parts).toEqual([
      { kind: "gap", key: "remote.terminal.gap", params: { bytes: 4096 } },
      { kind: "data", data: "aGk=" },
    ]);
  });
  it("has no marker without a gap", () => {
    expect(eventParts({ id: "x", data: "aGk=" })).toEqual([{ kind: "data", data: "aGk=" }]);
  });
  it("shows a gap that no data followed", () => {
    expect(eventParts({ id: "x", gap: 10 }).map((p) => p.kind)).toEqual(["gap"]);
  });
  it("reads the code of an exit", () => {
    expect(eventParts({ id: "x", exit: true, reason: "exited", code: 3 })).toEqual([{ kind: "exit", key: "remote.terminal.exit.exited", params: { code: 3 } }]);
  });
  it("keeps the plain exit text for a local terminal, which has no reason", () => {
    expect(eventParts({ id: "x", exit: true })).toEqual([{ kind: "exit", key: "shell.terminal.exited" }]);
  });
});

describe("exitMsg", () => {
  it("reads its own text for server_restarted", () => {
    expect(exitMsg("server_restarted")).toEqual({ key: "remote.terminal.exit.server_restarted", params: undefined });
  });
  it("reads its own text for daemon_restarted, closed and signal", () => {
    expect(exitMsg("daemon_restarted").key).toBe("remote.terminal.exit.daemon_restarted");
    expect(exitMsg("closed").key).toBe("remote.terminal.exit.closed");
    expect(exitMsg("signal", 9)).toEqual({ key: "remote.terminal.exit.signal", params: { signal: 9 } });
  });
  it("reads an unknown reason as closed", () => {
    expect(exitMsg("whatever").key).toBe("remote.terminal.exit.closed");
  });
});

describe("inputGate", () => {
  it("lets keystrokes through while connected", () => {
    expect(inputGate("ab12cd34", with1()).ok).toBe(true);
  });
  it("refuses with remote.offline while the server is not connected", () => {
    const g = inputGate("ab12cd34", with1({ state: "reconnecting", lastContact: "2026-12-13T10:00:00Z" }));
    expect(g).toEqual({ ok: false, code: "remote.offline", params: { server: "box", state: "reconnecting", since: "2026-12-13T10:00:00Z" } });
  });
  it("refuses for a server it does not know", () => {
    expect(inputGate("gone", initialServers).ok).toBe(false);
  });
});

describe("offlineNotice", () => {
  it("is null while connected and names the server when not", () => {
    expect(offlineNotice("ab12cd34", with1())).toBeNull();
    expect(offlineNotice("ab12cd34", with1({ state: "offline", lastContact: "t0" }))).toEqual({ key: "remote.offline.notice", params: { server: "box", since: "t0" } });
  });
});

describe("remoteLabel", () => {
  it("is the server name, falling back to the target and then the id", () => {
    expect(remoteLabel("ab12cd34", with1())).toBe("box");
    expect(remoteLabel("ab12cd34", with1({ name: "" }))).toBe("u@h");
    expect(remoteLabel("zz", initialServers)).toBe("zz");
  });
});

// A terminal in a server's folder lives on that server: the tab gates its
// keystrokes and shows the offline notice as a home terminal does, and the id
// Open answers (<server>:<id>) is attached to before anything shows.
describe("terminalServer", () => {
  it("is the server of a remote id, else of the folder's root, else none", () => {
    expect(terminalServer("", "ab12cd34:7")).toBe("ab12cd34");
    expect(terminalServer("remote://ab12cd34/srv/app")).toBe("ab12cd34");
    expect(terminalServer("/Users/me/app")).toBe("");
  });
});

describe("isRemoteId", () => {
  it("is true for <server>:<id> only", () => {
    expect(isRemoteId("ab12cd34:7")).toBe(true);
    expect(isRemoteId("t1")).toBe(false);
    expect(isRemoteId("x:7")).toBe(false);
  });
});
