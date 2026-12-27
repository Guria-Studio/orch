// @vitest-environment jsdom
import { act, cleanup, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// TerminalPane's open / attach / close flow with the pty, the server calls and
// xterm.js stubbed: which calls a tab makes as it opens and as it closes.
const h = vi.hoisted(() => {
  const deferred = <T,>() => {
    let resolve!: (v: T) => void;
    let reject!: (e: unknown) => void;
    const promise = new Promise<T>((res, rej) => ((resolve = res), (reject = rej)));
    return { promise, resolve, reject };
  };
  return {
    deferred,
    term: null as null | { type: (d: string) => void; key: (e: KeyboardEvent) => boolean; options: Record<string, unknown> },
    selection: "",
    setText: vi.fn(),
    api: { Open: vi.fn(), OpenAgent: vi.fn(), Close: vi.fn(), Write: vi.fn(), Resize: vi.fn() },
    attach: vi.fn(),
    detach: vi.fn(),
    toastError: vi.fn(),
    toast: vi.fn(),
    push: vi.fn(),
    bracketed: false,
    emit: (_e: { id: string; data?: string }) => {},
  };
});
vi.mock("@wailsio/runtime", () => ({
  Clipboard: { SetText: h.setText },
  Events: {
    On: (_name: string, fn: (ev: { data: unknown }) => void) => {
      h.emit = (e) => fn({ data: e });
      return () => {};
    },
  },
}));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));
vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    options: Record<string, unknown> = {};
    get modes() {
      return { bracketedPasteMode: h.bracketed };
    }
    private onInput: (d: string) => void = () => {};
    private onKey: (e: KeyboardEvent) => boolean = () => true;
    constructor(options: Record<string, unknown>) {
      this.options = options;
      h.term = { type: (d) => this.onInput(d), key: (e) => this.onKey(e), options };
    }
    onSelectionChange() {
      return { dispose() {} };
    }
    onWriteParsed() {
      return { dispose() {} };
    }
    attachCustomKeyEventHandler(fn: (e: KeyboardEvent) => boolean) {
      this.onKey = fn;
    }
    hasSelection() {
      return h.selection !== "";
    }
    getSelection() {
      return h.selection;
    }
    loadAddon() {}
    open() {}
    write() {}
    focus() {}
    dispose() {}
    onData(fn: (d: string) => void) {
      this.onInput = fn;
      return { dispose: () => {} };
    }
    onResize() {
      return { dispose: () => {} };
    }
  },
}));
vi.mock("@xterm/addon-fit", () => ({ FitAddon: class { fit() {} } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Terminals: h.api }));
vi.mock("../remoteTerminals", () => ({ attach: h.attach, detach: h.detach }));
vi.mock("../toasts", () => ({ toastError: h.toastError, toast: h.toast, refuseOffline: h.push }));

import { qualify } from "../hosts";
import { initialServers, serversReducer, type ServerInfo } from "../servers";
import { TerminalPane } from "./TerminalPane";
import { post } from "../terminalInbox";

const SID = "ab12cd34";
const ROOT = qualify(SID, "/srv/app");
const RID = `${SID}:7`;
const box = (state: ServerInfo["state"]) =>
  serversReducer(initialServers, { id: SID, name: "box", target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });
const flush = () => act(async () => {});

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  for (const f of [...Object.values(h.api), h.attach, h.detach, h.toastError, h.toast, h.push, h.setText]) f.mockReset();
  h.bracketed = false;
  h.selection = "";
  h.setText.mockResolvedValue(undefined);
  h.api.Close.mockResolvedValue(undefined);
  h.api.Write.mockResolvedValue(undefined);
  h.detach.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const view = (servers = box("connected")) => <TerminalPane root={ROOT} active={false} fontSize={13} servers={servers} />;

describe("TerminalPane of a server's home", () => {
  it("closing the tab only detaches: the shell stays on the server", async () => {
    h.attach.mockResolvedValue(undefined);
    const { unmount } = render(<TerminalPane root="" remoteId={RID} active={false} fontSize={13} servers={box("connected")} />);
    await flush();
    unmount();
    expect(h.detach).toHaveBeenCalledWith(RID);
    expect(h.api.Close).not.toHaveBeenCalled();
  });
});

