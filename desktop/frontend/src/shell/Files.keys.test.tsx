// @vitest-environment jsdom
import { act, cleanup, createEvent, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { qualify } from "../hosts";
import type { ServersState } from "../servers";

// Drag feedback, ⌥ to copy, and Cut / Copy / Paste on the focused tree
// (F19.3.T2): what a drag shows over a target, what ⌥ changes, and the
// keyboard's clipboard, which sends the same Transfer a drop does.
const api = vi.hoisted(() => ({
  List: vi.fn(),
  Capabilities: vi.fn(),
  Transfer: vi.fn(),
  Import: vi.fn(),
}));
const report = vi.hoisted(() => ({ reportTransfer: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("./FileEditor", () => new Promise(() => {}));
vi.mock("../fileTransferReport", () => report);

import { FileTree } from "./Files";
import { Toaster } from "./Toaster";
import { toasts } from "../toasts";

const ROOT = "/work/app";
const REMOTE = qualify("s1", "/srv/app");
const servers = (state: string) => ({ servers: [{ id: "s1", name: "alpha", target: "me@alpha", state, step: "", progress: 0, lastContact: "10:42", os: "", arch: "", home: "" }] }) as unknown as ServersState;

// jsdom has no DataTransfer: a plain one that remembers what was set.
function dataTransfer() {
  const data = new Map<string, string>();
  const types: string[] = [];
  return {
    types,
    effectAllowed: "",
    dropEffect: "",
    setData: (k: string, v: string) => {
      if (!types.includes(k)) types.push(k);
      data.set(k, v);
    },
    getData: (k: string) => data.get(k) ?? "",
  };
}

const entry = (path: string, dir = false) => ({ name: path.split("/").pop()!, path, dir });
const listings: Record<string, ReturnType<typeof entry>[]> = {
  "": [entry("src", true), entry("backup", true), entry("pkg", true), entry("a.go")],
  src: [entry("src/main.go")],
  backup: [],
  pkg: [],
};

beforeEach(() => {
  api.List.mockImplementation(async (_root: string, rel: string) => listings[rel] ?? []);
  api.Capabilities.mockResolvedValue({ reveal: false, trash: false, apps: [] });
  api.Transfer.mockResolvedValue({ items: [{ from: "a.go", to: "pkg/a.go", status: "moved" }] });
  report.reportTransfer.mockReturnValue(undefined);
});

afterEach(() => {
  vi.useRealTimers();
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

const item = (name: string) => screen.findByRole("treeitem", { name });
const button = async (name: string) => within(await item(name)).getByRole("button");
const mount = (root = ROOT, state = "connected") => (
  <>
    <FileTree root={root} selected="" onOpen={() => {}} servers={servers(state)} />
    <Toaster />
  </>
);
const key = (el: Element, k: string, mods: { metaKey?: boolean } = { metaKey: true }) => fireEvent.keyDown(el, { key: k, ...mods });

// jsdom has no DragEvent, so ⌥ is set on the event by hand.
function fire(kind: "dragOver" | "drop", el: Element, dt: object, altKey = false) {
  const ev = createEvent[kind](el, { dataTransfer: dt });
  Object.defineProperty(ev, "altKey", { value: altKey });
  fireEvent(el, ev);
}

describe("drag feedback", () => {
  it("⌥-dropping src/ on backup/ copies it", async () => {
    render(mount());
    const dt = dataTransfer();
    fireEvent.dragStart(await button("src"), { dataTransfer: dt });
    fire("drop", await button("backup"), dt, true);

    await waitFor(() => expect(api.Transfer).toHaveBeenCalledWith(ROOT, { items: ["src"], dir: "backup", copy: true }));
    expect(report.reportTransfer).toHaveBeenCalledWith(ROOT, expect.anything(), true, expect.anything());
  });

  it("a drop without ⌥ still moves", async () => {
    render(mount());
    const dt = dataTransfer();
    fireEvent.dragStart(await button("src"), { dataTransfer: dt });
    fire("drop", await button("backup"), dt);

    await waitFor(() => expect(api.Transfer).toHaveBeenCalledWith(ROOT, { items: ["src"], dir: "backup", copy: false }));
  });

  it("highlights the folder under the drag, and pressing ⌥ mid-drag switches move to copy", async () => {
    render(mount());
    const dt = dataTransfer();
    fireEvent.dragStart(await button("a.go"), { dataTransfer: dt });
    const target = await button("backup");

    fire("dragOver", target, dt);
    expect(dt.dropEffect).toBe("move");
    expect((await item("backup")).getAttribute("aria-dropeffect")).toBe("move");
    expect(screen.queryByTestId("drop-copy-badge")).toBeNull();

    fire("dragOver", target, dt, true);
    expect(dt.dropEffect).toBe("copy");
    expect((await item("backup")).getAttribute("aria-dropeffect")).toBe("copy");
    expect(screen.getByTestId("drop-copy-badge").textContent).toBe("+");
  });

  it("a refused target has no highlight and no drop effect", async () => {
    render(mount());
    const dt = dataTransfer();
    fireEvent.dragStart(await button("a.go"), { dataTransfer: dt });

    fire("dragOver", await button("a.go"), dt); // a file takes the drop for its folder, where it already is

    expect(dt.dropEffect).toBe("none");
    expect(document.querySelector("[aria-dropeffect]")).toBeNull();
    expect(document.querySelector("[data-drop-hover]")).toBeNull();
  });

  it("opens a closed folder after 1 s of hover", async () => {
    render(mount());
    const dt = dataTransfer();
    fireEvent.dragStart(await button("a.go"), { dataTransfer: dt });
    const target = await button("src");
    expect((await item("src")).getAttribute("aria-expanded")).toBe("false");

    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    fire("dragOver", target, dt);
    act(() => void vi.advanceTimersByTime(999));
    expect(screen.getByRole("treeitem", { name: "src" }).getAttribute("aria-expanded")).toBe("false");
    fire("dragOver", target, dt); // dragover repeats: the wait does not restart
    act(() => void vi.advanceTimersByTime(1));

    expect(screen.getByRole("treeitem", { name: "src" }).getAttribute("aria-expanded")).toBe("true");
  });
});

describe("Cut, Copy and Paste on the tree", () => {
  it("⌘X on a selected file, then ⌘V on a folder moves it there, and the row is not dimmed afterwards", async () => {
    render(mount());
    fireEvent.click(await button("a.go"));
    key(await item("a.go"), "x");
    expect((await item("a.go")).getAttribute("data-cut")).toBe("true");

    key(await item("pkg"), "v");

    await waitFor(() => expect(api.Transfer).toHaveBeenCalledWith(ROOT, { items: ["a.go"], dir: "pkg", copy: false }));
    await waitFor(() => expect((screen.getByRole("treeitem", { name: "a.go" })).getAttribute("data-cut")).toBeNull());
  });

  it("⌘C then ⌘V copies", async () => {
    render(mount());
    fireEvent.click(await button("a.go"));
    key(await item("a.go"), "c");
    expect((await item("a.go")).getAttribute("data-cut")).toBeNull(); // a copy is not dimmed

    key(await item("pkg"), "v");

    await waitFor(() => expect(api.Transfer).toHaveBeenCalledWith(ROOT, { items: ["a.go"], dir: "pkg", copy: true }));
  });

  it("Paste on a file goes into that file's folder", async () => {
    render(mount());
    fireEvent.click(await button("a.go"));
    key(await item("a.go"), "c");
    fireEvent.click(await button("src"));
    key(await item("src/main.go"), "v");

    await waitFor(() => expect(api.Transfer).toHaveBeenCalledWith(ROOT, { items: ["a.go"], dir: "src", copy: true }));
  });

  it("acts on the whole selection", async () => {
    render(mount());
    fireEvent.click(await button("a.go"), { metaKey: true });
    fireEvent.click(await button("backup"), { metaKey: true });
    key(await item("a.go"), "c");

    key(await item("pkg"), "v");

    await waitFor(() => expect(api.Transfer).toHaveBeenCalledTimes(1));
    const [root, req] = api.Transfer.mock.calls[0];
    expect(root).toBe(ROOT);
    expect({ ...req, items: [...req.items].sort() }).toEqual({ items: ["a.go", "backup"], dir: "pkg", copy: true });
  });

  it("Escape after ⌘X forgets the cut: the row is not dimmed and ⌘V does nothing", async () => {
    render(mount());
    fireEvent.click(await button("a.go"));
    key(await item("a.go"), "x");
    expect((await item("a.go")).getAttribute("data-cut")).toBe("true");

    key(await item("a.go"), "Escape", {});
    expect((await item("a.go")).getAttribute("data-cut")).toBeNull();
    key(await item("pkg"), "v");
    await act(async () => {});

    expect(api.Transfer).not.toHaveBeenCalled();
  });

  it("the menu has Cut beside Copy, and Cut dims the row", async () => {
    render(mount());
    fireEvent.contextMenu(await button("a.go"));
    const labels = (await screen.findAllByRole("menuitem")).map((m) => m.textContent);
    expect(labels.indexOf("Cut")).toBe(labels.indexOf("Copy") + 1);

    fireEvent.click(screen.getByRole("menuitem", { name: "Cut" }));

    await waitFor(() => expect(screen.getByRole("treeitem", { name: "a.go" }).getAttribute("data-cut")).toBe("true"));
  });

  it("⌘V calls nothing while the server is offline", async () => {
    const { rerender } = render(mount(REMOTE, "connected"));
    fireEvent.click(await button("a.go"));
    key(await item("a.go"), "c");
    rerender(mount(REMOTE, "offline"));

    key(await item("pkg"), "v");

    expect(await screen.findByText(/alpha is offline/)).toBeTruthy();
    expect(api.Transfer).not.toHaveBeenCalled();
  });
});
