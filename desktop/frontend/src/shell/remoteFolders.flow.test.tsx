// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { act, createRef, useReducer } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// A folder added on a server from Settings > Servers shows in the sidebar,
// under that server: the window reads the saved folders through
// Servers.Folders after the picker's AddFolder, as App wires it.

const h = vi.hoisted(() => ({
  saved: [] as { server: string; path: string }[],
  api: { List: vi.fn(), Browse: vi.fn(), AddFolder: vi.fn(), Folders: vi.fn(), Connect: vi.fn() },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Servers: h.api }));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn() }));
vi.mock("./Worktrees", () => ({ Worktrees: () => null }));
vi.mock("./Usage", () => ({ Usage: () => null }));
vi.mock("./Shares", () => ({ ShareBadge: () => null }));

import { remoteFolders, useRemoteFolders } from "../remoteFolders";
import { initialServers, serversAction } from "../servers";
import { ServersSection, useServers } from "./Servers";
import { emptyOverviews } from "../sidebarSnapshot";
import { Sidebar } from "./Sidebar";

const noop = () => {};

function Window({ onWorkspace }: { onWorkspace: (root: string) => void }) {
  const [state, dispatch] = useReducer(serversAction, initialServers);
  useServers(dispatch);
  const folders = useRemoteFolders();
  return (
    <>
      <Sidebar
        width={240}
        onResize={noop}
        workspaces={[]}
        activeRoot=""
        remoteFolders={folders}
        servers={state.servers}
        overviews={emptyOverviews()}
        projects={[]}
        conversations={[]}
        chatId=""
        view="home"
        query=""
        searchRef={createRef<HTMLInputElement>()}
        onQuery={noop}
        onView={noop}
        onConversation={noop}
        onWorkspace={onWorkspace}
        onInitOrch={noop}
        onOpenWorktree={noop}
        onOpenTerminal={noop}
        onNewConversation={noop}
        onToggle={noop}
      />
      <ServersSection servers={state.servers} onServer={dispatch} onTerminal={noop} onFoldersChanged={() => void remoteFolders.reload()} />
    </>
  );
}

beforeEach(() => {
  h.saved = [];
  h.api.List.mockResolvedValue([{ id: "ab12cd34", name: "devbox", target: "me@devbox", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "/home/me" }]);
  h.api.Browse.mockResolvedValue({ path: "/srv", dirs: ["app"] });
  h.api.AddFolder.mockImplementation(async (server: string, path: string) => {
    h.saved.push({ server, path });
    return `remote://${server}${path}`;
  });
  h.api.Folders.mockImplementation(async () => [...h.saved]);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("a remote folder added in Settings", () => {
  it("appears in the sidebar under its server and opens its qualified root", async () => {
    const onWorkspace = vi.fn();
    render(<Window onWorkspace={onWorkspace} />);
    await act(() => remoteFolders.reload()); // App reads them once at start: none yet
    expect(screen.queryByTitle("/srv/app")).toBeNull();

    // Text and label queries: a role query over the whole window is slow in jsdom.
    fireEvent.click(await screen.findByText("Add a folder on devbox"));
    fireEvent.click(await screen.findByLabelText("Add folder: app"));

    const folder = await screen.findByTitle("/srv/app"); // the sidebar's entry for it
    expect(h.api.AddFolder).toHaveBeenCalledWith("ab12cd34", "/srv/app");
    const group = folder.closest<HTMLElement>("[role=group]")!;
    expect(group.getAttribute("aria-label")).toBe("devbox");
    expect(within(group).getByLabelText("devbox: Connected")).toBeTruthy();
    fireEvent.click(group.querySelector<HTMLElement>('[data-row^="checkout:"] button:not([data-row-toggle])')!); // the checkout row opens it
    expect(onWorkspace).toHaveBeenCalledWith("remote://ab12cd34/srv/app");
  });
});