describe("TerminalPane in a folder on a server", () => {
  it("opens the shell there and attaches to the id it answers", async () => {
    h.api.Open.mockResolvedValue(RID);
    h.attach.mockResolvedValue(undefined);
    render(view());
    await flush();
    expect(h.api.Open).toHaveBeenCalledWith(ROOT, 80, 24);
    expect(h.attach).toHaveBeenCalledWith(RID, 0);
    h.term!.type("ls\r");
    expect(h.api.Write).toHaveBeenCalledWith(RID, "ls\r");
  });

  it("closing the tab ends the shell, never only detaches", async () => {
    h.api.Open.mockResolvedValue(RID);
    h.attach.mockResolvedValue(undefined);
    const { unmount } = render(view());
    await flush();
    unmount();
    expect(h.api.Close).toHaveBeenCalledWith(RID);
    expect(h.detach).not.toHaveBeenCalled();
  });

  it("closed while Open is in flight, ends the shell Open answers and attaches to nothing", async () => {
    const open = h.deferred<string>();
    h.api.Open.mockReturnValue(open.promise);
    const { unmount } = render(view());
    unmount();
    open.resolve(RID);
    await flush();
    expect(h.api.Close).toHaveBeenCalledWith(RID);
    expect(h.attach).not.toHaveBeenCalled();
    expect(h.detach).not.toHaveBeenCalled();
  });

  it("closed while attaching, ends the shell once the attach is done", async () => {
    h.api.Open.mockResolvedValue(RID);
    const attaching = h.deferred<void>();
    h.attach.mockReturnValue(attaching.promise);
    const { unmount } = render(view());
    await flush();
    expect(h.attach).toHaveBeenCalledWith(RID, 0);
    unmount();
    attaching.resolve();
    await flush();
    expect(h.api.Close).toHaveBeenCalledWith(RID);
    expect(h.detach).not.toHaveBeenCalled();
  });

  it("ends the shell it opened when the attach fails, and says why", async () => {
    h.api.Open.mockResolvedValue(RID);
    const err = new Error("remote.offline");
    h.attach.mockRejectedValue(err);
    render(view());
    await flush();
    expect(h.api.Close).toHaveBeenCalledWith(RID);
    expect(h.toastError).toHaveBeenCalledWith(err);
  });

  it("a Close that fails (the server went away) is swallowed", async () => {
    h.api.Open.mockResolvedValue(RID);
    h.attach.mockResolvedValue(undefined);
    // The refusal is made as Close is called, and records whether the view
    // handles it (a .catch); left unhandled it would fail the run.
    let handled = false;
    h.api.Close.mockImplementation(() => {
      const closing = Promise.reject(new Error("remote.offline"));
      const own = closing.catch.bind(closing);
      closing.catch = ((fn) => ((handled = true), own(fn))) as typeof closing.catch;
      return closing;
    });
    const { unmount } = render(view());
    await flush();
    unmount();
    expect(h.api.Close).toHaveBeenCalledWith(RID);
    expect(handled).toBe(true);
  });

  it("reopened on launch (a remembered folder terminal), attaches to it and closing the tab ends it", async () => {
    h.attach.mockResolvedValue(undefined);
    const { unmount } = render(<TerminalPane root={ROOT} remoteId={RID} active={false} fontSize={13} servers={box("connected")} />);
    await flush();
    expect(h.api.Open).not.toHaveBeenCalled();
    expect(h.attach).toHaveBeenCalledWith(RID, 0);
    unmount();
    expect(h.api.Close).toHaveBeenCalledWith(RID);
    expect(h.detach).not.toHaveBeenCalled();
  });

  it("drops keystrokes while its server is offline, with no remoteId to go by", async () => {
    h.api.Open.mockResolvedValue(RID);
    h.attach.mockResolvedValue(undefined);
    const { rerender, getByRole } = render(view());
    await flush();
    rerender(view(box("offline")));
    expect(getByRole("status").textContent).toContain("box");
    h.term!.type("rm -rf\r");
    expect(h.api.Write).not.toHaveBeenCalled();
    rerender(view(box("connected")));
    h.term!.type("ls\r");
    expect(h.api.Write).toHaveBeenCalledWith(RID, "ls\r");
  });
});

