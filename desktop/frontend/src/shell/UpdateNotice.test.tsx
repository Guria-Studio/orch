// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ check: vi.fn(), open: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Updates: { Status: h.check } }));
vi.mock("@wailsio/runtime", () => ({ Browser: { OpenURL: h.open } }));

import { UpdateNotice } from "./UpdateNotice";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  localStorage.clear();
});

const url = "https://github.com/Guria-Studio/orch/releases/tag/v0.31.0";

describe("UpdateNotice", () => {
  it("links a newer app to its release page, and only opens it", async () => {
    h.check.mockResolvedValue({ current: "v0.30.0", latest: "v0.31.0", url });
    render(<UpdateNotice />);
    fireEvent.click(await screen.findByRole("button", { name: "orch v0.31.0 is available" }));
    expect(h.open).toHaveBeenCalledWith(url);
  });

  // The app's first check ends after the window has asked once.
  it("shows a release found after the window opened within a minute", async () => {
    vi.useFakeTimers();
    try {
      h.check.mockResolvedValueOnce({ current: "v0.30.0" }).mockResolvedValue({ current: "v0.30.0", latest: "v0.31.0", url });
      render(<UpdateNotice />);
      await act(() => vi.advanceTimersByTimeAsync(60_000));
      expect(screen.getByRole("button", { name: "orch v0.31.0 is available" })).toBeTruthy();
    } finally {
      vi.useRealTimers();
    }
  });

  it("hides a dismissed version", async () => {
    h.check.mockResolvedValue({ current: "v0.30.0", latest: "v0.31.0", url });
    render(<UpdateNotice />);
    fireEvent.click(await screen.findByRole("button", { name: "Dismiss" }));
    expect(screen.queryByText(/is available/)).toBeNull();
    expect(localStorage.getItem("orch.desktopUpdate.dismissed")).toBe("v0.31.0");
  });

  it("says after an update which version orch is now, until dismissed", async () => {
    h.check.mockResolvedValue({ current: "v0.31.0", updatedTo: "v0.31.0" });
    render(<UpdateNotice />);
    expect(await screen.findByText("orch was updated to v0.31.0")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByText(/was updated/)).toBeNull();
    cleanup();
    const again = render(<UpdateNotice />);
    await vi.waitFor(() => expect(h.check).toHaveBeenCalledTimes(2));
    expect(again.container.textContent).toBe("");
  });

  it("shows nothing when the check is off or up to date", async () => {
    h.check.mockResolvedValue({ current: "v0.31.0", off: "setting" });
    const { container } = render(<UpdateNotice />);
    await vi.waitFor(() => expect(h.check).toHaveBeenCalled());
    expect(container.textContent).toBe("");
  });
});
