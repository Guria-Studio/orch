// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// A terminal tab while xterm.js (its lazy chunk, TerminalPane.tsx) loads, and
// when it does not: nothing typed is lost, the shell opens once, with the size
// xterm measured. The pane is the real one; xterm.js and the pty are stubbed.
const h = vi.hoisted(() => ({
  gate: null as null | { open: () => void; fail: (e: Error) => void; wait: Promise<void> },
  loads: 0,
  log: [] as string[], // the order things happen in
  output: "",
  term: null as null | { type: (d: string) => void },
  api: { Open: vi.fn(), Close: vi.fn(), Write: vi.fn(), Resize: vi.fn(), Attach: vi.fn(), Detach: vi.fn() },
  emit: (_: { id: string; data?: string }) => {},
  toast: vi.fn(),
  modes: { bracketedPasteMode: false },
}));
vi.mock("../toasts", () => ({ toast: h.toast, toastError: vi.fn(), refuseOffline: vi.fn() }));
// The chunk's load waits for the test's gate.
vi.mock("../chunkLoad", async (original) => {
  const real = await original<typeof import("../chunkLoad")>();
  return {
    ...real,
    onceLoader: <T,>(load: () => Promise<T>) =>
      real.onceLoader(async () => {
        h.loads++;
        await h.gate?.wait;
        return load();
      }),
  };
});
vi.mock("@wailsio/runtime", () => ({
  Clipboard: { SetText: vi.fn() },
  Events: { On: (_: string, fn: (ev: { data: unknown }) => void) => ((h.emit = (e) => fn({ data: e })), () => {}) },
}));
vi.mock("@xterm/xterm/css/xterm.css", () => ({}));
vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    options = {};
    modes = h.modes;
    private area = document.createElement("textarea");
    loadAddon(a: { activate: (t: unknown) => void }) {
      a.activate(this);
    }
    onSelectionChange() {
      return { dispose() {} };
    }
    onWriteParsed() {
      return { dispose() {} };
    }
    attachCustomKeyEventHandler() {}
    open(el: HTMLElement) {
      this.area.setAttribute("aria-label", "xterm");
      el.append(this.area);
    }
    write(d: Uint8Array | string) {
      h.output += typeof d === "string" ? d : new TextDecoder().decode(d);
    }
    focus() {
      this.area.focus();
    }
    dispose() {}
    onData(fn: (d: string) => void) {
      h.term = { type: fn };
      // As xterm pastes with bracketed paste off: each line ends in Enter.
      this.area.addEventListener("paste", (e) => fn(e.clipboardData!.getData("text/plain").replace(/\r?\n/g, "\r")));
      return { dispose: () => {} };
    }
    onResize() {
      return { dispose: () => {} };
    }
  },
}));
vi.mock("@xterm/addon-fit", () => ({
  FitAddon: class {
    fit() {
      const t = this as unknown as { term?: { cols: number; rows: number } };
      h.log.push("fit");
      if (t.term) Object.assign(t.term, { cols: 132, rows: 43 });
    }
    activate(t: unknown) {
      (this as unknown as { term: unknown }).term = t;
    }
  },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Terminals: h.api }));

