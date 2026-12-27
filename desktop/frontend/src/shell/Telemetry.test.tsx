// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  setting: vi.fn(),
  setOn: vi.fn(),
  closeNotice: vi.fn(),
  reset: vi.fn(),
  copy: vi.fn(),
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() }, Clipboard: { SetText: h.copy } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Telemetry: { Setting: h.setting, SetOn: h.setOn, CloseNotice: h.closeNotice, Reset: h.reset },
}));

import { setLanguage } from "../i18n";
import { telemetryStore } from "../telemetry";
import { TelemetryCard } from "./TelemetryCard";
import { TelemetryGroup } from "./SettingsTelemetry";

const due = { on: true, destination: true, reason: "no-notice", notice: true, installId: "", lastSent: "" };
const sending = { ...due, reason: "", notice: false, installId: "1f2e3d4c5b6a79880716253443526170", lastSent: "" };
const nowhere = { ...due, reason: "no-destination", destination: false, notice: false };

beforeEach(() => {
  h.setting.mockResolvedValue(due);
  h.copy.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  telemetryStore.clear();
  setLanguage("en");
});

const settled = () => act(async () => {});

describe("the notice card", () => {
  it("says the approved text, and what is sent and never sent", async () => {
    render(<TelemetryCard />);
    const card = await screen.findByRole("region", { name: "Anonymous error reports." });
    expect(card.textContent).toContain("When orch fails, it sends what failed and where inside orch. Never your code, prompts, names or paths. You can turn this off any time in Settings.");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(within(card).queryByText("Never sent")).toBeNull();
    const see = within(card).getByRole("button", { name: "See what is sent" });
    expect(see.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(see);
    expect(see.getAttribute("aria-expanded")).toBe("true");
    expect(within(card).getByText("Never sent")).toBeTruthy();
    // Reading is not closing.
    expect(h.closeNotice).not.toHaveBeenCalled();
  });

  it.each([
    ["es", "Informes de errores anónimos.", "Entendido", "Desactivar", "Ver qué se envía"],
    ["pt", "Relatórios de erro anônimos.", "Entendi", "Desativar", "Ver o que é enviado"],
  ] as const)("speaks %s", async (lang, title, ok, off, see) => {
    setLanguage(lang);
    render(<TelemetryCard />);
    const card = await screen.findByRole("region", { name: title });
    for (const name of [ok, off, see]) expect(within(card).getByRole("button", { name })).toBeTruthy();
  });

  it.each([
    ["Got it", false],
    ["Turn off", true],
  ])("%s closes it", async (name, off) => {
    h.closeNotice.mockResolvedValue({ ...sending, on: !off });
    render(<TelemetryCard />);
    fireEvent.click(await screen.findByRole("button", { name }));
    await waitFor(() => expect(screen.queryByRole("region")).toBeNull());
    expect(h.closeNotice.mock.calls).toEqual([[off]]);
  });

  it("stays, and closes nothing, when the window is hidden or left", async () => {
    const view = render(<TelemetryCard />);
    await screen.findByRole("region");
    fireEvent(document, new Event("visibilitychange"));
    fireEvent(window, new Event("blur"));
    fireEvent(window, new Event("beforeunload"));
    fireEvent.keyDown(window, { key: "Escape" });
    view.unmount();
    expect(h.closeNotice).not.toHaveBeenCalled();
  });

  it("does not appear while there is nowhere to send", async () => {
    h.setting.mockResolvedValue(nowhere);
    render(<TelemetryCard />);
    await settled();
    expect(screen.queryByRole("region")).toBeNull();
  });
});

const SERVERS = "orch on your servers follows this while the app is connected to them. If any connected computer, or the server itself, says no, nothing is sent from there.";

describe("Settings > General, error reports", () => {
  const mount = async (s: object) => {
    h.setting.mockResolvedValue(s);
    render(<TelemetryGroup />);
    return screen.findByRole("switch", { name: "Send anonymous error reports" });
  };

  it("switches them off, saying what servers follow", async () => {
    const sw = await mount(sending);
    expect(sw.getAttribute("aria-checked")).toBe("true");
    expect(screen.getByText(SERVERS)).toBeTruthy();
    // And again under what is sent.
    fireEvent.click(screen.getByRole("button", { name: "Details" }));
    expect(screen.getAllByText(SERVERS)).toHaveLength(2);
    h.setOn.mockResolvedValue({ ...sending, on: false, reason: "off", installId: "" });
    fireEvent.click(sw);
    expect(await screen.findByText("Nothing is sent: you turned it off.")).toBeTruthy();
    expect(h.setOn.mock.calls).toEqual([[false]]);
    expect(sw.getAttribute("aria-checked")).toBe("false");
  });

  it("follows a change made in a terminal when the window is focused again", async () => {
    const sw = await mount(sending);
    h.setting.mockResolvedValue({ ...sending, on: false, reason: "off" });
    fireEvent(window, new Event("focus"));
    await waitFor(() => expect(sw.getAttribute("aria-checked")).toBe("false"));
  });

  it("promises nothing while there is nowhere to send", async () => {
    await mount(nowhere);
    expect(screen.getByText(/This version of orch has nowhere to send error reports, so nothing is sent/)).toBeTruthy();
    expect(screen.queryByText(/it sends what failed/)).toBeNull();
    expect(screen.queryByText("What is sent")).toBeNull();
    expect(screen.getByText("None has been sent from this computer.")).toBeTruthy();
  });

  it.each([
    ["do-not-track", "Nothing is sent: DO_NOT_TRACK is set."],
    ["unreadable-choice", "Nothing is sent: ~/.orch/telemetry.json cannot be read."],
    ["dev-build", "Nothing is sent: this is a development build."],
    ["ci", "Nothing is sent: CI is set."],
    ["bad-endpoint", "Nothing is sent: the endpoint in ~/.orch/telemetry.json is not a DSN (https://key@host/project-number)."],
    ["no-notice", "Nothing is sent until you close the notice."],
  ])("gives the reason %s", async (reason, text) => {
    await mount({ ...sending, reason });
    expect(screen.getByText(text)).toBeTruthy();
  });

  it("shows the last report exactly as it left", async () => {
    await mount({ ...sending, lastSent: '{"event_id":"x"}\n{"type":"event"}\n' });
    const show = screen.getByRole("button", { name: "Show" });
    fireEvent.click(show);
    expect(document.querySelector("pre")!.textContent).toBe('{"event_id":"x"}\n{"type":"event"}\n');
    expect(show.getAttribute("aria-expanded")).toBe("true");
  });

  it("copies the install number and resets it", async () => {
    await mount(sending);
    fireEvent.click(screen.getByRole("button", { name: "Copy install number" }));
    await waitFor(() => expect(h.copy).toHaveBeenCalledWith("1f2e3d4c5b6a79880716253443526170"));
    h.reset.mockResolvedValue({ ...sending, installId: "aaaa0000bbbb1111cccc2222dddd3333" });
    fireEvent.click(screen.getByRole("button", { name: "Reset" }));
    expect(await screen.findByText("aaaa0000bbbb1111cccc2222dddd3333")).toBeTruthy();
  });

  it("has no number to copy or reset when there is none", async () => {
    await mount({ ...sending, installId: "" });
    expect(screen.getByText("None yet")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Copy install number" })).toBeNull();
    expect((screen.getByRole("button", { name: "Reset" }) as HTMLButtonElement).disabled).toBe(true);
  });
});
