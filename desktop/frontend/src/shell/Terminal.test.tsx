// @vitest-environment jsdom
import { act, cleanup, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// TerminalView's open / attach / close flow with the pty, the server calls and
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
    term: null as null | { type: (d: string) => void },
    api: { Open: vi.fn(), OpenAgent: vi.fn(), Close: vi.fn(), Write: vi.fn(), Resize: vi.fn() },
    attach: vi.fn(),
    detach: vi.fn(),
    toastError: vi.fn(),
  };
});
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));
vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    options: Record<string, unknown> = {};
    private onInput: (d: string) => void = () => {};
    constructor() {
      h.term = { type: (d) => this.onInput(d) };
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
vi.mock("../toasts", () => ({ toastError: h.toastError }));

import { qualify } from "../hosts";
import { initialServers, serversReducer, type ServerInfo } from "../servers";
import { TerminalView } from "./Terminal";

const SID = "ab12cd34";
const ROOT = qualify(SID, "/srv/app");
const RID = `${SID}:7`;
const box = (state: ServerInfo["state"]) =>
  serversReducer(initialServers, { id: SID, name: "box", target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });
const flush = () => act(async () => {});

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  for (const f of [...Object.values(h.api), h.attach, h.detach, h.toastError]) f.mockReset();
  h.api.Close.mockResolvedValue(undefined);
  h.api.Write.mockResolvedValue(undefined);
  h.detach.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const view = (servers = box("connected")) => <TerminalView root={ROOT} active={false} fontSize={13} servers={servers} />;

describe("TerminalView of a server's home", () => {
  it("closing the tab only detaches: the shell stays on the server", async () => {
    h.attach.mockResolvedValue(undefined);
    const { unmount } = render(<TerminalView root="" remoteId={RID} active={false} fontSize={13} servers={box("connected")} />);
    await flush();
    unmount();
    expect(h.detach).toHaveBeenCalledWith(RID);
    expect(h.api.Close).not.toHaveBeenCalled();
  });
});

describe("TerminalView in a folder on a server", () => {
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
    const { unmount } = render(<TerminalView root={ROOT} remoteId={RID} active={false} fontSize={13} servers={box("connected")} />);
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