const RID = "ab12cd34:7";
// A fresh module per test: the chunk is loaded once for the window's life.
async function setup(o: { held?: boolean } = {}) {
  vi.resetModules();
  if (o.held) hold();
  const { TerminalView, prefetchTerminal } = await import("./Terminal");
  const { post, hasInput } = await import("../terminalInbox");
  return { TerminalView, prefetchTerminal, post, hasInput };
}
function hold() {
  let open!: () => void;
  let fail!: (e: Error) => void;
  const wait = new Promise<void>((res, rej) => ((open = res), (fail = rej)));
  h.gate = { open, fail, wait };
}
const settle = () => act(() => vi.dynamicImportSettled());
const opened = () => act(async () => (h.gate!.open(), await vi.dynamicImportSettled()));
const box = () => screen.getByRole<HTMLTextAreaElement>("textbox", { name: "Loading…" });
const text = (value: string) => fireEvent.input(document.activeElement!, { target: { value } });
const paste = (value: string) => fireEvent.paste(document.activeElement!, { clipboardData: { getData: () => value } });
const press = (key: string, o: KeyboardEventInit = {}) => fireEvent.keyDown(document.activeElement!, { key, ...o });
/** Open answers when the test says so. */
const heldOpen = () => {
  let answer!: (id: string) => void;
  h.api.Open.mockReturnValue(new Promise((r) => (answer = r)));
  return () => act(async () => answer("L1"));
};
const REFUSED = expect.stringContaining("until the shell is ready");
const written = () => h.api.Write.mock.calls.map((c) => c[1]).join("");

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  Object.assign(h, { gate: null, loads: 0, log: [], output: "" });
  for (const f of Object.values(h.api)) f.mockReset().mockResolvedValue(undefined);
  h.toast.mockReset();
  h.modes.bracketedPasteMode = false;
  h.api.Open.mockImplementation(async () => {
    h.log.push("open");
    h.emit({ id: "L1", data: btoa("$ ") }); // the prompt, before Open has answered
    return "L1";
  });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("while the chunk loads", () => {
  it("opens no shell, then one, fitted first, whose first output shows", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    await act(async () => {});
    expect(h.api.Open).not.toHaveBeenCalled();
    await opened();
    expect(h.api.Open.mock.calls).toEqual([["/p", 132, 43]]); // the size the fit measured
    expect(h.log.slice(0, 2)).toEqual(["fit", "open"]);
    expect(h.output).toBe("$ ");
  });

  it("keeps what is typed, in order, and sends it once the shell opens", async () => {
    const answer = heldOpen();
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    expect(document.activeElement).toBe(box());
    text("l");
    text("x");
    fireEvent.keyDown(box(), { key: "Backspace" });
    text("s");
    fireEvent.keyDown(box(), { key: "Enter" });
    text("one two"); // a paste
    expect(box().value).toBe("");
    await opened();
    h.term!.type("!"); // typed in xterm, the shell not open yet
    expect(h.api.Write).not.toHaveBeenCalled();
    paste("three\n"); // a line's end is not an Enter
    await answer();
    expect(written()).toBe("lx\x7fs\rone two!three");
    expect(h.toast).not.toHaveBeenCalled();
    h.term!.type("k");
    expect(h.api.Write).toHaveBeenLastCalledWith("L1", "k");
  });

  it.each(["one\ntwo", "one\r\ntwo", "\none\n\ntwo\n"])("refuses a paste of several lines (%j), with what is typed around it", async (lines) => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    text("rm ");
    text(lines);
    expect(h.toast.mock.calls).toEqual([["warning", REFUSED]]);
    press("Enter");
    text("x");
    await opened();
    expect(h.api.Open).toHaveBeenCalledOnce();
    expect(h.api.Write).not.toHaveBeenCalled();
    h.modes.bracketedPasteMode = true; // its prompt is there
    for (const k of "yz\rls\r") h.term!.type(k); // "x" was typed before: its line goes whole
    expect(written()).toBe("ls\r");
  });

  it("refuses one made in xterm too, the shell not open yet", async () => {
    const answer = heldOpen();
    const { TerminalView } = await setup();
    render(<TerminalView root="/p" active fontSize={13} />);
    await settle();
    expect(document.activeElement?.getAttribute("aria-label")).toBe("xterm");
    h.term!.type("rm ");
    paste("one\ntwo");
    h.term!.type("\r");
    expect(h.toast.mock.calls).toEqual([["warning", REFUSED]]);
    await answer();
    expect(h.api.Write).not.toHaveBeenCalled();
    paste("one\ntwo"); // open, its prompt not there yet
    expect(h.toast).toHaveBeenCalledTimes(2);
    expect(h.api.Write).not.toHaveBeenCalled();
    h.modes.bracketedPasteMode = true;
    paste("three\nfour"); // xterm's own from here
    expect(written()).toBe("three\rfour");
  });

  it("does not send the Enter that confirms a composition, which WebKit sends after it", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    press("n", { keyCode: 229 });
    fireEvent.compositionStart(box());
    fireEvent.input(box(), { target: { value: "日本" }, isComposing: true });
    fireEvent.compositionEnd(box());
    expect(press("Enter", { keyCode: 229, isComposing: false })).toBe(false); // nor a new line in the box
    await opened();
    expect(written()).toBe("日本");
  });

  it("waits for a composition to end before xterm takes over", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    text("echo ");
    fireEvent.compositionStart(box());
    fireEvent.input(box(), { target: { value: "に" }, isComposing: true });
    await opened();
    expect(h.api.Open).not.toHaveBeenCalled();
    fireEvent.input(box(), { target: { value: "日本" }, isComposing: true });
    fireEvent.compositionEnd(box());
    press("Enter", { keyCode: 229 }); // still this box's
    await vi.waitFor(() => expect(written()).toBe("echo 日本"));
    expect(document.activeElement?.getAttribute("aria-label")).toBe("xterm");
  });

  // macOS's bash and sh never turn on bracketed paste.
  it.each([
    ["prints a prompt: a second after it", "$ ", 1000],
    ["prints nothing: ten seconds after it opened", "", 10_000],
  ])("a shell without bracketed paste that %s, a paste is xterm's own", async (_, prompt, ms) => {
    h.api.Open.mockImplementation(async () => {
      if (prompt) h.emit({ id: "L1", data: btoa(prompt) });
      return "L1";
    });
    const { TerminalView } = await setup();
    vi.useFakeTimers({ toFake: ["Date"] });
    try {
      render(<TerminalView root="/p" active fontSize={13} />);
      await settle();
      vi.setSystemTime(Date.now() + ms - 1);
      paste("one\ntwo");
      expect(h.api.Write).not.toHaveBeenCalled();
      expect(h.toast).toHaveBeenCalledOnce();
      vi.setSystemTime(Date.now() + 1);
      paste("one\ntwo");
      expect(written()).toBe("one\rtwo");
      h.emit({ id: "L1", data: btoa("more") }); // for good: a command's output does not start it over
      paste("three\nfour");
      expect(written()).toBe("one\rtwothree\rfour");
      expect(h.toast).toHaveBeenCalledOnce();
    } finally {
      vi.useRealTimers();
    }
  });

  it("waits a little after a composition, for its Enter to come to this box", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    fireEvent.compositionStart(box());
    await opened();
    vi.useFakeTimers();
    try {
      fireEvent.compositionEnd(box());
      act(() => void vi.advanceTimersByTime(49));
      expect(document.activeElement).toBe(box());
      act(() => void vi.advanceTimersByTime(1));
      expect(document.activeElement?.getAttribute("aria-label")).toBe("xterm");
    } finally {
      vi.useRealTimers();
    }
  });

  it("a composition whose end is never told ends when the box loses the focus", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    fireEvent.compositionStart(box());
    fireEvent.input(box(), { target: { value: "é" }, isComposing: true });
    await opened();
    expect(h.api.Open).not.toHaveBeenCalled();
    act(() => box().blur());
    await vi.waitFor(() => expect(written()).toBe("é"));
    expect(document.activeElement).toBe(document.body);
  });

  it("keeps the keys it handles from the window's shortcuts, and only those", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    const seen: string[] = [];
    const see = (e: KeyboardEvent) => seen.push(e.key);
    window.addEventListener("keydown", see);
    press("Escape");
    press("c", { ctrlKey: true, keyCode: 67 });
    press("p", { metaKey: true });
    window.removeEventListener("keydown", see);
    expect(seen).toEqual(["p"]);
  });

  it("takes text composed with an input method once, when it is done", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    fireEvent.compositionStart(box());
    fireEvent.input(box(), { target: { value: "´" }, isComposing: true });
    fireEvent.input(box(), { target: { value: "é" }, isComposing: true });
    fireEvent.compositionEnd(box());
    await opened();
    expect(written()).toBe("é");
  });

  it("hands the focus to xterm", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    await opened();
    expect(document.activeElement?.getAttribute("aria-label")).toBe("xterm");
  });

  it("leaves the focus where the person took it meanwhile, until the tab is shown again", async () => {
    const { TerminalView } = await setup({ held: true });
    const ui = (active: boolean) => (
      <>
        <input aria-label="elsewhere" />
        <TerminalView root="/p" active={active} fontSize={13} />
      </>
    );
    const { rerender } = render(ui(true));
    screen.getByLabelText("elsewhere").focus();
    await opened();
    expect(document.activeElement).toBe(screen.getByLabelText("elsewhere"));
    rerender(ui(false));
    rerender(ui(true));
    expect(document.activeElement?.getAttribute("aria-label")).toBe("xterm");
  });

  it("a background tab takes no focus", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active={false} fontSize={13} />);
    expect(document.activeElement).toBe(document.body);
    await opened();
    expect(document.activeElement).toBe(document.body);
  });

  it("a chat's code posted meanwhile is written once the shell is quiet", async () => {
    const { TerminalView, post } = await setup({ held: true });
    render(<TerminalView tabId="t1" root="/p" active={false} fontSize={13} />);
    post("t1", { text: "make test", run: true });
    await opened();
    await vi.waitFor(() => expect(written()).toBe("make test\r"));
  });
});

