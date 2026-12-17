// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ check: vi.fn(), open: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: { CheckForUpdate: h.check } }));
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

  it("hides a dismissed version", async () => {
    h.check.mockResolvedValue({ current: "v0.30.0", latest: "v0.31.0", url });
    render(<UpdateNotice />);
    fireEvent.click(await screen.findByRole("button", { name: "Dismiss" }));
    expect(screen.queryByText(/is available/)).toBeNull();
    expect(localStorage.getItem("orch.desktopUpdate.dismissed")).toBe("v0.31.0");
  });

  it("shows nothing when the check is off or up to date", async () => {
    h.check.mockResolvedValue({ current: "v0.31.0", off: "setting" });
    const { container } = render(<UpdateNotice />);
    await vi.waitFor(() => expect(h.check).toHaveBeenCalled());
    expect(container.textContent).toBe("");
  });
});
