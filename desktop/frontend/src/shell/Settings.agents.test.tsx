// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ setPrefs: vi.fn(), installed: vi.fn(), agents: vi.fn() }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Projects: { SetPrefs: h.setPrefs, SetLanguage: vi.fn() },
  Servers: {},
  ChatService: { InstalledAgents: h.installed, Agents: h.agents },
}));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn() }));

import { usageStore } from "../usageStore";
import { SettingsPage } from "./Settings";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const claude = { id: "claude-acp", name: "Claude", cli: "claude", via: "PATH", command: "claude", terminal: true, chat: true, chatCommand: "npx -y @agentclientprotocol/claude-agent-acp", chatError: "" };
const muse = { id: "muse-code", name: "Muse", cli: "muse", via: "install dir", command: "muse", terminal: true, chat: false, chatCommand: "", chatError: "muse is not on PATH" };
const pi = { id: "pi-acp", name: "Pi", cli: "pi", via: "config", command: "pi", terminal: false, chat: true, chatCommand: "npx -y pi-acp", chatError: "" };

function mount(defaultAgent = "", { installed = [claude, muse, pi], configured = [] as string[] } = {}) {
  h.setPrefs.mockResolvedValue(undefined);
  h.installed.mockResolvedValue(installed);
  h.agents.mockResolvedValue(configured);
  const prefs = { defaultAgent, shell: "", fontSize: 0, notificationsOff: false, usageOff: [] };
  return render(
    <SettingsPage
      section="agents"
      onSection={() => {}}
      prefs={prefs}
      onSaved={() => {}}
      onChanged={() => {}}
      workspaces={configured.length ? [{ root: "/work/app" } as never] : []}
      servers={{ servers: [], onServer: () => {}, onTerminal: () => {} }}
    />,
  );
}

describe("Settings → Agents", () => {
  it("picks the default agent from the detected ones, by name", async () => {
    mount("claude-acp");
    const select = (await screen.findByRole("combobox", { name: "Default agent" })) as HTMLSelectElement;
    await vi.waitFor(() => expect(within(select).getByRole("option", { name: "Muse" })).toBeTruthy());
    expect(select.value).toBe("claude-acp");
    expect(within(select).getByRole("option", { name: "Last one you picked" })).toBeTruthy();
    fireEvent.change(select, { target: { value: "pi-acp" } });
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ defaultAgent: "pi-acp" })));
  });

  it("types a custom ACP agent id the list does not have", async () => {
    mount("");
    const select = (await screen.findByRole("combobox", { name: "Default agent" })) as HTMLSelectElement;
    await vi.waitFor(() => expect(within(select).getByRole("option", { name: "Claude" })).toBeTruthy());
    expect(screen.queryByRole("textbox", { name: "Agent id" })).toBeNull();
    fireEvent.change(select, { target: { value: "custom" } });
    expect(h.setPrefs).not.toHaveBeenCalled();
    const input = screen.getByRole("textbox", { name: "Agent id" });
    fireEvent.change(input, { target: { value: "my-agent/fast" } });
    fireEvent.blur(input);
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ defaultAgent: "my-agent/fast" })));
  });

  it("shows a saved id the list does not have, or one with a model, as custom", async () => {
    mount("claude-acp/opus");
    const select = (await screen.findByRole("combobox", { name: "Default agent" })) as HTMLSelectElement;
    await vi.waitFor(() => expect(within(select).getByRole("option", { name: "Claude" })).toBeTruthy());
    expect(select.value).toBe("custom");
    expect((screen.getByRole("textbox", { name: "Agent id" }) as HTMLInputElement).value).toBe("claude-acp/opus");
  });

  it("keeps the folders' agents as chips, not as detected options", async () => {
    mount("", { configured: ["mine"] });
    const select = (await screen.findByRole("combobox", { name: "Default agent" })) as HTMLSelectElement;
    await vi.waitFor(() => expect(within(select).getByRole("option", { name: "Claude" })).toBeTruthy());
    fireEvent.click(await screen.findByRole("button", { name: "mine" }));
    await vi.waitFor(() => expect(h.setPrefs).toHaveBeenCalledWith(expect.objectContaining({ defaultAgent: "mine" })));
    expect(within(select).queryByRole("option", { name: "mine" })).toBeNull();
  });

  it("lists each detected agent with its command and how orch can use it", async () => {
    mount();
    const group = await screen.findByRole("group", { name: "Installed on this machine" });
    expect(await screen.findByText("3 detected")).toBeTruthy();
    const ids: Record<string, string> = { Claude: "claude-acp", Muse: "muse-code", Pi: "pi-acp" };
    const row = (name: string) => {
      const el = group.querySelector(`[data-agent="${ids[name]}"]`) as HTMLElement;
      expect(within(el).getAllByText(name).length).toBeGreaterThan(0);
      return el;
    };
    expect(within(row("Claude")).getByText("claude")).toBeTruthy();
    expect(within(row("Claude")).getByText("Chat (ACP)")).toBeTruthy();
    expect(within(row("Claude")).getByText("CLI (terminal)")).toBeTruthy();
    // No chat here: says so, with the reason; still a CLI.
    expect(within(row("Muse")).queryByText("Chat (ACP)")).toBeNull();
    expect(within(row("Muse")).getByText("No chat").closest("[title]")?.getAttribute("title")).toBe("muse is not on PATH");
    expect(within(row("Muse")).getByText("CLI (terminal)")).toBeTruthy();
    // Set up, no binary: a chat, no terminal.
    expect(within(row("Pi")).getByText("Chat (ACP)")).toBeTruthy();
    expect(within(row("Pi")).queryByText("CLI (terminal)")).toBeNull();
  });

  it("looks again on Refresh, and says when nothing is found", async () => {
    mount("", { installed: [] });
    expect(await screen.findByText("No agent CLI found on this machine.")).toBeTruthy();
    h.installed.mockResolvedValue([claude]);
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(await screen.findByText("1 detected")).toBeTruthy();
    expect(h.installed).toHaveBeenCalledTimes(2);
  });

  it("also re-reads the usage snapshot on Refresh, once", async () => {
    const refresh = vi.spyOn(usageStore, "refresh").mockResolvedValue(undefined);
    mount();
    await screen.findByText("3 detected");
    expect(refresh).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    await vi.waitFor(() => expect(h.installed).toHaveBeenCalledTimes(2));
    expect(refresh).toHaveBeenCalledTimes(1);
    refresh.mockRestore();
  });
});