// A chat code block's Send / Run (codeToTerminal.ts): posted to the tab's
// inbox, written once the shell has opened and gone quiet.
describe("TerminalPane receiving a chat's code", () => {
  const quiet = () => act(() => new Promise((r) => setTimeout(r, 250)));
  const local = (tabId: string) => <TerminalPane tabId={tabId} root="/p" active={false} fontSize={13} />;
  const prompt = (id: string) => act(() => h.emit({ id, data: btoa("$ ") }));

  it("Send writes the text without Enter to an open shell", async () => {
    h.api.Open.mockResolvedValue("L1");
    render(local("tab-send"));
    await flush();
    await prompt("L1");
    act(() => post("tab-send", { text: "ls -la", run: false }));
    await quiet();
    expect(h.api.Write).toHaveBeenCalledWith("L1", "ls -la");
  });

  it("Run writes the text and Enter", async () => {
    h.api.Open.mockResolvedValue("L2");
    render(local("tab-run"));
    await flush();
    await prompt("L2");
    act(() => post("tab-run", { text: "ls -la", run: true }));
    await quiet();
    expect(h.api.Write).toHaveBeenCalledWith("L2", "ls -la\r");
  });

  it("posted before a new terminal opened, waits for its prompt, then writes", async () => {
    const open = h.deferred<string>();
    h.api.Open.mockReturnValue(open.promise);
    post("tab-new", { text: "make test", run: true });
    render(local("tab-new"));
    open.resolve("L3");
    await flush();
    expect(h.api.Write).not.toHaveBeenCalled();
    await prompt("L3");
    await quiet();
    expect(h.api.Write).toHaveBeenCalledWith("L3", "make test\r");
  });

  it("wraps it in a bracketed paste when the shell turned that on", async () => {
    h.api.Open.mockResolvedValue("L4");
    h.bracketed = true;
    render(local("tab-bracket"));
    await flush();
    await prompt("L4");
    act(() => post("tab-bracket", { text: "a\nb", run: false }));
    await quiet();
    expect(h.api.Write).toHaveBeenCalledWith("L4", "\x1b[200~a\nb\x1b[201~");
  });

  it("refuses to Send several lines to a shell without bracketed paste, writing nothing", async () => {
    h.api.Open.mockResolvedValue("L5");
    render(local("tab-lines"));
    await flush();
    await prompt("L5");
    act(() => post("tab-lines", { text: "a\nb", run: false }));
    await quiet();
    expect(h.api.Write).not.toHaveBeenCalled();
    expect(h.toast).toHaveBeenCalledWith("warning", expect.any(String));
  });

  it("writes nothing while its server is offline, and says so", async () => {
    h.api.Open.mockResolvedValue(RID);
    h.attach.mockResolvedValue(undefined);
    const { rerender } = render(<TerminalPane tabId="tab-off" root={ROOT} active={false} fontSize={13} servers={box("connected")} />);
    await flush();
    await prompt(RID);
    rerender(<TerminalPane tabId="tab-off" root={ROOT} active={false} fontSize={13} servers={box("offline")} />);
    act(() => post("tab-off", { text: "ls", run: true }));
    await quiet();
    expect(h.api.Write).not.toHaveBeenCalled();
    expect(h.push).toHaveBeenCalledWith(expect.objectContaining({ code: "remote.offline" }));
  });
});

// ⌘C in the app menu sends a native copy: that xterm's hidden textarea has no
// selection for, so the view copies xterm's own selection on the key itself.
describe("TerminalPane copying its selection", () => {
  const keydown = (key: string, mods: KeyboardEventInit = {}) => new KeyboardEvent("keydown", { key, code: "KeyC", cancelable: true, ...mods });
  const local = () => <TerminalPane root="/p" active={false} fontSize={13} />;

  it("⌘C with text selected copies it, and xterm sends nothing to the shell", async () => {
    h.api.Open.mockResolvedValue("C1");
    render(local());
    await flush();
    h.selection = "make test";
    const e = keydown("c", { metaKey: true });
    expect(h.term!.key(e)).toBe(false);
    expect(e.defaultPrevented).toBe(true);
    expect(h.setText).toHaveBeenCalledWith("make test");
  });

  it("⌘C with nothing selected passes to xterm and copies nothing", async () => {
    h.api.Open.mockResolvedValue("C2");
    render(local());
    await flush();
    const e = keydown("c", { metaKey: true });
    expect(h.term!.key(e)).toBe(true);
    expect(e.defaultPrevented).toBe(false);
    expect(h.setText).not.toHaveBeenCalled();
  });

  it("plain c and ⌃C pass to xterm even with text selected", async () => {
    h.api.Open.mockResolvedValue("C3");
    render(local());
    await flush();
    h.selection = "make test";
    expect(h.term!.key(keydown("c"))).toBe(true);
    expect(h.term!.key(keydown("c", { ctrlKey: true }))).toBe(true);
    expect(h.setText).not.toHaveBeenCalled();
  });

  it("⌥+drag selects inside a program that tracks the mouse", async () => {
    h.api.Open.mockResolvedValue("C4");
    render(local());
    await flush();
    expect(h.term!.options.macOptionClickForcesSelection).toBe(true);
  });
});
