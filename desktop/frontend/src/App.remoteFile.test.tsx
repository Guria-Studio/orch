// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// A folder on a server, picked in the sidebar: its files show on the right,
// and a file opened there (the tree, ⌘P, the Search tab) is a tab read from
// that server's root, also when this Mac has no folder of its own.

const h = vi.hoisted(() => {
  // Every bound service: the methods a test sets, else one answering null.
  const service = (own: Record<string, unknown>) =>
    new Proxy(own, { get: (o, k: string) => (k in o ? o[k] : (o[k] = vi.fn(() => Promise.resolve(null)))) });
  const files = { List: vi.fn(), Read: vi.fn(), Capabilities: vi.fn() };
  const servers = { List: vi.fn(), Folders: vi.fn(), Tabs: vi.fn() };
  const search = { Paths: vi.fn(), Start: vi.fn() };
  const projects = { Prefs: vi.fn() };
  const bindings = new Proxy({ Files: service(files), Servers: service(servers), Search: service(search), Projects: service(projects) } as Record<string, unknown>, {
    get: (o, k: string) => (k in o ? o[k] : (o[k] = service({}))),
    has: () => true,
  });
  const handlers = new Map<string, (e: { data: unknown }) => void>(); // the window's Events.On listeners, by name
  return { files, servers, search, projects, bindings, service, handlers };
});
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.bindings);
vi.mock("@wailsio/runtime", () => {
  const on = (name: string, fn: (e: { data: unknown }) => void) => {
    h.handlers.set(name, fn);
    return () => h.handlers.get(name) === fn && h.handlers.delete(name);
  };
  return { Events: { On: on, Types: { Mac: {} } }, Create: { Events: {} }, Call: h.service({}), Clipboard: h.service({}), Browser: h.service({}), System: h.service({}), Window: h.service({}) };
});
vi.mock("./shell/FileEditor", () => ({ default: ({ root, path }: { root: string; path: string }) => <div data-testid="editor">{`${root} ${path}`}</div> }));

import App from "./App";
import { toasts } from "./toasts";

const SERVER = { id: "ab12cd34", name: "Homelab", target: "me@homelab", state: "connected", step: "", progress: 0, lastContact: "", os: "linux", arch: "amd64", home: "/home/me" };
const ROOT = "remote://ab12cd34/srv/app";
const LOCAL = [{ project_id: "orch", project_name: "orch", root: "/Users/me/orch", available: false, reason: "no tasks.json" }];
let local: typeof LOCAL = [];

beforeEach(() => {
  local = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => new Response(JSON.stringify(String(url).endsWith("/portfolio") ? { projects: local, unavailable: [] } : { tasks: [] }), { status: 200 })));
  h.projects.Prefs.mockResolvedValue({});
  h.servers.List.mockResolvedValue([SERVER]);
  h.servers.Folders.mockResolvedValue([{ server: SERVER.id, path: "/srv/app" }]);
  h.servers.Tabs.mockResolvedValue([]);
  h.files.Capabilities.mockResolvedValue({ reveal: false, trash: false, apps: [] });
  h.files.List.mockImplementation(async (_root: string, rel: string) =>
    rel === "" ? [{ name: "src", path: "src", dir: true }, { name: "README.md", path: "README.md", dir: false }] : [{ name: "main.go", path: "src/main.go", dir: false }],
  );
  h.files.Read.mockResolvedValue({ text: "package main\n", version: "v1", size: 13, binary: false, truncated: false });
  h.search.Paths.mockResolvedValue({ paths: ["README.md", "src/main.go"], truncated: false });
  h.search.Start.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  h.handlers.clear();
  toasts.clear();
});

// The window with the server folder picked in the sidebar: its Files panel.
async function pickServerFolder() {
  render(<App />);
  await screen.findByTitle("/srv/app"); // the sidebar's entry, under Homelab
  fireEvent.click(document.querySelector<HTMLElement>(`[data-row="checkout:${ROOT}"] button:not([data-row-toggle])`)!); // its checkout row picks the folder
  return (await screen.findByTitle(/: \/srv\/app$/)).closest("aside")!;
}

// The file tab is the active one and the editor shows that server file.
async function expectOpened(path: string) {
  const tab = await screen.findByRole("tab", { name: new RegExp(path.split("/").pop()!.replace(".", "\\.")) });
  expect(tab.getAttribute("aria-selected")).toBe("true");
  expect((await screen.findByTestId("editor")).textContent).toBe(`${ROOT} ${path}`);
  expect(h.files.Read).toHaveBeenCalledWith(ROOT, path);
}

describe("a file of a folder on a server", () => {
  for (const [name, folders] of [["with no folder on this Mac", []], ["beside a folder on this Mac", LOCAL]] as const) {
    it(`opens from the tree as a tab read from the server, ${name}`, async () => {
      local = [...folders];
      const panel = await pickServerFolder();
      fireEvent.click(await within(panel).findByText("src"));
      fireEvent.click(await within(panel).findByText("main.go"));
      await expectOpened("src/main.go");
    });
  }

  it("opens from ⌘P on the server folder", async () => {
    await pickServerFolder();
    fireEvent.keyDown(window, { key: "p", metaKey: true });
    const dialog = await screen.findByRole("dialog", { name: /open/i });
    expect(h.search.Paths).toHaveBeenCalledWith(ROOT);
    fireEvent.click(await within(dialog).findByText("src/main.go"));
    await expectOpened("src/main.go");
  });

  it("opens from the Search tab on the server folder", async () => {
    const panel = await pickServerFolder();
    fireEvent.click(within(panel).getByRole("button", { name: "Search" }));
    const box = within(panel).getByRole("textbox", { name: "Search" });
    fireEvent.change(box, { target: { value: "package" } });
    fireEvent.keyDown(box, { key: "Enter" });
    expect(h.search.Start).toHaveBeenCalledWith(expect.any(String), ROOT, "package", false);
    const id = h.search.Start.mock.calls[0][0] as string;
    act(() => h.handlers.get("search")!({ data: { id, files: [{ path: "src/main.go", matches: [{ line: 1, column: 1, text: "package main", ranges: [[0, 7]] }] }], done: true, truncated: "" } }));
    fireEvent.click(await within(panel).findByText("main"));
    await expectOpened("src/main.go");
  });

  it("says why in a toast when the server cannot read it", async () => {
    h.files.Read.mockRejectedValue(new Error("connection reset"));
    const panel = await pickServerFolder();
    fireEvent.click(await within(panel).findByText("README.md"));
    expect(await screen.findByRole("tab", { name: /README\.md/ })).toBeTruthy();
    const region = await screen.findByRole("region", { name: /notifications/i });
    expect((await within(region).findByRole("alert")).textContent).toContain("connection reset");
  });
});
