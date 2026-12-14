// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ServerInfo } from "../servers";
import { Sidebar } from "./Sidebar";

// The children that talk to the Go side are out of this test's way.
vi.mock("./Worktrees", () => ({ Worktrees: () => null }));
vi.mock("./Usage", () => ({ Usage: () => null }));
vi.mock("./Shares", () => ({ ShareBadge: () => null }));
vi.mock("../vaultStatus", () => ({ useVaultStatus: () => null }));

afterEach(cleanup);

const srv = (id: string, name: string, state = "offline"): ServerInfo => ({ id, name, target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });

function mount(onWorkspace: (root: string) => void, servers = [srv("ab12cd34", "build box"), srv("ef56ab78", "gpu box")], onConnectServer?: (id: string) => void) {
  const noop = () => {};
  return render(
    <Sidebar
      width={240}
      onResize={noop}
      workspaces={[{ root: "/Users/me/app", name: "app", project: null }]}
      activeRoot=""
      remoteFolders={[{ server: "ab12cd34", path: "/srv/app" }, { server: "ef56ab78", path: "/srv/app" }]}
      servers={servers}
      onConnectServer={onConnectServer}
      running={0}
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
      onAdd={noop}
      onSetup={noop}
    />,
  );
}

describe("Sidebar remote folders", () => {
  it("shows a remote folder under its server's name, even offline, and opens its qualified root", () => {
    const onWorkspace = vi.fn();
    mount(onWorkspace);
    const group = screen.getByRole("group", { name: "build box" });
    fireEvent.click(within(group).getByRole("button", { name: /app/ }));
    expect(onWorkspace).toHaveBeenCalledWith("remote://ab12cd34/srv/app");
  });

  it("keeps the same path on two servers as two entries", () => {
    const onWorkspace = vi.fn();
    mount(onWorkspace);
    fireEvent.click(within(screen.getByRole("group", { name: "gpu box" })).getByRole("button", { name: /app/ }));
    expect(onWorkspace).toHaveBeenCalledWith("remote://ef56ab78/srv/app");
  });
});

describe("Sidebar host status", () => {
  it("offers Connect from an offline server's status dot", () => {
    const onConnect = vi.fn();
    mount(() => {}, undefined, onConnect);
    const group = screen.getByRole("group", { name: "build box" });
    expect(within(group).queryByRole("button", { name: "Connect to build box" })).toBeNull();
    fireEvent.click(within(group).getByRole("button", { name: "build box: Offline" }));
    fireEvent.click(within(group).getByRole("button", { name: "Connect to build box" }));
    expect(onConnect).toHaveBeenCalledWith("ab12cd34");
    expect(within(group).queryByRole("button", { name: "Connect to build box" })).toBeNull();
  });

  it("only says the state of a connected or connecting server, with nothing to click", () => {
    mount(() => {}, [srv("ab12cd34", "build box", "connected"), srv("ef56ab78", "gpu box", "reconnecting")], vi.fn());
    expect(within(screen.getByRole("group", { name: "build box" })).getByRole("img", { name: "build box: Connected" })).toBeTruthy();
    expect(within(screen.getByRole("group", { name: "gpu box" })).getByRole("img", { name: "gpu box: Reconnecting" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /: (Connected|Reconnecting)$/ })).toBeNull();
  });

  it("has no server management of its own any more", () => {
    mount(() => {});
    expect(screen.queryByRole("region", { name: "Servers" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Add server" })).toBeNull();
  });
});
