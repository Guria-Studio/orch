// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ServerInfo } from "../../servers";
import type { FooterActions } from "../StatusBar";
import { ServerItem } from "./ServerItem";

afterEach(cleanup);

const srv = (id: string, name: string, state: string, extra: Partial<ServerInfo> = {}): ServerInfo => ({ id, name, target: `me@${name}`, state, step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...extra });
const actions = (): FooterActions => ({ revealUsage: vi.fn(), openSettings: vi.fn(), openServerSessions: vi.fn(), openTerminal: vi.fn(), showSourceControl: vi.fn(), onOpenURL: vi.fn() });

describe("ServerItem", () => {
  it("has the state word in its accessible name and opens Settings > Servers", () => {
    const a = actions();
    render(<ServerItem root="remote://devbox/srv/app" servers={[srv("devbox", "devbox", "reconnecting")]} actions={a} />);
    const b = screen.getByRole("button", { name: /reconnecting/ });
    expect(b.textContent).toBe("devbox reconnecting");
    fireEvent.click(b);
    expect(a.openSettings).toHaveBeenCalledWith("servers");
  });

  it("follows the servers live", () => {
    const a = actions();
    const { rerender } = render(<ServerItem root="remote://devbox/srv" servers={[srv("devbox", "devbox", "reconnecting")]} actions={a} />);
    rerender(<ServerItem root="remote://devbox/srv" servers={[srv("devbox", "devbox", "connected")]} actions={a} />);
    expect(screen.getByRole("button", { name: /connected/ }).textContent).toBe("devbox connected");
  });

  it("shows the offline reason as the tooltip", () => {
    render(<ServerItem root="remote://devbox/srv" servers={[srv("devbox", "devbox", "offline", { error: "connection refused" })]} actions={actions()} />);
    expect(screen.getByRole("button").getAttribute("title")).toBe("connection refused");
  });

  it("says connected out of all for a local folder", () => {
    render(<ServerItem root="/Users/me/app" servers={[srv("a", "a", "connected"), srv("b", "b", "offline")]} actions={actions()} />);
    expect(screen.getByRole("button").textContent).toBe("1/2 servers");
  });

  it("draws nothing with no server configured", () => {
    const { container } = render(<ServerItem root="/Users/me/app" servers={[]} actions={actions()} />);
    expect(container.firstChild).toBeNull();
  });
});
