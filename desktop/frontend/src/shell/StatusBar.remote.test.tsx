// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ServerInfo } from "../servers";

// The status bar of a folder on a server: the ports list reads this Mac's
// listening sockets (lsof), so it is left out there, and the bar says what
// runs on the server instead.
const h = vi.hoisted(() => ({ listening: vi.fn(() => Promise.resolve([])) }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Browser: { Listening: h.listening },
  Tunnels: { List: () => Promise.resolve([]) },
  ChatService: { ConnectedAgents: () => Promise.resolve([]) },
  Projects: { CheckForUpdate: () => Promise.resolve({ current: "dev", off: "dev" }), CLIUsage: () => Promise.resolve([]), UsageSpend: () => Promise.resolve([]) },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

import { StatusBar } from "./StatusBar";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const actions = { revealUsage: () => {}, openSettings: () => {}, openServerSessions: () => {}, openTerminal: () => {}, showSourceControl: () => {}, onOpenURL: () => {} };

const devbox: ServerInfo = { id: "ab12cd34", name: "devbox", target: "me@devbox", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" };

describe("StatusBar", () => {
  it("names the server of a remote folder and lists no ports of this Mac for it", () => {
    render(<StatusBar projects={[]} root="remote://ab12cd34/srv/app" servers={[devbox]} localTerminals={0} off={[]} actions={actions} />);
    const where = screen.getByText("On devbox");
    expect(where.getAttribute("title")).toContain("Ports, the browser preview and public links are for folders on this Mac");
    expect(h.listening).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: /\d+ ports?/ })).toBeNull();
  });

  it("keeps the ports of a local folder", () => {
    render(<StatusBar projects={[]} root="/Users/me/app" servers={[devbox]} localTerminals={0} off={[]} actions={actions} />);
    expect(h.listening).toHaveBeenCalledWith("/Users/me/app");
    expect(screen.queryByText("On devbox")).toBeNull();
  });
});
