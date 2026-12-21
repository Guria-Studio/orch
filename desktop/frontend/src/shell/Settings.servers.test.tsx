// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  api: { Connect: vi.fn(), Disconnect: vi.fn(), Add: vi.fn(), Remove: vi.fn(), Rename: vi.fn(), List: vi.fn(), Sessions: vi.fn() },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Servers: h.api, Projects: {}, ChatService: {} }));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn() }));

import type { ServerInfo } from "../servers";
import { SettingsPage, type Section } from "./Settings";
import { toasts } from "../toasts";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

const srv = (over: Partial<ServerInfo> = {}): ServerInfo => ({
  id: "ab12cd34", name: "devbox", target: "me@devbox", state: "offline", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...over,
});
const prefs = { defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] };

function mount(section: Section, servers: ServerInfo[], extra: { addRequest?: number; onAddOpened?: () => void; onSection?: (s: Section) => void; sessionsRequest?: { server: string; n: number } } = {}) {
  return render(
    <SettingsPage
      section={section}
      onSection={extra.onSection ?? (() => {})}
      prefs={prefs}
      onSaved={() => {}}
      onChanged={() => {}}
      workspaces={[]}
      servers={{ servers, onServer: () => {}, onTerminal: () => {}, addRequest: extra.addRequest, onAddOpened: extra.onAddOpened, sessionsRequest: extra.sessionsRequest }}
    />,
  );
}

describe("Settings > Servers", () => {
  it("is a section of its own in the nav", () => {
    const onSection = vi.fn();
    mount("shortcuts", [], { onSection });
    fireEvent.click(screen.getByRole("button", { name: "Servers" }));
    expect(onSection).toHaveBeenCalledWith("servers");
  });

  it("lists the saved servers with their state and their actions", () => {
    h.api.Connect.mockResolvedValue(undefined);
    mount("servers", [srv(), srv({ id: "ee55ff66", name: "gpu box", state: "connected" })]);
    expect(screen.getByRole("heading", { name: "Servers" })).toBeTruthy();
    const list = screen.getByRole("region", { name: "Servers" });
    const [offline, connected] = within(list).getAllByRole("listitem");
    expect(within(offline).getByText("Offline")).toBeTruthy();
    fireEvent.click(within(offline).getByRole("button", { name: "Connect" }));
    expect(h.api.Connect).toHaveBeenCalledWith("ab12cd34");
    for (const name of ["Disconnect", "Open terminal", "Add a folder on gpu box", "Sessions on gpu box", "Rename", "Remove"]) {
      expect(within(connected).getByRole("button", { name })).toBeTruthy();
    }
  });

  it("shows in each row the orch its server runs, and none for a server that never answered", () => {
    mount("servers", [
      srv({ name: "Homelab", state: "connected", version: "dev-676fddad3dcc" }),
      srv({ id: "ee55ff66", name: "gpu box", state: "connected", version: "v0.33.0" }),
      srv({ id: "11223344", name: "cold box" }),
    ]);
    const [homelab, gpu, cold] = within(screen.getByRole("region", { name: "Servers" })).getAllByRole("listitem");
    expect(within(homelab).getByLabelText("orch dev-676fddad3dcc on the server").textContent).toBe("orch dev-676fddad3dcc");
    expect(within(gpu).getByLabelText("orch v0.33.0 on the server").textContent).toBe("orch v0.33.0");
    expect(within(cold).queryByLabelText(/on the server$/)).toBeNull();
  });

  it("toasts a connect that is refused", async () => {
    h.api.Connect.mockRejectedValue(new Error("ssh: connect refused"));
    mount("servers", [srv()]);
    fireEvent.click(screen.getByRole("button", { name: "Connect" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.map((x) => x.text)).toEqual(["ssh: connect refused"]));
  });

  it("shows the sessions listing of a connected server the footer asked for", async () => {
    h.api.Sessions.mockResolvedValue([]);
    mount("servers", [srv({ state: "connected" }), srv({ id: "ee55ff66", name: "gpu box", state: "connected" })], { sessionsRequest: { server: "ee55ff66", n: 1 } });
    expect(await screen.findByRole("region", { name: "Sessions on gpu box" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Sessions on devbox" })).toBeNull();
    expect(h.api.Sessions).toHaveBeenCalledWith("ee55ff66");
  });

  it("opens the row of an offline server the footer asked for, without the listing", () => {
    mount("servers", [srv()], { sessionsRequest: { server: "ab12cd34", n: 1 } });
    expect(screen.getByText("devbox")).toBeTruthy();
    expect(screen.queryByRole("region", { name: /Sessions on/ })).toBeNull();
    expect(h.api.Sessions).not.toHaveBeenCalled();
  });

  it("opens with the add dialog when Home or the landing asked for it", async () => {
    const onAddOpened = vi.fn();
    mount("servers", [], { addRequest: 1, onAddOpened });
    expect(await screen.findByRole("dialog")).toBeTruthy();
    expect(onAddOpened).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/No servers yet/)).toBeTruthy();
  });
});
