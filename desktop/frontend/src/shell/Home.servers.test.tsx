// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ServerInfo } from "../servers";
import { HomeServers } from "./Home";

afterEach(cleanup);

const srv = (over: Partial<ServerInfo> = {}): ServerInfo => ({
  id: "ab12cd34", name: "devbox", target: "me@devbox", state: "offline", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...over,
});

function mount(servers: ServerInfo[]) {
  const on = { connect: vi.fn(), manage: vi.fn(), add: vi.fn() };
  render(<HomeServers servers={servers} onConnect={on.connect} onManage={on.manage} onAdd={on.add} />);
  return on;
}

describe("Home's servers", () => {
  it("offers one quiet entry when no server is saved, which opens the add dialog", () => {
    const on = mount([]);
    const card = screen.getByRole("region", { name: "Servers" });
    expect(within(card).getAllByRole("button")).toHaveLength(1);
    fireEvent.click(within(card).getByRole("button", { name: "Connect to a server" }));
    expect(on.add).toHaveBeenCalledTimes(1);
    expect(on.manage).not.toHaveBeenCalled();
  });

  it("lists each server with its state, and Connect only on an offline one", () => {
    const on = mount([srv(), srv({ id: "ee55ff66", name: "gpu box", state: "connected" })]);
    const rows = screen.getAllByRole("listitem");
    expect(rows[0].textContent).toContain("devbox");
    expect(rows[0].textContent).toContain("Offline");
    expect(rows[1].textContent).toContain("gpu box");
    expect(rows[1].textContent).toContain("Connected");
    expect(within(rows[1]).queryByRole("button")).toBeNull();
    fireEvent.click(within(rows[0]).getByRole("button", { name: "Connect to devbox" }));
    expect(on.connect).toHaveBeenCalledWith("ab12cd34");
  });

  it("opens Settings > Servers from Manage, and its add dialog from Add server", () => {
    const on = mount([srv()]);
    fireEvent.click(screen.getByRole("button", { name: "Manage" }));
    expect(on.manage).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    expect(on.add).toHaveBeenCalledTimes(1);
  });

  it("points a server that waits for an answer to Settings, where it is shown in full", () => {
    const on = mount([srv({ state: "connecting", step: "approving", url: "https://login.tailscale.com/a/x" })]);
    expect(screen.getByRole("listitem").textContent).toContain("waiting for you");
    fireEvent.click(screen.getByRole("button", { name: "Review" }));
    expect(on.manage).toHaveBeenCalledTimes(1);
  });
});
