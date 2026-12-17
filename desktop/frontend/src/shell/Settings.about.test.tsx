// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ about: vi.fn(), setPrefs: vi.fn() }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Projects: { About: h.about, SetPrefs: h.setPrefs },
  Servers: {},
  ChatService: {},
}));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn() }));

import { SettingsPage } from "./Settings";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const prefs = { defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] };

function mount() {
  return render(
    <SettingsPage section="about" onSection={() => {}} prefs={prefs} onSaved={() => {}} onChanged={() => {}} workspaces={[]} servers={{ servers: [], onServer: () => {}, onTerminal: () => {} }} />,
  );
}

describe("Settings > About", () => {
  it("says where the orch comes from and when it is not the app's version", async () => {
    h.about.mockResolvedValue({ version: "v0.31.0", orch: "/opt/homebrew/bin/orch", orchSource: "path", orchVersion: "orch version v0.29.0", orchMismatch: true, settings: "/x/desktop.json" });
    mount();
    expect(await screen.findByText("(from PATH)")).toBeTruthy();
    expect(screen.getByRole("status").textContent).toContain("This orch is v0.29.0, the app is v0.31.0");
  });

  it("names the bundled orch without a warning", async () => {
    h.about.mockResolvedValue({ version: "v0.31.0", orch: "/Users/me/.orch/bin/v0.31.0-abc/orch", orchSource: "bundled", orchVersion: "orch version v0.31.0", orchMismatch: false, settings: "/x" });
    mount();
    expect(await screen.findByText("(bundled with the app)")).toBeTruthy();
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("centres its column at the width of chat, Home and Files", async () => {
    h.about.mockResolvedValue({ version: "v0.31.0", orch: "", orchSource: "", orchVersion: "", orchMismatch: false, settings: "/x" });
    mount();
    const column = screen.getByRole("heading", { name: "About" }).closest(".px-8")!;
    const classes = (column.getAttribute("class") ?? "").split(/\s+/);
    expect(classes).toEqual(expect.arrayContaining(["mx-auto", "max-w-3xl"]));
    expect(classes).not.toContain("max-w-2xl");
  });

  it("turns the update check off, and declares what it sends", async () => {
    h.about.mockResolvedValue({ version: "v0.31.0", orch: "", orchSource: "", orchVersion: "", orchMismatch: false, settings: "/x" });
    h.setPrefs.mockResolvedValue(undefined);
    mount();
    expect(screen.getByText(/api\.github\.com/)).toBeTruthy();
    const sw = screen.getByRole("switch", { name: "Check for updates" });
    expect(sw.getAttribute("aria-checked")).toBe("true");
    fireEvent.click(sw);
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ updateCheckOff: true })));
  });
});
