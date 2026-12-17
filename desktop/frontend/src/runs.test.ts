import { describe, expect, it } from "vitest";
import { buttons, guardRun, initRunPanel, maxViewBytes, noRunYet, runCode, runReducer, viewText, type RunOutputEvent } from "./runs";
import { initialServers, serversReducer, type ServerInfo } from "./servers";

const b64 = (s: string) => btoa(s);
const out = (e: Partial<RunOutputEvent>): { type: "output"; event: RunOutputEvent } => ({
  type: "output",
  event: { root: "/p", offset: 0, ...e },
});
const text = (p: ReturnType<typeof initRunPanel>) => viewText(p, (n) => `[${n} skipped]`);

describe("buttons", () => {
  it("offers Start run when idle", () => {
    expect(buttons(initRunPanel("/p"))).toEqual(["start"]);
  });
  it("offers Stop run while running, then Stop now after a first stop", () => {
    let p = runReducer(initRunPanel("/p"), { type: "dashboard", running: true });
    expect(buttons(p)).toEqual(["stop"]);
    p = runReducer(p, { type: "stop" });
    expect(buttons(p)).toEqual(["stopNow"]);
  });
  it("shows a run started outside the IDE as running", () => {
    const p = runReducer(initRunPanel("/p"), { type: "dashboard", running: true });
    expect(p.running).toBe(true);
    expect(buttons(p)).toEqual(["stop"]);
  });
  it("goes back to Start run when the run ends", () => {
    let p = runReducer(initRunPanel("/p", true), { type: "stop" });
    p = runReducer(p, { type: "dashboard", running: false });
    expect(buttons(p)).toEqual(["start"]);
    expect(p.stopping).toBe(false);
  });
  it("ignores a stop while idle", () => {
    expect(buttons(runReducer(initRunPanel("/p"), { type: "stop" }))).toEqual(["start"]);
  });
});

describe("output", () => {
  it("appends data and tracks the next offset", () => {
    let p = runReducer(initRunPanel("/p", true), out({ data: b64("ab"), offset: 0 }));
    p = runReducer(p, out({ data: b64("cd"), offset: 2 }));
    expect(text(p)).toBe("abcd");
    expect(p.offset).toBe(4);
  });
  it("skips bytes a replay repeats", () => {
    let p = runReducer(initRunPanel("/p", true), out({ data: b64("abcd"), offset: 0 }));
    p = runReducer(p, out({ data: b64("cdef"), offset: 2 }));
    expect(text(p)).toBe("abcdef");
  });
  it("inserts the marker where a gap event says bytes were skipped", () => {
    let p = runReducer(initRunPanel("/p", true), out({ data: b64("ab"), offset: 0 }));
    p = runReducer(p, out({ data: b64("zz"), offset: 100, gap: 98 }));
    expect(p.view.map((x) => x.kind)).toEqual(["data", "gap", "data"]);
    expect(text(p)).toBe("ab\n[98 skipped]\nzz");
    expect(p.offset).toBe(102);
  });
  it("keeps the last 1 MiB when output passes it", () => {
    const chunk = "x".repeat(1 << 19);
    let p = initRunPanel("/p", true);
    p = runReducer(p, out({ data: b64(chunk), offset: 0 }));
    p = runReducer(p, out({ data: b64(chunk), offset: 1 << 19 }));
    p = runReducer(p, out({ data: b64("TAIL"), offset: 1 << 20 }));
    expect(p.size).toBe(maxViewBytes);
    expect(text(p).length).toBe(maxViewBytes);
    expect(text(p).endsWith("TAIL")).toBe(true);
  });
  it("ignores another root's output", () => {
    const p = runReducer(initRunPanel("/p", true), out({ root: "/q", data: b64("no") }));
    expect(p.view).toEqual([]);
  });
  it("starts a fresh view for a new run", () => {
    let p = runReducer(initRunPanel("/p", true), out({ data: b64("old") }));
    p = runReducer(p, { type: "dashboard", running: false });
    p = runReducer(p, { type: "dashboard", running: true });
    expect(p.view).toEqual([]);
    expect(p.offset).toBe(0);
  });
});

describe("guardRun", () => {
  const info = (over: Partial<ServerInfo>): ServerInfo => ({
    id: "ab12cd34", name: "box", target: "u@h", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...over,
  });
  it("refuses with remote.offline while the server is offline", () => {
    const s = serversReducer(initialServers, info({ state: "offline", lastContact: "t0" }));
    expect(guardRun("remote://ab12cd34/srv/app", s)).toEqual({
      ok: false, code: "remote.offline", params: { server: "box", state: "offline", since: "t0" },
    });
  });
  it("lets a connected server and a local root through", () => {
    const s = serversReducer(initialServers, info({}));
    expect(guardRun("remote://ab12cd34/srv/app", s)).toEqual({ ok: true });
    expect(guardRun("/Users/me/app", s)).toEqual({ ok: true });
  });
});

describe("runCode", () => {
  it("keeps a server run's codes as they are", () => {
    for (const code of ["run.already_running", "run.not_running", "remote.protocol", "remote.offline"]) expect(runCode(code, "remote://ab12cd34/srv/app")).toBe(code);
  });
  it("words a run on this Mac's refusals for this Mac, and lets remote.protocol show the Go side's own text", () => {
    expect(runCode("run.already_running", "/Users/me/app")).toBe("run.already_running_local");
    expect(runCode("run.not_running", "/Users/me/app")).toBe("run.not_running_local");
    expect(runCode("remote.protocol", "/Users/me/app")).toBeUndefined();
    expect(runCode("files.not_added", "/Users/me/app")).toBe("files.not_added");
    expect(runCode(undefined, "/Users/me/app")).toBeUndefined();
  });
});

describe("noRunYet", () => {
  const coded = (code: string, params: Record<string, string>) => Object.assign(new Error("run.attach: no run has output here yet"), { cause: { code, params } });
  it("is an attach to a project no run has written a log for", () => {
    expect(noRunYet(coded("remote.protocol", { detail: "no run log" }))).toBe(true);
  });
  it("is nothing else", () => {
    expect(noRunYet(coded("remote.protocol", { detail: "not an orch project" }))).toBe(false);
    expect(noRunYet(coded("remote.offline", {}))).toBe(false);
    expect(noRunYet(new Error("boom"))).toBe(false);
  });
});
