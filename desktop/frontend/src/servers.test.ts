import { describe, expect, it } from "vitest";
import { initialServers, serversReducer, stateOf, type ServerInfo } from "./servers";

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
