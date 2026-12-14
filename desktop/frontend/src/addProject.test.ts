import { describe, expect, it } from "vitest";
import { cloneName, defaultParent, resolveTarget, savedParent, savedTarget, saveParent, saveTarget, targetTone, validCloneURL, validParent, validRepoName, type KeyStore } from "./addProject";
import type { ServerInfo } from "./servers";

// The tables are internal/workspace/local/repos_test.go's (TestCheckCloneURL,
// TestCloneName, TestCheckRepoName), so the page and the Go side agree.

describe("validCloneURL", () => {
  it.each([
    "https://github.com/owner/repo.git",
    "https://github.com/owner/repo",
    "https://git.example.com:8443/group/sub/repo.git",
    "https://user@host.example/r.git",
    "ssh://git@github.com/owner/repo.git",
    "ssh://host:2222/srv/repo",
    "git@github.com:owner/repo.git",
    "host:repo",
    "first.last@host.example:path/to/r.git",
    "git@host:/srv/abs.git",
  ])("accepts %s", (url) => {
    expect(validCloneURL(url)).toBe(true);
  });

  it.each([
    "",
    "-uhttps://x/r",
    "--upload-pack=touch /tmp/x",
    "ext::sh -c touch% /tmp/pwned",
    "ext::sh",
    "fd::17",
    "fd::0,1",
    "file:///tmp/repo",
    "/tmp/repo",
    "./repo",
    "../repo",
    "repo",
    "http://host/r.git",
    "git://host/r.git",
    "ftp://host/r.git",
    "HTTPS://host/r.git",
    "https://user:token@host/r.git",
    "https://host/r.git?x=1",
    "https://host/r.git#frag",
    "https://host/",
    "https://host",
    "https://-oProxyCommand=x/r",
    "ssh://-oProxyCommand=touch%20x/r",
    "ssh://-u@host/r",
    "-oProxyCommand=x@host:r",
    "host:-r",
    "-host:r",
    "https://host/a b",
    "https://host/r\n",
    "https://host/r\x00",
    "C:\\repo",
    "https://host/a\\b",
    "https://[::1]/r",
    "https://host:0/r",
    "https://host:99999/r",
    "https://host:x/r",
    "a@b@c:r",
    "https://" + "a".repeat(2048) + "/r",
  ])("refuses %j", (url) => {
    expect(validCloneURL(url)).toBe(false);
  });
});

describe("cloneName", () => {
  it.each([
    ["https://github.com/owner/repo.git", "repo"],
    ["https://github.com/owner/repo", "repo"],
    ["https://github.com/owner/repo.git/", "repo"],
    ["git@github.com:owner/app.git", "app"],
    ["host:app", "app"],
    ["ssh://host:2222/srv/tool.git", "tool"],
    ["file:///tmp/fixtures/src", "src"],
    ["git@host:.hidden.git", ""],
    ["host:.git", ""],
    ["https://host/-dash.git", ""],
    ["https://host/o/my%20app.git", "my app"],
    ["", ""],
  ])("names %s %j", (url, want) => {
    expect(cloneName(url)).toBe(want);
  });
});

describe("validRepoName", () => {
  it.each(["app", "my app", "app.v2", "ñandú", "a-b_c"])("accepts %j", (name) => {
    expect(validRepoName(name)).toBe(true);
  });
  it.each(["", ".", "..", ".git", ".hidden", "-x", "a/b", "../x", "a\\b", "a:b", "a\nb", "a\x00b", " lead", "trail ", "a".repeat(256)])("refuses %j", (name) => {
    expect(validRepoName(name)).toBe(false);
  });
});

describe("validParent", () => {
  it.each([
    ["/Users/me/code", true],
    ["/", true],
    ["code", false],
    ["~/code", false],
    ["", false],
  ])("%j is %s", (path, want) => {
    expect(validParent(path)).toBe(want);
  });
});

const srv = (id: string, state = "connected", home = "/home/me"): ServerInfo => ({ id, name: id, target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home });

function memory(): KeyStore & { data: Map<string, string> } {
  const data = new Map<string, string>();
  return { data, getItem: (k) => data.get(k) ?? null, setItem: (k, v) => void data.set(k, v) };
}

describe("the remembered target", () => {
  it("is this Mac until one is saved, then the saved one", () => {
    const s = memory();
    expect(savedTarget(s)).toBe("");
    saveTarget("ab12cd34", s);
    expect(savedTarget(s)).toBe("ab12cd34");
    saveTarget("", s);
    expect(savedTarget(s)).toBe("");
  });

  it("keeps a parent folder per target", () => {
    const s = memory();
    saveParent("", "/Users/me/code", s);
    saveParent("ab12cd34", "/srv", s);
    expect([savedParent("", s), savedParent("ab12cd34", s), savedParent("ef56ab78", s)]).toEqual(["/Users/me/code", "/srv", ""]);
  });

  it("survives storage that throws", () => {
    const broken: KeyStore = {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
    };
    expect(() => saveTarget("x", broken)).not.toThrow();
    expect(savedTarget(broken)).toBe("");
  });

  it.each([
    ["", [srv("ab12cd34")], ""],
    ["ab12cd34", [srv("ab12cd34")], "ab12cd34"],
    ["ab12cd34", [srv("ab12cd34", "offline")], "ab12cd34"],
    ["gone0000", [srv("ab12cd34")], ""],
    ["ab12cd34", [], ""],
  ])("resolves saved %j against the saved servers", (saved, servers, want) => {
    expect(resolveTarget(saved, servers)).toBe(want);
  });

  it.each([
    ["", "local"],
    ["on", "online"],
    ["dialing", "connecting"],
    ["off", "offline"],
    ["unknown", "offline"],
  ])("tone of %j is %s", (target, want) => {
    const servers = [srv("on", "connected"), srv("dialing", "connecting"), srv("off", "offline")];
    expect(targetTone(target, servers)).toBe(want);
  });

  it("starts a dialog's parent at the last one used, else the server's home", () => {
    const s = memory();
    const servers = [srv("ab12cd34", "connected", "/home/dev")];
    expect(defaultParent("", servers, s)).toBe("");
    expect(defaultParent("ab12cd34", servers, s)).toBe("/home/dev");
    saveParent("ab12cd34", "/srv", s);
    expect(defaultParent("ab12cd34", servers, s)).toBe("/srv");
  });
});
