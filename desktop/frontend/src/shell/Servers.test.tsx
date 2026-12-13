// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { act } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ on: null as null | ((ev: { data: unknown }) => void), api: { List: vi.fn(), Add: vi.fn(), Connect: vi.fn(), Disconnect: vi.fn() }, openHome: vi.fn() }));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (_: string, fn: (ev: { data: unknown }) => void) => ((h.on = fn), () => {}) },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Servers: h.api }));
vi.mock("../remoteTerminals", () => ({ openHome: h.openHome }));

import { Servers } from "./Servers";

const info = (over: Record<string, unknown> = {}) => ({
  id: "ab12cd34", name: "devbox", target: "me@devbox", state: "offline", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...over,
});

beforeEach(() => {
  h.api.List.mockResolvedValue([]);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("Servers", () => {
  it("lists a server after it is added", async () => {
    h.api.Add.mockResolvedValue(info());
    render(<Servers onTerminal={() => {}} />);
    fireEvent.change(screen.getByLabelText("user@host or ssh alias"), { target: { value: "me@devbox" } });
    fireEvent.change(screen.getByLabelText("Name (optional)"), { target: { value: "devbox" } });
    fireEvent.click(screen.getByText("Add server"));
    expect(await screen.findByText("devbox")).toBeTruthy();
    expect(h.api.Add).toHaveBeenCalledWith("me@devbox", "devbox");
  });

  it("shows Open terminal once a connected event arrives, and opens a home terminal", async () => {
    h.api.List.mockResolvedValue([info()]);
    h.openHome.mockResolvedValue("ab12cd34:t1");
    const onTerminal = vi.fn();
    render(<Servers onTerminal={onTerminal} />);
    await screen.findByText("devbox");
    expect(screen.queryByText("Open terminal")).toBeNull();
    act(() => h.on?.({ data: info({ state: "connected" }) }));
    fireEvent.click(await screen.findByText("Open terminal"));
    await vi.waitFor(() => expect(onTerminal).toHaveBeenCalled());
    expect(onTerminal.mock.calls[0][1]).toBe("ab12cd34:t1");
  });

  it("shows a refused add as its coded text", async () => {
    h.api.Add.mockRejectedValue({ message: "bad", cause: { code: "remote.bad_target", params: { target: "a b" } } });
    render(<Servers onTerminal={() => {}} />);
    fireEvent.change(screen.getByLabelText("user@host or ssh alias"), { target: { value: "a b" } });
    fireEvent.click(screen.getByText("Add server"));
    expect((await screen.findByRole("alert")).textContent).toContain("a b is not a valid server or remote folder");
  });
});
