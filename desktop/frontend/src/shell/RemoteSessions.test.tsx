// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  api: { Sessions: vi.fn(), EndSession: vi.fn(), AnswerUpgrade: vi.fn(), List: vi.fn() },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Servers: h.api }));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn() }));

import { RemoteSessions } from "./RemoteSessions";
import { useServers } from "./Servers";

// The window's subscription to the servers, as App mounts it.
function Listen() {
  useServers(() => {});
  return null;
}
import { UpgradeConfirm } from "./UpgradeConfirm";
import { Toaster } from "./Toaster";
import { toasts } from "../toasts";

const sess = (ID: string, Title: string, Kind = "terminal") => ({ ID, Kind, Title, Dir: "/home/me", Started: "2026-12-01T10:00:00Z" });
const two = [sess("s1", "build shell"), sess("s2", "review chat", "chat")];
const info = (over: Record<string, unknown> = {}) => ({
  id: "ab12cd34", name: "devbox", target: "me@devbox", state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...over,
});

beforeEach(() => {
  h.api.Sessions.mockResolvedValue(two);
  h.api.List.mockResolvedValue([]);
  h.api.EndSession.mockResolvedValue(undefined);
  h.api.AnswerUpgrade.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

describe("RemoteSessions", () => {
  it("lists the sessions without a tab and Attach opens one", async () => {
    const onAttach = vi.fn();
    render(<RemoteSessions serverId="ab12cd34" name="devbox" hasTab={(s) => s.ID === "s3"} onAttach={onAttach} />);
    expect(await screen.findByText("build shell")).toBeTruthy();
    expect(screen.getByText("review chat")).toBeTruthy();
    fireEvent.click(screen.getAllByRole("button", { name: "Attach" })[0]);
    expect(onAttach).toHaveBeenCalledWith(two[0]);
  });

  it("leaves out a session that already has a tab", async () => {
    render(<RemoteSessions serverId="ab12cd34" name="devbox" hasTab={(s) => s.ID === "s1"} onAttach={() => {}} />);
    await screen.findByText("review chat");
    expect(screen.queryByText("build shell")).toBeNull();
  });

  it("asks before ending, and only then calls EndSession", async () => {
    render(<RemoteSessions serverId="ab12cd34" name="devbox" onAttach={() => {}} />);
    await screen.findByText("build shell");
    fireEvent.click(screen.getAllByRole("button", { name: "End" })[0]);
    const ask = await screen.findByRole("alertdialog");
    expect(h.api.EndSession).not.toHaveBeenCalled();
    fireEvent.click(within(ask).getByRole("button", { name: "End" }));
    expect(await screen.findByText("review chat")).toBeTruthy();
    expect(h.api.EndSession).toHaveBeenCalledWith("ab12cd34", "s1");
    expect(screen.queryByText("build shell")).toBeNull();
  });

  it("Cancel on the End confirmation keeps the session", async () => {
    render(<RemoteSessions serverId="ab12cd34" name="devbox" onAttach={() => {}} />);
    await screen.findByText("build shell");
    fireEvent.click(screen.getAllByRole("button", { name: "End" })[0]);
    fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Cancel" }));
    expect(screen.getByText("build shell")).toBeTruthy();
    expect(h.api.EndSession).not.toHaveBeenCalled();
  });
});

describe("UpgradeConfirm", () => {
  it("names both versions from the ask, lists both sessions, and Cancel answers false", () => {
    const server = info({ upgrade: { from: "0.29.0", to: "0.30.0", sessions: two } }) as never;
    render(<UpgradeConfirm server={server} />);
    expect(screen.getByText(/runs orch 0\.29\.0 and this app needs 0\.30\.0/)).toBeTruthy();
    expect(screen.getByText("build shell")).toBeTruthy();
    expect(screen.getByText("review chat")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Not now" }));
    expect(h.api.AnswerUpgrade).toHaveBeenCalledWith("ab12cd34", false);
  });

  it("the confirm button answers true", () => {
    const server = info({ upgrade: { from: "0.29.0", to: "0.30.0", sessions: two } }) as never;
    render(<UpgradeConfirm server={server} />);
    fireEvent.click(screen.getByRole("button", { name: "Update and end sessions" }));
    expect(h.api.AnswerUpgrade).toHaveBeenCalledWith("ab12cd34", true);
  });
});

describe("server notices", () => {
  it("toasts a remote.linger_needed notice as its text, named by the server", async () => {
    h.api.List.mockResolvedValue([info({ notices: [{ code: "remote.linger_needed", params: { user: "me" } }] })]);
    render(
      <>
        <Listen />
        <Toaster />
      </>,
    );
    const shown = await screen.findByText(/loginctl enable-linger me/);
    expect(shown.textContent).toContain("lingering for me");
    expect(shown.textContent).toMatch(/^devbox: /);
    expect(toasts.snapshot().visible).toMatchObject([{ kind: "warning", code: "remote.linger_needed" }]);
  });

});
