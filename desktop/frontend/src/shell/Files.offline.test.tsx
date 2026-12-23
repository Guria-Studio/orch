// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { qualify } from "../hosts";
import type { ServersState } from "../servers";

// A remote root whose server drops: the tree keeps what it listed, says the
// server is offline, and refuses what would write there without calling Go.
const api = vi.hoisted(() => ({
  List: vi.fn(),
  Capabilities: vi.fn(),
  Create: vi.fn(),
  Find: vi.fn(),
  Trash: vi.fn(),
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("./FileEditor", () => new Promise(() => {}));

import { FileTree } from "./Files";
import { Toaster } from "./Toaster";
import { toasts } from "../toasts";

const ROOT = qualify("s1", "/srv/app");
const server = (state: string) => ({ id: "s1", name: "alpha", target: "me@alpha", state, step: "", progress: 0, lastContact: "10:42", os: "", arch: "", home: "" });
const servers = (state: string) => ({ servers: [server(state)] }) as unknown as ServersState;

beforeEach(() => {
  api.List.mockResolvedValue([{ name: "main.go", path: "main.go", dir: false }]);
  api.Capabilities.mockResolvedValue({ reveal: false, trash: false, apps: [] });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

// A refusal is a toast: the window's Toaster is mounted beside the tree.
const tree = (state: string) => (
  <>
    <FileTree root={ROOT} selected="" onOpen={() => {}} servers={servers(state)} />
    <Toaster />
  </>
);

describe("file tree while the server is offline", () => {
  it("keeps the last listing and shows the offline badge", async () => {
    const { rerender } = render(tree("connected"));
    await screen.findByText("main.go");
    expect(screen.queryByTestId("files-offline")).toBeNull();

    rerender(tree("offline"));

    expect(screen.getByText("main.go")).toBeTruthy();
    expect(screen.getByTestId("files-offline").textContent).toContain("Offline");
    expect(api.List).toHaveBeenCalledTimes(1); // nothing was read while offline
  });

  it("reads again when the server connects", async () => {
    const { rerender } = render(tree("connected"));
    await screen.findByText("main.go");
    rerender(tree("offline"));
    rerender(tree("connected"));

    await waitFor(() => expect(api.List).toHaveBeenCalledTimes(2));
    expect(screen.queryByTestId("files-offline")).toBeNull();
  });

  it("answers New file with the coded offline message and makes no call", async () => {
    const { rerender, container } = render(tree("connected"));
    await screen.findByText("main.go");
    rerender(tree("offline"));

    fireEvent.contextMenu(container.firstElementChild!);
    fireEvent.click(await screen.findByRole("menuitem", { name: "New file" }));

    // The coded sentence (code.remote.offline) names the server, its state and the last contact.
    expect(await screen.findByText(/alpha is offline \(offline since 10:42\)/)).toBeTruthy();
    expect(screen.queryByRole("textbox", { name: /name/i })).toBeNull(); // no name field opened
    expect(api.Create).not.toHaveBeenCalled();
  });

  // FR-52: the same gesture as a local file, and the question names the server.
  it("moves a file to the server's trash after asking by its name, and not while offline", async () => {
    api.Trash.mockResolvedValue(undefined);
    const { rerender } = render(tree("connected"));
    fireEvent.contextMenu(await screen.findByText("main.go"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Move to Trash" }));

    expect(await screen.findByText("Move main.go to the trash on alpha?")).toBeTruthy();
    expect(screen.getByText(/It goes to the trash of alpha, not to the trash of this Mac/)).toBeTruthy();
    expect(api.Trash).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Move to trash on alpha" }));
    await waitFor(() => expect(api.Trash).toHaveBeenCalledWith(ROOT, "main.go"));

    rerender(tree("offline"));
    fireEvent.contextMenu(screen.getByText("main.go"));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Move to Trash" }));
    expect(await screen.findByText(/alpha is offline/)).toBeTruthy();
    expect(api.Trash).toHaveBeenCalledTimes(1);
  });
});