describe("closed before the chunk loaded", () => {
  it("opens no shell afterwards, and forgets the code posted to it", async () => {
    const { TerminalView, post, hasInput } = await setup({ held: true });
    const { unmount } = render(<TerminalView tabId="t2" root="/p" active fontSize={13} />);
    post("t2", { text: "ls", run: false });
    unmount();
    await opened();
    expect(h.api.Open).not.toHaveBeenCalled();
    expect(h.api.Close).not.toHaveBeenCalled();
    expect(hasInput("t2")).toBe(false);
  });

  it("ends a shell reopened in a server's folder, as closing its tab does", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="remote://ab12cd34/srv/app" remoteId={RID} active fontSize={13} />).unmount();
    await opened();
    expect(h.api.Close.mock.calls).toEqual([[RID]]);
    expect(h.api.Attach).not.toHaveBeenCalled();
  });

  it("leaves a server's home shell running", async () => {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="" remoteId={RID} active fontSize={13} />).unmount();
    await opened();
    expect(h.api.Close).not.toHaveBeenCalled();
  });
});

it("a chunk that fails to load says so, and Retry opens the terminal without what was typed before", async () => {
  const { TerminalView } = await setup({ held: true });
  render(<TerminalView root="/p" active fontSize={13} />);
  text("rm x");
  press("Enter");
  fireEvent.compositionStart(box()); // cut short: it must not hold the next load
  await act(async () => h.gate!.fail(new Error("chunk gone")));
  expect(screen.getByRole("alert").textContent).toContain("chunk gone");
  expect(h.api.Open).not.toHaveBeenCalled();
  hold();
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Retry" })));
  expect(document.activeElement).toBe(box());
  text("ls");
  await opened();
  expect(h.loads).toBe(2);
  expect(h.api.Open).toHaveBeenCalledOnce();
  expect(written()).toBe("ls");
});

