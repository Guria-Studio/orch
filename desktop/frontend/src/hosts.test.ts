import { describe, expect, it } from "vitest";
import { groupByHost, hostLabel, hostOf, modelUri, nameServers, placeText, parseRoot, qualify, remoteRoots, scopeLabel } from "./hosts";
import type { ServerInfo } from "./servers";

const srv = (id: string, name: string): ServerInfo => ({ id, name, target: "u@h", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });

describe("parseRoot / qualify", () => {
  it("splits a remote root into host and path and qualify gives it back", () => {
    expect(parseRoot("remote://ab12cd34/srv/app")).toEqual({ host: "ab12cd34", path: "/srv/app" });
    expect(qualify("ab12cd34", "/srv/app")).toBe("remote://ab12cd34/srv/app");
  });
  it("reads a local path as host local, unchanged", () => {
    expect(parseRoot("/Users/me/app")).toEqual({ host: "local", path: "/Users/me/app" });
    expect(qualify("local", "/Users/me/app")).toBe("/Users/me/app");
    expect(hostOf("/Users/me/app")).toBe("local");
    expect(hostOf("remote://ab12cd34/srv/app")).toBe("ab12cd34");
  });
  it("keeps a bare remote host as the root path", () => {
    expect(parseRoot("remote://ab12cd34")).toEqual({ host: "ab12cd34", path: "/" });
  });
});

describe("hostLabel", () => {
  it("reads This Mac for local and the server's name otherwise", () => {
    const servers = [srv("ab12cd34", "build box")];
    expect(hostLabel("local", servers)).toBe("This Mac");
    expect(hostLabel("local", servers, "Este Mac")).toBe("Este Mac");
    expect(hostLabel("ab12cd34", servers)).toBe("build box");
  });
  it("falls back to the id for a server not in the list", () => {
    expect(hostLabel("zz", [])).toBe("zz");
  });
});

describe("groupByHost", () => {
  const servers = [srv("ab12cd34", "build box"), srv("ef56ab78", "gpu box")];
  it("groups local and remote roots under This Mac and the server's name", () => {
    const g = groupByHost(["remote://ab12cd34/srv/app", "/Users/me/app"], servers);
    expect(g.map((x) => [x.label, x.roots])).toEqual([
      ["This Mac", ["/Users/me/app"]],
      ["build box", ["remote://ab12cd34/srv/app"]],
    ]);
  });
  it("keeps the same path on two servers as two entries", () => {
    const g = groupByHost(["remote://ab12cd34/srv/app", "remote://ef56ab78/srv/app"], servers);
    expect(g.map((x) => x.label)).toEqual(["build box", "gpu box"]);
    expect(g.flatMap((x) => x.roots)).toHaveLength(2);
  });
  it("lists a folder of a server that is offline", () => {
    const off = [{ ...srv("ab12cd34", "build box"), state: "offline" as const }];
    expect(groupByHost(["remote://ab12cd34/srv/app"], off)[0].roots).toEqual(["remote://ab12cd34/srv/app"]);
  });
});

describe("remoteRoots", () => {
  it("qualifies each saved folder", () => {
    expect(remoteRoots([{ server: "ab12cd34", path: "/srv/app" }])).toEqual(["remote://ab12cd34/srv/app"]);
  });
});

describe("modelUri", () => {
  it("keeps the file:// form for a local root", () => {
    expect(modelUri("/Users/me/app", "src/a.ts")).toBe("file:///Users/me/app/src/a.ts");
  });
  it("differs for the same path on two servers", () => {
    const a = modelUri("remote://aaaa1111/srv/app", "src/a.ts");
    const b = modelUri("remote://bbbb2222/srv/app", "src/a.ts");
    expect(a).toBe("orch-remote://aaaa1111/srv/app/src/a.ts");
    expect(a).not.toBe(b);
  });
});

describe("scopeLabel", () => {
  it("names a remote scope by its server and path", () => {
    expect(scopeLabel("remote://ab12cd34/srv/app", [srv("ab12cd34", "devbox")])).toBe("devbox: /srv/app");
  });
  it("falls back to the id for an unknown server", () => {
    expect(scopeLabel("remote://zz/srv/app", [])).toBe("zz: /srv/app");
  });
  it("reads a local root as its folder name, as before", () => {
    expect(scopeLabel("/Users/me/app", [srv("ab12cd34", "devbox")])).toBe("app");
  });
});

describe("placeText", () => {
  const known = [{ id: "s1", name: "build" }] as ServerInfo[];

  it("reads a server folder as its server and path, and leaves a local one", () => {
    expect(placeText("remote://s1/home/demo/api", known)).toBe("build: /home/demo/api");
    expect(placeText("/Users/demo/api", known)).toBe("/Users/demo/api");
  });

  it("rewrites every server folder inside a message, spaces in the path included", () => {
    expect(placeText("remote://s1/srv/my app is not a folder; remote://s2/x/y neither", known)).toBe("build: /srv/my app is not a folder; s2: /x/y neither");
  });

  it("uses the servers the window named last", () => {
    nameServers(known);
    expect(placeText("remote://s1/a")).toBe("build: /a");
    nameServers([]);
    expect(placeText("remote://s1/a")).toBe("s1: /a");
  });
});
