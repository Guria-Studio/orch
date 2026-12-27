// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ check: vi.fn(), open: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Updates: { Status: h.check } }));
vi.mock("@wailsio/runtime", () => ({ Browser: { OpenURL: h.open }, Events: { On: () => () => {} } }));

import { UpdateNotice, UpdateReady } from "./UpdateNotice";
import { updateStore } from "../updates";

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

describe("UpdateReady", () => {
  const ready = { current: "v0.30.0", latest: "v0.31.0", url, phase: "ready", version: "v0.31.0", atQuit: true };

  it("says a ready version installs when you quit, and asks before restarting, with no dismiss", async () => {
    h.check.mockResolvedValue(ready);
    render(<UpdateReady />);
    const button = await screen.findByRole("button", { name: "v0.31.0 is ready · Restart now" });
    expect(button.getAttribute("title")).toBe("It installs when you quit orch");
    expect(screen.queryByRole("button", { name: "Dismiss" })).toBeNull();
    fireEvent.click(button);
    expect(updateStore.snapshot().confirm).toBe(true);
  });

  it("shows nothing before there is a ready version", async () => {
    h.check.mockResolvedValue({ ...ready, phase: "downloading" });
    const { container } = render(<UpdateReady />);
    await vi.waitFor(() => expect(h.check).toHaveBeenCalled());
    expect(container.textContent).toBe("");
  });

  it("takes the place of the release link, and reads the answer once for both", async () => {
    h.check.mockResolvedValue(ready);
    render(
      <>
        <UpdateNotice />
        <UpdateNotice />
        <UpdateReady />
      </>,
    );
    await screen.findByRole("button", { name: /Restart now/ });
    expect(screen.queryByRole("button", { name: /is available/ })).toBeNull();
    expect(h.check).toHaveBeenCalledTimes(1);
  });
});

describe("UpdateReady with the download switch off", () => {
  it("does not promise an install at quit that will not happen", async () => {
    h.check.mockResolvedValue({ current: "v0.30.0", phase: "ready", version: "v0.31.0", atQuit: false });
    render(<UpdateReady />);
    const button = await screen.findByRole("button", { name: /Restart now/ });
    expect(button.getAttribute("title")).toBe("Restart to install it. Quitting orch alone does not.");
  });
});

describe("UpdateNotice while something else is true", () => {
  const found = { current: "v0.30.0", latest: "v0.31.0", url };

  it.each([
    [{ phase: "downloading", version: "v0.31.0", percent: 40 }, "Downloading orch v0.31.0…"],
    [{ phase: "verifying", version: "v0.31.0" }, "Checking orch v0.31.0…"],
    [{ phase: "verifying" }, "Checking orch v0.31.0…"],
  ])("says what is happening, with no link: %j", async (status, text) => {
    h.check.mockResolvedValue({ ...found, ...status });
    render(<UpdateNotice />);
    expect(await screen.findByText(text)).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("says which macOS a version needs, not that it is available", async () => {
    h.check.mockResolvedValue({ ...found, phase: "error", reason: "system", needs: "15.0" });
    render(<UpdateNotice />);
    expect(await screen.findByText("orch v0.31.0 needs macOS 15.0")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /is available/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByText(/needs macOS/)).toBeNull();
  });

  it("links the release where the person has to download it by hand", async () => {
    h.check.mockResolvedValue({ ...found, phase: "unavailable", reason: "dmg" });
    render(<UpdateNotice />);
    expect(await screen.findByRole("button", { name: "orch v0.31.0 is available" })).toBeTruthy();
  });
});
