import { describe, expect, it } from "vitest";
import { commandOf, isShell, needsConfirm, pasteData, routeToTerminal, sanitize } from "./codeToTerminal";
import { qualify } from "./hosts";
import { initialServers, serversReducer, type ServerInfo } from "./servers";
import type { Tab, Tabs } from "./tabs";

describe("isShell", () => {
  it("is true for the shell languages and for a block with none", () => {
    for (const l of ["bash", "sh", "zsh", "shell", "console", "Bash", null]) expect(isShell(l)).toBe(true);
  });
  it("is false for any other language", () => {
    for (const l of ["ts", "go", "python", "json", "diff", "text", "powershell"]) expect(isShell(l)).toBe(false);
  });
});

describe("commandOf", () => {
  it("leaves a shell block as written", () => {
    expect(commandOf("$ ls\nfoo", "bash")).toBe("$ ls\nfoo");
  });
  it("keeps a console block's commands, without their prompt, and drops its output", () => {
    expect(commandOf("$ npm i\nadded 3 packages\n$ npm test", "console")).toBe("npm i\nnpm test");
  });
  it("leaves a console block with no prompt as written", () => {
    expect(commandOf("npm i\nnpm test", "console")).toBe("npm i\nnpm test");
  });
});

describe("sanitize", () => {
  it("keeps tabs and newlines, drops other control characters and DEL", () => {
    expect(sanitize("a\tb\nc\x1b[31md\x07e\x7ff\x00")).toEqual({ text: "a\tb\nc[31mdef", stripped: true });
  });
  it("reads CRLF as a newline, not as a control character", () => {
    expect(sanitize("a\r\nb")).toEqual({ text: "a\nb", stripped: false });
  });
  it("drops the trailing newline", () => {
    expect(sanitize("ls -la\n")).toEqual({ text: "ls -la", stripped: false });
  });
});

describe("needsConfirm", () => {
  it("is false for one command", () => {
    expect(needsConfirm("ls -la")).toBe(false);
    expect(needsConfirm("\n  ls -la  \n\n")).toBe(false);
  });
  it("is true for more than one non-empty line", () => {
    expect(needsConfirm("cd x\nrm -rf build")).toBe(true);
  });
  it("is true for control characters, ESC included", () => {
    expect(needsConfirm("echo \x1b[2Jhi")).toBe(true);
    expect(needsConfirm("echo hi\r")).toBe(true);
    expect(needsConfirm("echo\x7f")).toBe(true);
  });
  it("is false for a tab", () => {
    expect(needsConfirm("echo\thi")).toBe(false);
  });
  it("with the several-lines confirmation off, asks only for control characters", () => {
    expect(needsConfirm("cd x\nrm -rf build", { lines: false })).toBe(false);
    expect(needsConfirm("echo \x1b[2Jhi\nls", { lines: false })).toBe(true);
  });
});

describe("pasteData", () => {
  it("Send writes the text and no Enter", () => {
    expect(pasteData("ls -la", { run: false, bracketed: false })).toEqual({ ok: true, data: "ls -la" });
  });
  it("Run writes the text and Enter", () => {
    expect(pasteData("ls -la", { run: true, bracketed: false })).toEqual({ ok: true, data: "ls -la\r" });
  });
  it("wraps the text in a bracketed paste when the shell asked for it", () => {
    expect(pasteData("a\nb", { run: false, bracketed: true })).toEqual({ ok: true, data: "\x1b[200~a\nb\x1b[201~" });
    expect(pasteData("a\nb", { run: true, bracketed: true })).toEqual({ ok: true, data: "\x1b[200~a\nb\x1b[201~\r" });
  });
  it("Send never writes \\r, even for several lines", () => {
    const r = pasteData("a\nb", { run: false, bracketed: true });
    expect(r.ok && r.data.includes("\r")).toBe(false);
  });
  it("refuses to Send several lines to a shell without bracketed paste: each newline would run", () => {
    expect(pasteData("a\nb", { run: false, bracketed: false })).toEqual({ ok: false, key: "chat.code.send_lines_refused" });
  });
  it("Run sends several lines without bracketed paste, each as Enter", () => {
    expect(pasteData("a\nb", { run: true, bracketed: false })).toEqual({ ok: true, data: "a\rb\r" });
  });
  it("strips control characters, so nothing can close the bracket early", () => {
    expect(pasteData("x\x1b[201~; rm -rf ~", { run: false, bracketed: true })).toEqual({ ok: true, data: "\x1b[200~x[201~; rm -rf ~\x1b[201~" });
  });
});

const SID = "ab12cd34";
const RROOT = qualify(SID, "/srv/app");
const box = (state: ServerInfo["state"]) =>
  serversReducer(initialServers, { id: SID, name: "box", target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });
const term = (id: string, root: string, extra: Partial<Extract<Tab, { kind: "terminal" }>> = {}): Tab => ({ kind: "terminal", id, root, ...extra });

describe("routeToTerminal", () => {
  const chat: Tab = { kind: "chat", id: "c1" };
  it("targets the project's terminal and activates it", () => {
    const s: Tabs = { tabs: [term("t1", "/p"), chat], active: "chat:c1" };
    const r = routeToTerminal(s.tabs, "/p", initialServers, { newId: () => "new" });
    expect(r).toEqual({ ok: true, tabId: "t1", tab: term("t1", "/p") });
  });
  it("prefers the terminal last used in that project, else the last one opened", () => {
    const s: Tabs = { tabs: [term("t1", "/p"), term("t2", "/p"), chat], active: "chat:c1" };
    expect(routeToTerminal(s.tabs, "/p", initialServers, { newId: () => "n" })).toMatchObject({ tabId: "t2" });
    expect(routeToTerminal(s.tabs, "/p", initialServers, { newId: () => "n", recent: "terminal:t1" })).toMatchObject({ tabId: "t1" });
  });
  it("skips another folder's terminal and an agent's", () => {
    const s: Tabs = { tabs: [term("t1", "/other"), term("t2", "/p", { agent: "claude" }), chat], active: "chat:c1" };
    const r = routeToTerminal(s.tabs, "/p", initialServers, { newId: () => "new" });
    expect(r).toMatchObject({ ok: true, tabId: "new" });
    if (r.ok) expect(r.tab).toEqual({ kind: "terminal", id: "new", root: "/p" });
  });
  it("with no terminal there, opens one in the project folder", () => {
    const s: Tabs = { tabs: [chat], active: "chat:c1" };
    const r = routeToTerminal(s.tabs, "/p", initialServers, { newId: () => "new" });
    expect(r).toEqual({ ok: true, tabId: "new", tab: { kind: "terminal", id: "new", root: "/p" } });
  });
  it("targets a server's terminal for a project there while it is connected", () => {
    const s: Tabs = { tabs: [term("t1", RROOT, { remote: `${SID}:7` }), chat], active: "chat:c1" };
    expect(routeToTerminal(s.tabs, RROOT, box("connected"), { newId: () => "n" })).toMatchObject({ ok: true, tabId: "t1" });
  });
  it("refuses while the project's server is offline, opening nothing", () => {
    const s: Tabs = { tabs: [chat], active: "chat:c1" };
    const r = routeToTerminal(s.tabs, RROOT, box("offline"), { newId: () => "n" });
    expect(r).toMatchObject({ ok: false, code: "remote.offline", params: { server: "box" } });
  });
});
