// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  about: vi.fn(),
  setPrefs: vi.fn(),
  checkNow: vi.fn(),
  check: vi.fn(),
  installed: vi.fn(),
  orchSkills: vi.fn(),
  installSkills: vi.fn(),
  setAutoSend: vi.fn(),
  download: vi.fn(),
  cancel: vi.fn(),
  atQuit: vi.fn(),
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Projects: { About: h.about, SetPrefs: h.setPrefs, },
  Updates: { Status: h.check, CheckNow: h.checkNow, Download: h.download, Cancel: h.cancel, InstallAtQuit: h.atQuit, RestartNow: vi.fn() },
  Servers: {},
  ChatService: { InstalledAgents: h.installed },
  Skills: { OrchSkills: h.orchSkills, InstallOrchSkills: h.installSkills },
  Findings: { SetAutoSend: h.setAutoSend },
}));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn() }));

import { SettingsPage } from "./Settings";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const about = { version: "v0.31.0", orch: "/Users/me/.orch/bin/k/orch", orchSource: "bundled", orchVersion: "orch version v0.31.0", orchMismatch: false, settings: "/x", onPath: "/usr/local/bin/orch", keepAwake: true };
const agent = (id: string, name: string, cli: string) => ({ id, name, cli, via: "PATH", command: cli, terminal: true, chat: true, chatCommand: "", chatError: "" });
const skills = (claude: string, codex: string) => [
  { target: "claude", dir: "/h/.claude/skills", state: claude, current: claude === "installed" ? 9 : 0, different: 0, total: 9 },
  { target: "codex", dir: "/h/.codex/skills", state: codex, current: codex === "installed" ? 9 : 0, different: 0, total: 9 },
];

function mount(over: Record<string, unknown> = {}, { a = about, onSaved = () => {}, agents = [agent("claude-acp", "Claude", "claude"), agent("codex-acp", "Codex", "codex"), agent("pi-acp", "Pi", "pi")], state = skills("missing", "installed"), update = { current: "v0.31.0" } as Record<string, unknown> } = {}) {
  h.about.mockResolvedValue(a);
  h.check.mockResolvedValue(update);
  h.setPrefs.mockResolvedValue(undefined);
  h.installed.mockResolvedValue(agents);
  h.orchSkills.mockResolvedValue(state);
  h.setAutoSend.mockResolvedValue(undefined);
  const prefs = { defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [], ...over };
  const page = (more: Record<string, unknown> = {}) => <SettingsPage section="general" onSection={() => {}} prefs={{ ...prefs, ...more }} onSaved={onSaved} onChanged={() => {}} workspaces={[]} servers={{ servers: [], onServer: () => {}, onTerminal: () => {} }} />;
  const view = render(page());
  return { ...view, setPrefs: (more: Record<string, unknown>) => view.rerender(page(more)) };
}

