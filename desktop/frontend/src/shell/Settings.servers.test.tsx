// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  api: { Connect: vi.fn(), Disconnect: vi.fn(), Add: vi.fn(), Remove: vi.fn(), Rename: vi.fn(), List: vi.fn() },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Servers: h.api, Projects: {}, ChatService: {}, Vault: {} }));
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

function mount(section: Section, servers: ServerInfo[], extra: { addRequest?: number; onAddOpened?: () => void; onSection?: (s: Section) => void } = {}) {
  return render(
    <SettingsPage
      section={section}
      onSection={extra.onSection ?? (() => {})}
      prefs={prefs}
      onSaved={() => {}}
      onChanged={() => {}}
      workspaces={[]}
      servers={{ servers, onServer: () => {}, onTerminal: () => {}, addRequest: extra.addRequest, onAddOpened: extra.onAddOpened }}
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

  it("toasts a connect that is refused", async () => {
    h.api.Connect.mockRejectedValue(new Error("ssh: connect refused"));
    mount("servers", [srv()]);
    fireEvent.click(screen.getByRole("button", { name: "Connect" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.map((x) => x.text)).toEqual(["ssh: connect refused"]));
  });

  it("opens with the add dialog when Home or the landing asked for it", async () => {
    const onAddOpened = vi.fn();
    mount("servers", [], { addRequest: 1, onAddOpened });
    expect(await screen.findByRole("dialog")).toBeTruthy();
    expect(onAddOpened).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/No servers yet/)).toBeTruthy();
  });
});
