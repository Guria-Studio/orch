// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ORDER } from "../statusBar";

const h = vi.hoisted(() => ({ setPrefs: vi.fn() }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Projects: { SetPrefs: h.setPrefs },
  Servers: {},
  ChatService: {},
  Skills: {},
}));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn() }));

import { SettingsPage } from "./Settings";
import { SWITCHES } from "./SettingsStatusBar";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function mount(statusBarOff: string[] = []) {
  h.setPrefs.mockResolvedValue(undefined);
  const prefs = { defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [], statusBarOff };
  return render(<SettingsPage section="statusbar" onSection={() => {}} prefs={prefs} onSaved={() => {}} onChanged={() => {}} workspaces={[]} servers={{ servers: [], onServer: () => {}, onTerminal: () => {} }} />);
}

const LABELS = ["Tasks", "Server", "Branch", "Terminals", "Quota", "Spend", "Agents", "Ports", "Refresh", "Projects"];

describe("Settings > Status bar", () => {
  it("has Status bar in the nav, after Usage", () => {
    mount();
    const names = within(screen.getByRole("navigation")).getAllByRole("button").map((b) => b.textContent?.trim());
    expect(names).toContain("Status bar");
    expect(names.indexOf("Status bar")).toBe(names.indexOf("Usage") + 1);
  });

  it("lists one labelled switch per item, in the footer's order, each reachable by Tab", () => {
    mount();
    expect(SWITCHES).toEqual(["tasks", "server", "branch", "terminals", "quota", "spend", "agents", "ports", "refresh", "projects"]);
    expect(ORDER.indexOf("running")).toBeLessThan(ORDER.indexOf("projects"));
    const switches = screen.getAllByRole("switch");
    expect(switches).toHaveLength(LABELS.length);
    LABELS.forEach((label, i) => {
      expect(screen.getAllByRole("switch", { name: new RegExp(`^${label}`) })[0]).toBe(switches[i]);
      expect(switches[i].tabIndex).toBeGreaterThanOrEqual(0);
      expect(switches[i].getAttribute("aria-checked")).toBe("true");
    });
  });

  it("saves the item off, and on again takes it out of the list", async () => {
    mount();
    fireEvent.click(screen.getByRole("switch", { name: /^Branch/ }));
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ statusBarOff: ["branch"] })));
    cleanup();
    mount(["branch"]);
    const branch = screen.getByRole("switch", { name: /^Branch/ });
    expect(branch.getAttribute("aria-checked")).toBe("false");
    fireEvent.click(branch);
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenLastCalledWith(expect.objectContaining({ statusBarOff: [] })));
  });
});
