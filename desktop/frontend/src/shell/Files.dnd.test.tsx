// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { qualify } from "../hosts";
import { readPathDrag } from "../composer";
import type { ServersState } from "../servers";

// Rows dragged inside the tree: a drop on a folder is one Files.Transfer call,
// the folders are read again, the moves are reported, and a refused or offline
// drop calls nothing.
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
const server = (state: string) => ({ id: "s1", name: "alpha", target: "me@alpha", state, step: "", progress: 0, lastContact: "10:42", os: "", arch: "", home: "" });
const servers = (state: string) => ({ servers: [server(state)] }) as unknown as ServersState;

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
  "": [entry("docs", true), entry("notes.md")],
  docs: [entry("docs/sub", true)],
  "docs/sub": [],
};

beforeEach(() => {
  api.List.mockImplementation(async (_root: string, rel: string) => listings[rel] ?? []);
  api.Capabilities.mockResolvedValue({ reveal: false, trash: false, apps: [] });
  api.Transfer.mockResolvedValue({ items: [{ from: "notes.md", to: "docs/notes.md", status: "moved" }] });
  report.reportTransfer.mockReturnValue(undefined);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

const row = (name: string) => screen.findByRole("button", { name });

// Drags `from` and drops it on `onto`, as the webview fires it.
async function drag(from: string, onto: string) {
  const dt = dataTransfer();
  fireEvent.dragStart(await row(from), { dataTransfer: dt });
  const target = await row(onto);
  fireEvent.dragOver(target, { dataTransfer: dt });
  fireEvent.drop(target, { dataTransfer: dt });
  return dt;
}

const tree = (root: string, state: string, onMoved = vi.fn()) => (
  <>
    <FileTree root={root} selected="" onOpen={() => {}} onMoved={onMoved} servers={servers(state)} />
    <Toaster />
  </>
);

describe("dragging a row inside the file tree", () => {
  it("moves it into the folder it is dropped on, reads the folder again and reports the move", async () => {
    const onMoved = vi.fn();
    render(tree(ROOT, "connected", onMoved));

    await drag("notes.md", "docs");

    await waitFor(() => expect(api.Transfer).toHaveBeenCalledWith(ROOT, { items: ["notes.md"], dir: "docs", copy: false }));
    await waitFor(() => expect(api.List).toHaveBeenCalledWith(ROOT, "docs")); // the destination opens and lists
    await waitFor(() => expect(onMoved).toHaveBeenCalledWith(ROOT, [{ from: "notes.md", to: "docs/notes.md" }]));
    expect(report.reportTransfer).toHaveBeenCalledWith(ROOT, { result: expect.anything() }, false, expect.anything());
    expect(api.Import).not.toHaveBeenCalled(); // a drop from the tree is not a Finder import
  });

  it("drops on the background into the project's root", async () => {
    render(tree(ROOT, "connected"));
    fireEvent.click(await row("docs")); // docs/sub dragged to the root is a real move
    const sub = await row("sub");
    const subDt = dataTransfer();
    fireEvent.dragStart(sub, { dataTransfer: subDt });
    fireEvent.drop(screen.getByPlaceholderText("Find files").closest("[data-drop-dir]")!, { dataTransfer: subDt });

    await waitFor(() => expect(api.Transfer).toHaveBeenCalledWith(ROOT, { items: ["docs/sub"], dir: "", copy: false }));
  });

  it("refuses a folder dropped inside itself: no call, and says why", async () => {
    render(tree(ROOT, "connected"));
    fireEvent.click(await row("docs"));
    await row("sub");

    const dt = dataTransfer();
    fireEvent.dragStart(await row("docs"), { dataTransfer: dt });
    fireEvent.drop(await row("sub"), { dataTransfer: dt });

    expect(await screen.findByText("A folder cannot be moved into itself")).toBeTruthy();
    expect(api.Transfer).not.toHaveBeenCalled();
  });

  it("says nothing and calls nothing when the row is already in that folder", async () => {
    render(tree(ROOT, "connected"));

    await drag("notes.md", "notes.md"); // a file takes the drop for its own folder, the root: where it already is

    expect(api.Transfer).not.toHaveBeenCalled();
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("calls nothing while the server is offline", async () => {
    const { rerender } = render(tree(REMOTE, "connected"));
    await row("notes.md");
    rerender(tree(REMOTE, "offline"));

    await drag("notes.md", "docs");

    expect(await screen.findByText(/alpha is offline/)).toBeTruthy();
    expect(api.Transfer).not.toHaveBeenCalled();
  });

  it("still sets the composer's path drag beside its own", async () => {
    render(tree(ROOT, "connected"));
    const dt = dataTransfer();

    fireEvent.dragStart(await row("notes.md"), { dataTransfer: dt });

    expect(readPathDrag(dt as unknown as DataTransfer)).toEqual({ root: ROOT, path: "notes.md", dir: false });
    expect(JSON.parse(dt.getData("application/x-orch-files"))).toEqual({ root: ROOT, items: ["notes.md"] });
  });

  it("ignores a drag that is not tree rows", async () => {
    render(tree(ROOT, "connected"));
    const dt = dataTransfer();
    dt.setData("text/plain", "@something");

    fireEvent.drop(await row("docs"), { dataTransfer: dt });

    expect(api.Transfer).not.toHaveBeenCalled();
  });
});

describe("a transfer the connection cut short", () => {
  const lost = Object.assign(new Error("the connection to the server is closed"), { cause: { code: "remote.offline", params: {} } });

  it("runs its resume once when the root's server is connected again, and not before", async () => {
    const resume = vi.fn().mockResolvedValue(undefined);
    api.Transfer.mockRejectedValueOnce(lost);
    report.reportTransfer.mockImplementation((_root: string, out: object) => ("pending" in out ? resume : undefined));
    const { rerender } = render(tree(REMOTE, "connected"));

    await drag("notes.md", "docs");
    await waitFor(() => expect(report.reportTransfer).toHaveBeenCalledWith(REMOTE, { pending: { items: ["notes.md"], dir: "docs", copy: false } }, false, expect.anything()));
    expect(resume).not.toHaveBeenCalled();

    rerender(tree(REMOTE, "offline"));
    expect(resume).not.toHaveBeenCalled();

    rerender(tree(REMOTE, "connected"));
    await waitFor(() => expect(resume).toHaveBeenCalledTimes(1));

    rerender(tree(REMOTE, "offline"));
    rerender(tree(REMOTE, "connected"));
    await waitFor(() => expect(api.List.mock.calls.length).toBeGreaterThan(1)); // the tree read again; nothing resumed twice
    expect(resume).toHaveBeenCalledTimes(1);
  });
});
