// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { qualify } from "../hosts";
import type { ServersState } from "../servers";

// A remote folder's chat surfaces (FR-44..46, FR-50): the picker lists the
// server's agents, a not-logged-in refusal offers a terminal on that server,
// and the composer will not send while the server is offline.
const h = vi.hoisted(() => ({
  ConnectedAgents: vi.fn(),
  openHome: vi.fn(),
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  ChatService: { ConnectedAgents: h.ConnectedAgents, Answer: vi.fn() },
  Files: { FindMentions: vi.fn(), List: vi.fn() },
}));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} }, Create: { Events: {} }, Call: { ByName: vi.fn() } }));
vi.mock("../remoteTerminals", () => ({ openHome: h.openHome, attach: vi.fn(), detach: vi.fn() }));

import { AgentPicker } from "./AgentPicker";
import { Composer } from "./Thread";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const ROOT = qualify("s1", "/srv/app");
const agent = (id: string, name: string) => ({ id, name, cli: id, via: "PATH", launch: "binary", chatError: "", terminal: true });
const servers = (state: string) =>
  ({ servers: [{ id: "s1", name: "alpha", target: "me@alpha", state, step: "", progress: 0, lastContact: "10:42", os: "", arch: "", home: "" }] }) as unknown as ServersState;

const picker = (onChat = vi.fn()) =>
  render(<AgentPicker root={ROOT} defaultSpec="" serverName="alpha" onChat={onChat} onClose={() => {}} />);

describe("agent picker on a remote folder", () => {
  it("lists the server's agents, not the Mac's", async () => {
    h.ConnectedAgents.mockResolvedValue([agent("gemini", "Gemini CLI")]);
    picker();

    expect(await screen.findByText("Gemini CLI")).toBeTruthy();
    expect(screen.getByText("Agents on alpha")).toBeTruthy();
    expect(h.ConnectedAgents).toHaveBeenCalledWith(ROOT);
    expect(screen.queryByText("Claude Code")).toBeNull();
  });

  it("shows the login command of a not_logged_in refusal and opens a terminal on that server", async () => {
    h.ConnectedAgents.mockResolvedValue([agent("claude", "Claude Code")]);
    h.openHome.mockResolvedValue("s1:7");
    const refusal = Object.assign(new Error("Claude is not logged in"), { cause: { code: "agent.not_logged_in", params: { agent: "Claude Code", command: "claude login" } } });
    picker(vi.fn().mockRejectedValue(refusal));

    fireEvent.click(await screen.findByTitle(/Claude Code/));
    expect(await screen.findByText(/claude login/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Open a terminal on alpha" }));
    await screen.findByRole("alert");
    expect(h.openHome).toHaveBeenCalledWith("s1", expect.any(Number), expect.any(Number));
  });
});

describe("composer on a remote folder", () => {
  it("disables send with the offline text while the server is offline", async () => {
    render(<Composer busy={false} onSend={vi.fn()} root={ROOT} servers={servers("offline")} />);

    expect(await screen.findByText("alpha is offline. You can read this chat, but you cannot send until it reconnects.")).toBeTruthy();
    const send = screen.getByRole("button", { name: /alpha is offline/ }) as HTMLButtonElement;
    expect(send.disabled).toBe(true);
  });

  it("does not show the notice while the server is connected", () => {
    render(<Composer busy={false} onSend={vi.fn()} root={ROOT} servers={servers("connected")} />);
    expect(screen.queryByText(/is offline/)).toBeNull();
  });
});
