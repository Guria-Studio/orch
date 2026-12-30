// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ status: vi.fn(), setPrefs: vi.fn(), cliUsage: vi.fn(), usageSpend: vi.fn() }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Projects: { Status: h.status, SetPrefs: h.setPrefs, CLIUsage: h.cliUsage, UsageSpend: h.usageSpend, SetLanguage: vi.fn() },
  Servers: {},
  ChatService: {},
}));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn() }));

import { SettingsPage, type Section } from "./Settings";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const prefs = { defaultAgent: "", shell: "/bin/zsh", fontSize: 0, notificationsOff: false, usageOff: [] };

function mount(section: Section) {
  h.setPrefs.mockResolvedValue(undefined);
  return render(
    <SettingsPage section={section} onSection={() => {}} prefs={prefs} onSaved={() => {}} onChanged={() => {}} workspaces={[]} servers={{ servers: [], onServer: () => {}, onTerminal: () => {} }} />,
  );
}

describe("Settings sections in groups and rows", () => {
  it("says once what a folder can be", async () => {
    h.status.mockResolvedValue({ paths: ["/code/demo"] });
    mount("folders");
    await screen.findByText("/code/demo");
    expect(screen.getAllByText(/a code repository, or an orch project/)).toHaveLength(1);
  });

  it("saves the shell from its row, named by the row's title", async () => {
    mount("terminal");
    const group = screen.getByRole("group", { name: "New terminals" });
    const shell = within(group).getByRole("textbox", { name: "Shell" });
    fireEvent.change(shell, { target: { value: "/bin/fish" } });
    fireEvent.blur(shell);
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ shell: "/bin/fish" })));
    expect(within(group).getByRole("spinbutton", { name: "Font size" })).toBeTruthy();
  });

  it("turns system notifications off from its switch", async () => {
    mount("notifications");
    fireEvent.click(screen.getByRole("switch", { name: "System notifications" }));
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ notificationsOff: true })));
  });

  it("names the language select by its row", () => {
    mount("language");
    expect(screen.getByRole("combobox", { name: "Language" })).toBeTruthy();
  });

  it("lists each CLI as a row with its state and its own switch", async () => {
    h.cliUsage.mockResolvedValue([
      { id: "codex", name: "Codex", detected: true, via: "PATH", off: false },
      { id: "gemini", name: "Gemini", detected: false, via: "", off: true },
    ]);
    h.usageSpend.mockResolvedValue([]);
    mount("usage");
    const group = await screen.findByRole("group", { name: "AI CLIs" });
    expect(await within(group).findByText("Connected via PATH")).toBeTruthy();
    expect(within(group).getByText("Not found on this machine")).toBeTruthy();
    expect(within(group).getByRole("switch", { name: "Gemini usage" }).getAttribute("aria-checked")).toBe("false");
    fireEvent.click(within(group).getByRole("switch", { name: "Codex usage" }));
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ usageOff: ["codex"] })));
    expect(screen.getByRole("switch", { name: "Live Claude usage" })).toBeTruthy();
  });

  it("has the judge's section, which needs a project", () => {
    mount("judge");
    expect(screen.getByRole("button", { name: "Judge" }).getAttribute("aria-current")).toBe("page");
    expect(screen.getByText(/No project to show/)).toBeTruthy();
  });

  it("marks the section shown in the nav", () => {
    mount("shortcuts");
    expect(screen.getByRole("button", { name: "Shortcuts" }).getAttribute("aria-current")).toBe("page");
    expect(screen.getByRole("button", { name: "About" }).getAttribute("aria-current")).toBeNull();
  });
});