describe("Settings > General", () => {
  it("shows the last update check, and that it failed", async () => {
    const url = "https://github.com/Guria-Studio/orch/releases/tag/v0.32.0";
    mount({}, { update: { current: "v0.31.0", latest: "v0.32.0", url, checkedAt: "2026-12-16T12:00:00Z", checkFailed: true } });
    expect(await screen.findByText("The last check failed")).toBeTruthy();
    expect(screen.getByText(/^Last successful check: Dec 16/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "v0.32.0 is out" })).toBeTruthy();
    expect(screen.queryByText("Up to date")).toBeNull();
    expect(h.checkNow).not.toHaveBeenCalled();
  });

  it("does not call a failed Check now up to date", async () => {
    h.checkNow.mockResolvedValue({ current: "v0.31.0", checkFailed: true });
    mount();
    fireEvent.click(await screen.findByRole("button", { name: "Check now" }));
    expect(await screen.findByText("The last check failed")).toBeTruthy();
    expect(screen.queryByText("Up to date")).toBeNull();
  });

  it("says up to date after a Check now that found nothing newer", async () => {
    h.checkNow.mockResolvedValue({ current: "v0.31.0" });
    mount();
    expect(screen.queryByText("Up to date")).toBeNull();
    fireEvent.click(await screen.findByRole("button", { name: "Check now" }));
    expect(await screen.findByText("Up to date")).toBeTruthy();
  });

  const notReady = "The newest release has no app yet: a new version may be on its way";

  it("does not call a release without its app up to date", async () => {
    h.checkNow.mockResolvedValue({ current: "v0.31.0", pending: true, checkedAt: "2026-12-16T12:00:00Z" });
    mount({}, { update: { current: "v0.31.0", checkedAt: "2026-12-16T12:00:00Z" } });
    expect(await screen.findByText("Up to date")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Check now" }));
    expect(await screen.findByText(notReady)).toBeTruthy();
    expect(screen.queryByText("Up to date")).toBeNull();
  });

  const release = "https://github.com/Guria-Studio/orch/releases/tag/v0.32.0";
  const found = { current: "v0.31.0", latest: "v0.32.0", url: release };

  it("says in plain words why a version was not installed", async () => {
    mount({}, { update: { current: "v0.31.0", failed: { version: "v0.32.0", reason: "self-check" } } });
    expect(await screen.findByText("v0.32.0 was not installed: the new version did not start on this Mac.")).toBeTruthy();
    cleanup();
    mount({}, { update: { current: "v0.31.0", failed: { version: "v0.32.0", reason: "system", needs: "14.0" } } });
    expect(await screen.findByText("v0.32.0 needs macOS 14.0 or later.")).toBeTruthy();
  });

  it("switches automatic download, saying that off downloads nothing", async () => {
    mount();
    const sw = await screen.findByRole("switch", { name: "Download updates automatically" });
    expect(sw.getAttribute("aria-checked")).toBe("true");
    expect(screen.getByText(/Off: nothing is downloaded or installed until you ask/)).toBeTruthy();
    fireEvent.click(sw);
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ updateDownloadOff: true })));
  });

  it("offers Install and restart with the switch off, then the progress and Cancel", async () => {
    mount({ updateDownloadOff: true }, { update: { ...found, phase: "idle" } });
    const install = await screen.findByRole("button", { name: "Install and restart" });
    expect(h.download).not.toHaveBeenCalled();
    h.check.mockResolvedValue({ ...found, phase: "downloading", version: "v0.32.0", percent: 40 });
    fireEvent.click(install);
    expect(await screen.findByText("Downloading v0.32.0: 40%.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel download" }));
    expect(h.cancel).toHaveBeenCalled();
  });

  it("says why orch cannot update itself, with no button for it", async () => {
    mount({}, { update: { ...found, phase: "unavailable", reason: "dmg" } });
    expect(await screen.findByText("orch cannot update itself while it runs from the disk image. Move it to Applications and open it from there.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Install and restart" })).toBeNull();
  });

  it("says why the last try failed, and offers it again only where that can help", async () => {
    mount({}, { update: { ...found, phase: "error", reason: "network" } });
    expect(await screen.findByText("The download of v0.32.0 failed: the connection was lost or GitHub did not answer.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Install and restart" })).toBeTruthy();
    cleanup();
    mount({}, { update: { ...found, phase: "error", reason: "signature" } });
    expect(await screen.findByText("v0.32.0 will not be installed: its signature is not the one of this app.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Install and restart" })).toBeNull();
    cleanup();
    mount({}, { update: { ...found, phase: "error", reason: "system", needs: "14.0" } });
    expect(await screen.findByText("v0.32.0 needs macOS 14.0 or later.")).toBeTruthy();
  });

  it("says which macOS this Mac has when a version needs a newer one", async () => {
    mount({}, { update: { ...found, phase: "error", reason: "system", needs: "15.0", system: "14.5" } });
    expect(await screen.findByText("v0.32.0 needs macOS 15.0 or later. Your Mac has macOS 14.5. orch will not download it.")).toBeTruthy();
  });

  it("says a ready version installs when you quit", async () => {
    mount({}, { update: { ...found, phase: "ready", version: "v0.32.0", atQuit: true } });
    expect(await screen.findByText("v0.32.0 is ready. It installs when you quit orch; closing the window does not quit it.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Restart now" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Install when I quit" })).toBeNull();
  });

  it("installs a ready version at quit only if chosen, with the switch off", async () => {
    const ready = { ...found, phase: "ready", version: "v0.32.0" };
    mount({ updateDownloadOff: true }, { update: ready });
    const choose = await screen.findByRole("button", { name: "Install when I quit" });
    expect(screen.getByText("v0.32.0 is ready. It will not install by itself, because automatic download is off.")).toBeTruthy();
    h.check.mockResolvedValue({ ...ready, atQuit: true });
    fireEvent.click(choose);
    expect(h.atQuit).toHaveBeenCalledWith(true);
    fireEvent.click(await screen.findByRole("button", { name: "Do not install on quit" }));
    expect(h.atQuit).toHaveBeenCalledWith(false);
  });

  it("says nothing is downloaded or installed with the check off", async () => {
    mount({ updateCheckOff: true }, { update: { ...found, off: "setting", phase: "idle" } });
    expect(await screen.findByText("Update check is off, so orch does not download or install updates.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Install and restart" })).toBeNull();
  });

  it("reads the check again when Update check is switched", async () => {
    const url = "https://github.com/Guria-Studio/orch/releases/tag/v0.32.0";
    h.checkNow.mockResolvedValue({ current: "v0.31.0", latest: "v0.32.0", url });
    const view = mount();
    fireEvent.click(await screen.findByRole("button", { name: "Check now" }));
    expect(await screen.findByRole("button", { name: "v0.32.0 is out" })).toBeTruthy();
    h.check.mockResolvedValue({ current: "v0.31.0", off: "setting" });
    view.setPrefs({ updateCheckOff: true });
    await vi.waitFor(() => expect(screen.queryByRole("button", { name: "v0.32.0 is out" })).toBeNull());
    h.check.mockResolvedValue({ current: "v0.31.0", latest: "v0.32.0", url });
    view.setPrefs({ updateCheckOff: false });
    expect(await screen.findByRole("button", { name: "v0.32.0 is out" })).toBeTruthy();
  });

  it("lists General first in the nav", () => {
    mount();
    const nav = screen.getByRole("navigation");
    expect(within(nav).getAllByRole("button")[0].textContent).toContain("General");
  });

  it("switches the confirmations that exist, asking by default", async () => {
    mount();
    const code = await screen.findByRole("switch", { name: "Run a chat code block of several lines" });
    const worktree = screen.getByRole("switch", { name: "First Source Control change in a task's worktree" });
    expect(code.getAttribute("aria-checked")).toBe("true");
    expect(worktree.getAttribute("aria-checked")).toBe("true");
    fireEvent.click(code);
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ confirmCodeRunOff: true })));
    fireEvent.click(worktree);
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ confirmWorktreeWriteOff: true })));
  });

  it("says where a terminal finds orch, or that it does not", async () => {
    mount();
    expect(await screen.findByText("/usr/local/bin/orch")).toBeTruthy();
    expect(screen.getByText("On PATH")).toBeTruthy();
    cleanup();
    mount({}, { a: { ...about, onPath: "" } });
    expect(await screen.findByText("Not on PATH")).toBeTruthy();
  });

  it("shows the skills per detected agent and installs them only on a click", async () => {
    h.installSkills.mockResolvedValue(skills("installed", "installed"));
    mount();
    expect(await screen.findByText("Claude: not installed")).toBeTruthy();
    expect(screen.getByText("Codex: installed")).toBeTruthy();
    expect(screen.queryByText(/^Pi:/)).toBeNull();
    expect(h.installSkills).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Install for 1 more agent" }));
    await vi.waitFor(() => expect(h.installSkills).toHaveBeenCalledWith(["claude"]));
    expect(await screen.findByText("Claude: installed")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Install for/ })).toBeNull();
  });

  it("checks for updates on demand and sets the daily check Off or Check", async () => {
    h.checkNow.mockResolvedValue({ current: "v0.31.0", latest: "v0.32.0", url: "https://example.invalid/v0.32.0" });
    mount();
    expect(await screen.findByText("orch desktop v0.31.0")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Check now" }));
    expect(await screen.findByRole("button", { name: "v0.32.0 is out" })).toBeTruthy();
    const group = screen.getByRole("radiogroup", { name: "Update check" });
    expect(within(group).getByRole("radio", { name: "Check" }).getAttribute("aria-checked")).toBe("true");
    fireEvent.click(within(group).getByRole("radio", { name: "Off" }));
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ updateCheckOff: true })));
  });

  it("keeps the computer awake during a run, on macOS only", async () => {
    mount();
    const group = await screen.findByRole("radiogroup", { name: "Keep the computer awake" });
    expect(within(group).getByRole("radio", { name: "Off" }).getAttribute("aria-checked")).toBe("true");
    fireEvent.click(within(group).getByRole("radio", { name: "While a run is going" }));
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ keepAwake: "run" })));
    cleanup();
    mount({}, { a: { ...about, keepAwake: false } });
    await screen.findByText("orch desktop v0.31.0");
    expect(screen.queryByRole("radiogroup", { name: "Keep the computer awake" })).toBeNull();
  });

  it("turns sending the agents' reports about orch automatically on and off, saying they become public issues", async () => {
    const onSaved = vi.fn();
    mount({}, { onSaved });
    const sw = await screen.findByRole("switch", { name: "Send agents' reports about orch automatically" });
    expect(sw.getAttribute("aria-checked")).toBe("false");
    expect(screen.getByText(/public GitHub issues on Guria-Studio\/orch under your gh login/)).toBeTruthy();
    fireEvent.click(sw);
    await vi.waitFor(() => expect(h.setAutoSend).toHaveBeenCalledWith(true));
    expect(h.setPrefs).not.toHaveBeenCalled();
    await vi.waitFor(() => expect(onSaved).toHaveBeenCalled());
    cleanup();
    mount({ findingsAutoSend: true });
    const on = await screen.findByRole("switch", { name: "Send agents' reports about orch automatically" });
    expect(on.getAttribute("aria-checked")).toBe("true");
    fireEvent.click(on);
    await vi.waitFor(() => expect(h.setAutoSend).toHaveBeenCalledWith(false));
  });
});
