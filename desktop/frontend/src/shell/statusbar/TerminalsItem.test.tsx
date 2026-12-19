// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { FooterActions } from "../StatusBar";
import { TerminalsItem } from "./TerminalsItem";

afterEach(cleanup);

const actions = (): FooterActions => ({ revealUsage: vi.fn(), openSettings: vi.fn(), openServerSessions: vi.fn(), openTerminal: vi.fn(), showSourceControl: vi.fn(), onOpenURL: vi.fn() });
const count = (n: number, stale = false) => ({ count: n, terminals: n, chats: 0, asOf: 1_700_000_000_000, stale });

describe("TerminalsItem", () => {
  it("counts a local folder's terminals and opens its terminal", () => {
    const a = actions();
    render(<TerminalsItem root="/Users/me/app" localTerminals={2} sessions={null} actions={a} />);
    fireEvent.click(screen.getByRole("button", { name: "2 terminals" }));
    expect(a.openTerminal).toHaveBeenCalledWith("/Users/me/app");
  });

  it("counts a server's sessions and shows them in Settings", () => {
    const a = actions();
    render(<TerminalsItem root="remote://devbox/srv/app" localTerminals={9} sessions={count(3)} actions={a} />);
    fireEvent.click(screen.getByRole("button", { name: "3 sessions" }));
    expect(a.openServerSessions).toHaveBeenCalledWith("devbox");
  });

  it("dims a stale count and says as of", () => {
    render(<TerminalsItem root="remote://devbox/srv/app" localTerminals={0} sessions={count(3, true)} actions={actions()} />);
    const b = screen.getByRole("button");
    expect(b.textContent).toContain("as of");
    expect(b.className).toContain("opacity-60");
  });

  it("does not dim a fresh count", () => {
    render(<TerminalsItem root="remote://devbox/srv/app" localTerminals={0} sessions={count(3)} actions={actions()} />);
    const b = screen.getByRole("button");
    expect(b.textContent).toBe("3 sessions");
    expect(b.className).not.toContain("opacity-60");
  });

  it("draws nothing for a remote folder not read yet", () => {
    const { container } = render(<TerminalsItem root="remote://devbox/srv/app" localTerminals={0} sessions={null} actions={actions()} />);
    expect(container.firstChild).toBeNull();
  });
});
