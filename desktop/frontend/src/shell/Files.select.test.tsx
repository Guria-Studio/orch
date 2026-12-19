// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// Selecting rows in the file tree: ⌘-click and ⇧-click build a selection that
// opens nothing, a plain click selects one and opens it, a drag from a selected
// row carries them all, and the arrow keys walk the visible rows.
const api = vi.hoisted(() => ({
  List: vi.fn(),
  Capabilities: vi.fn(),
  Transfer: vi.fn(),
  Import: vi.fn(),
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("./FileEditor", () => new Promise(() => {}));

import { FileTree } from "./Files";

const ROOT = "/work/app";
const entry = (path: string, dir = false) => ({ name: path.split("/").pop()!, path, dir });
const listings: Record<string, ReturnType<typeof entry>[]> = {
  "": [entry("lib", true), entry("a.go"), entry("b.go"), entry("d.go"), entry("c.go")],
  lib: [entry("lib/x.go")],
};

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

beforeEach(() => {
  api.List.mockImplementation(async (_root: string, rel: string) => listings[rel] ?? []);
  api.Capabilities.mockResolvedValue({ reveal: false, trash: false, apps: [] });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const onOpen = vi.fn();
const mount = () => render(<FileTree root={ROOT} selected="" onOpen={onOpen} />);
const item = (name: string) => screen.findByRole("treeitem", { name });
const button = async (name: string) => within(await item(name)).getByRole("button");
const selectedRows = () => screen.getAllByRole("treeitem").filter((r) => r.getAttribute("aria-selected") === "true").map((r) => r.getAttribute("data-tree-row"));
const press = (key: string) => fireEvent.keyDown(document.activeElement!, { key });

describe("selecting rows in the file tree", () => {
  it("⌘-click adds rows to the selection and opens nothing", async () => {
    mount();
    for (const name of ["a.go", "b.go", "lib"]) fireEvent.click(await button(name), { metaKey: true });
    expect(selectedRows()).toEqual(["lib", "a.go", "b.go"]);
    expect(onOpen).not.toHaveBeenCalled();
    expect(screen.queryByRole("treeitem", { name: "x.go" })).toBeNull(); // the folder did not open either
    const live = screen.getByTestId("files-selection");
    expect(live.getAttribute("aria-live")).toBe("polite");
    expect(live.textContent).toBe("3 selected");
  });

  it("⌘-click on a selected row takes it out again", async () => {
    mount();
    fireEvent.click(await button("a.go"), { metaKey: true });
    fireEvent.click(await button("b.go"), { metaKey: true });
    fireEvent.click(await button("a.go"), { metaKey: true });
    expect(selectedRows()).toEqual(["b.go"]);
  });

  it("⇧-click selects every visible row from the anchor to the row, and opens nothing", async () => {
    mount();
    fireEvent.click(await button("a.go"), { metaKey: true });
    fireEvent.click(await button("c.go"), { shiftKey: true });
    expect(selectedRows()).toEqual(["a.go", "b.go", "d.go", "c.go"]);
    expect(onOpen).not.toHaveBeenCalled();
  });

  it("a plain click selects that one row and opens the file", async () => {
    mount();
    fireEvent.click(await button("a.go"), { metaKey: true });
    fireEvent.click(await button("b.go"), { metaKey: true });
    fireEvent.click(await button("d.go"));
    expect(selectedRows()).toEqual(["d.go"]);
    expect(onOpen).toHaveBeenCalledExactlyOnceWith("d.go");
  });

  it("dragging one of the selected rows carries the whole selection", async () => {
    mount();
    for (const name of ["a.go", "b.go", "c.go"]) fireEvent.click(await button(name), { metaKey: true });
    const dt = dataTransfer();
    fireEvent.dragStart(await button("b.go"), { dataTransfer: dt });
    expect(JSON.parse(dt.getData("application/x-orch-files"))).toEqual({ root: ROOT, items: ["a.go", "b.go", "c.go"] });
  });

  it("dragging a row that is not selected carries just it, and it becomes the selection", async () => {
    mount();
    fireEvent.click(await button("a.go"), { metaKey: true });
    const dt = dataTransfer();
    fireEvent.dragStart(await button("d.go"), { dataTransfer: dt });
    expect(JSON.parse(dt.getData("application/x-orch-files")).items).toEqual(["d.go"]);
    expect(selectedRows()).toEqual(["d.go"]);
  });

  it("a selected folder carries its children only once", async () => {
    mount();
    fireEvent.click(await button("lib")); // opens the folder and selects it
    fireEvent.click(await button("x.go"), { metaKey: true });
    const dt = dataTransfer();
    fireEvent.dragStart(await button("x.go"), { dataTransfer: dt });
    expect(JSON.parse(dt.getData("application/x-orch-files")).items).toEqual(["lib"]);
  });
});

describe("the file tree's keyboard", () => {
  it("↓ ↓ Enter opens the second file below", async () => {
    mount();
    act(() => (screen.getByRole("treeitem", { name: "a.go" }) as HTMLElement).focus());
    press("ArrowDown");
    press("ArrowDown");
    press("Enter");
    expect(onOpen).toHaveBeenCalledExactlyOnceWith("d.go");
    expect(selectedRows()).toEqual(["d.go"]);
  });

  it("↑ goes back up", async () => {
    mount();
    act(() => (screen.getByRole("treeitem", { name: "b.go" }) as HTMLElement).focus());
    press("ArrowUp");
    expect(document.activeElement).toBe(await item("a.go"));
  });

  it("→ on a closed folder opens it, and again steps into it", async () => {
    mount();
    const lib = await item("lib");
    expect(lib.getAttribute("aria-expanded")).toBe("false");
    act(() => (lib as HTMLElement).focus());
    press("ArrowRight");
    await waitFor(() => expect(lib.getAttribute("aria-expanded")).toBe("true"));
    expect(await item("x.go")).toBeTruthy();
    press("ArrowRight");
    expect(document.activeElement).toBe(await item("x.go"));
  });

  it("← closes an open folder, then goes from a child to its parent", async () => {
    mount();
    fireEvent.click(await button("lib"));
    const child = await item("x.go");
    act(() => (child as HTMLElement).focus());
    press("ArrowLeft");
    expect(document.activeElement).toBe(await item("lib"));
    press("ArrowLeft");
    await waitFor(() => expect(screen.queryByRole("treeitem", { name: "x.go" })).toBeNull());
  });

  it("is a tree of treeitems, one of them reachable with Tab", async () => {
    mount();
    await item("a.go");
    expect(screen.getByRole("tree")).toBeTruthy();
    expect(screen.getAllByRole("treeitem").filter((r) => r.getAttribute("tabindex") === "0")).toHaveLength(1);
  });
});
