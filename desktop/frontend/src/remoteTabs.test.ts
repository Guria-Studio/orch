import { describe, expect, it } from "vitest";
import { restoreTabs } from "./remoteTabs";
import { initialServers, serversReducer, type ServerInfo } from "./servers";

const info = (over: Partial<ServerInfo> = {}): ServerInfo => ({
  id: "ab12cd34", name: "box", target: "u@h", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...over,
});
const tab = (session: string, over = {}) => ({ server: "ab12cd34", kind: "terminal", session, title: "t " + session, ...over });

describe("restoreTabs", () => {
  const s = serversReducer(initialServers, info());
  it("restores two saved terminals of a server as two tabs attaching from 0", () => {
    const r = restoreTabs([tab("s1"), tab("s2")], s);
    expect(r.map((x) => [x.id, x.from])).toEqual([["ab12cd34:s1", 0], ["ab12cd34:s2", 0]]);
    expect(r.every((x) => x.ready)).toBe(true);
  });
  it("drops a tab of a removed server", () => {
    expect(restoreTabs([tab("s1", { server: "gone0000" })], s)).toEqual([]);
  });
  it("keeps a tab of an offline server, not ready", () => {
    const off = serversReducer(initialServers, info({ state: "offline" }));
    expect(restoreTabs([tab("s1")], off)[0].ready).toBe(false);
  });
  it("keeps the folder a terminal was opened in, and \"\" for a home one", () => {
    const r = restoreTabs([tab("s1", { root: "remote://ab12cd34/srv/app" }), tab("s2")], s);
    expect(r.map((x) => x.root)).toEqual(["remote://ab12cd34/srv/app", ""]);
  });
  it("skips duplicates and unknown kinds", () => {
    expect(restoreTabs([tab("s1"), tab("s1"), tab("s2", { kind: "x" }), tab("s1", { kind: "chat" })], s)).toHaveLength(2);
  });
});
