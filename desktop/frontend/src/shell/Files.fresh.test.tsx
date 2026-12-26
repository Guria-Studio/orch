// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { FreshRequest } from "../models";
import { qualify } from "../hosts";
import type { ServersState } from "../servers";

// Expanded folders follow the disk: the window asks Files.Fresh every two
// seconds and lists again only what changed, without moving what the person
// has open, selected or half typed.
const api = vi.hoisted(() => ({
  List: vi.fn(),
  Capabilities: vi.fn(),
  Find: vi.fn(),
  Fresh: vi.fn(),
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("./FileEditor", () => new Promise(() => {}));

import { FileTree } from "./Files";

const entry = (path: string, dir = false) => ({ name: path.split("/").pop()!, path, dir });
let listings: Record<string, ReturnType<typeof entry>[]>;

beforeEach(() => {
  vi.useFakeTimers();
  listings = {
    "": [entry("lib", true), entry("a.go"), entry("b.go")],
    lib: [entry("lib/x.go")],
  };
  api.List.mockImplementation(async (_root: string, rel: string) => [...(listings[rel] ?? [])]);
  api.Capabilities.mockResolvedValue({ reveal: false, trash: false, apps: [] });
  // As Go does: only the folders whose listing is not the one the stamp says.
  api.Fresh.mockImplementation(async (_root: string, req: FreshRequest) => ({
    files: [],
    truncated: false,
    filesSeen: 0,
    dirsSeen: req.dirs?.length ?? 0,
    dirs: (req.dirs ?? []).flatMap((d) => {
      const stamp = JSON.stringify(listings[d.path]);
      return stamp === d.stamp ? [] : [{ path: d.path, stamp, gone: false }];
    }),
  }));
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.resetAllMocks();
});

const pass = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms).then(() => {}));
const row = (name: string) => screen.getByRole("treeitem", { name });
const toggle = async (name: string) => {
  fireEvent.click(within(row(name)).getByRole("button"));
  await pass();
};
const calls = (rel: string) => api.List.mock.calls.filter(([, r]) => r === rel).length;
const asked = () => (api.Fresh.mock.calls[api.Fresh.mock.calls.length - 1][1] as FreshRequest).dirs!.map((d) => d.path);
const busy = () => screen.getByRole("button", { name: "Refresh files" }).getAttribute("aria-busy");

// The tree of a root of its own (the window's watch outlives a test), with lib open and its first answers in.
async function open(root: string) {
  const view = render(<FileTree root={root} selected="" onOpen={() => {}} />);
  await pass();
  await toggle("lib");
  await pass(4_000);
  return view;
}

describe("the file tree follows the disk", () => {
  it("shows a file made in an expanded folder, listing only that folder", async () => {
    await open("/work/made");
    const [root, lib] = [calls(""), calls("lib")];

    listings.lib = [entry("lib/x.go"), entry("lib/y.go")];
    await pass(2_000);

    expect(row("y.go")).toBeTruthy();
    expect(calls("lib")).toBe(lib + 1);
    expect(calls("")).toBe(root);
    await pass(4_000);
    expect(calls("lib")).toBe(lib + 1); // nothing more changed
  });

  it("does not ask about a folded folder", async () => {
    await open("/work/folded");
    expect(asked().sort()).toEqual(["", "lib"]);

    await toggle("lib");
    await pass(2_000);

    expect(asked()).toEqual([""]);
  });

  it("does not wait for its own listings before the Refresh button stops", async () => {
    await open("/work/spin");
    api.List.mockImplementationOnce(() => new Promise(() => {})); // lib's, asked by the poll, never answers
    listings.lib = [entry("lib/x.go"), entry("lib/y.go")];
    await pass(2_000);

    fireEvent.click(screen.getByRole("button", { name: "Refresh files" }));
    await pass();

    expect(busy()).toBe("false");
  });

  it("keeps the selection and a name being typed", async () => {
    await open("/work/typing");
    fireEvent.click(within(row("a.go")).getByRole("button"), { metaKey: true });
    fireEvent.contextMenu(within(row("b.go")).getByRole("button"));
    fireEvent.click(screen.getByRole("menuitem", { name: "Rename" }));
    const field = screen.getByDisplayValue("b.go") as HTMLInputElement;
    fireEvent.change(field, { target: { value: "half-ty" } });

    listings[""] = [entry("lib", true), entry("0.go"), entry("a.go"), entry("b.go")];
    await pass(2_000);

    expect(row("0.go")).toBeTruthy();
    expect(screen.getByDisplayValue("half-ty")).toBe(field);
    expect(row("a.go").getAttribute("aria-selected")).toBe("true");
    expect(row("lib").getAttribute("aria-expanded")).toBe("true");
  });

  it("keeps the rows when listing a changed folder fails", async () => {
    await open("/work/fails");
    api.List.mockRejectedValue(new Error("boom"));
    listings.lib = [];
    await pass(2_000);

    expect(row("x.go")).toBeTruthy();
    expect(screen.queryByTitle(/boom/)).toBeNull();
  });

  it.each([
    { gone: "a file", path: "a.go", rows: [entry("lib", true), entry("b.go")] },
    { gone: "the folder around it", path: "x.go", rows: [entry("a.go"), entry("b.go")] },
  ])("keeps the tree in the Tab order when $gone with the focus is deleted", async ({ path, rows }) => {
    await open(`/work/focus/${path}`);
    act(() => row(path).focus());

    listings[""] = rows;
    await pass(2_000);

    expect(screen.queryByRole("treeitem", { name: path })).toBeNull();
    expect(screen.getAllByRole("treeitem").filter((r) => r.tabIndex === 0)).toHaveLength(1);
  });

  it("does not let a slow listing undo a newer one", async () => {
    await open("/work/slow");
    let release = () => {};
    api.List.mockImplementationOnce(() => new Promise((ok) => (release = () => ok([entry("lib/old.go")]))));
    listings.lib = [entry("lib/old.go")];
    await pass(2_000);
    listings.lib = [entry("lib/new.go")];
    await pass(2_000);

    release();
    await pass();

    expect(row("new.go")).toBeTruthy();
    expect(screen.queryByRole("treeitem", { name: "old.go" })).toBeNull();
  });

  it("does not ask about an offline server's folder", async () => {
    const root = qualify("s1", "/srv/app");
    const servers = (state: string) => ({ servers: [{ id: "s1", name: "alpha", target: "me@alpha", state, step: "", progress: 0, lastContact: "10:42", os: "", arch: "", home: "" }] }) as unknown as ServersState;
    const tree = (state: string) => <FileTree root={root} selected="" onOpen={() => {}} servers={servers(state)} />;
    const view = render(tree("offline"));
    await pass(4_000);
    expect(api.Fresh).not.toHaveBeenCalled();

    view.rerender(tree("connected"));
    await pass(2_000);
    expect(api.Fresh).toHaveBeenCalled();
    view.rerender(tree("offline"));
    api.Fresh.mockClear();
    await pass(4_000);
    expect(api.Fresh).not.toHaveBeenCalled();
  });
});