it("a refused paste is forgotten when the load fails", async () => {
  const { TerminalView } = await setup({ held: true });
  render(<TerminalView root="/p" active fontSize={13} />);
  text("one\ntwo");
  await act(async () => h.gate!.fail(new Error("chunk gone")));
  hold();
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Retry" })));
  text("ls");
  await opened();
  expect(written()).toBe("ls");
});

it("once loaded, a terminal draws at once: no placeholder, focus in xterm", async () => {
  const { TerminalView, prefetchTerminal } = await setup();
  prefetchTerminal();
  await settle();
  render(<TerminalView root="/p" active fontSize={13} />);
  expect(screen.queryByRole("textbox", { name: "Loading…" })).toBeNull();
  expect(document.activeElement?.getAttribute("aria-label")).toBe("xterm");
  await settle();
  render(<TerminalView root="/q" active fontSize={13} />);
  expect(h.loads).toBe(1); // one load for the window
});

it("says it is loading only when it takes a while", async () => {
  vi.useFakeTimers();
  try {
    const { TerminalView } = await setup({ held: true });
    render(<TerminalView root="/p" active fontSize={13} />);
    expect(screen.queryByText("Loading…")).toBeNull();
    act(() => void vi.advanceTimersByTime(250));
    expect(screen.getByText("Loading…")).toBeTruthy();
  } finally {
    vi.useRealTimers();
  }
});
