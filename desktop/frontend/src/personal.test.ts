// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import "./i18n/personal";
import { setLanguage } from "./i18n";
import { PersonalSettings } from "./shell/SettingsPersonal";

// Settings > Review and hooks: the person's consent. Nothing is approved but
// what was on screen, by one deliberate press.

const api = vi.hoisted(() => ({ Read: vi.fn(), ApproveOCR: vi.fn(), ApproveHook: vi.fn() }));
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Personal: api }));
const copied = vi.hoisted(() => vi.fn(() => Promise.resolve()));
vi.mock("./clipboard", () => ({ copyOrSay: copied }));

const ocr = (over = {}) => ({ folder: "/work/app", origin: "git@host:me/app", provider: "openrouter", model: "acme/one", approved: false, problem: "", ...over });
const hook = (hash: string, over = {}) => ({ hash, events: ["run_ended"], command: ['"/bin/say"', `"${hash}"`], covers: [], timeoutS: 30, approved: false, problem: "", result: "", at: "", ...over });
const state = (over = {}) => ({ server: false, commands: [], ocr: null, hooks: [], hooksPath: "/home/me/.orch/hooks.yaml", ignored: "", warnings: [], ...over });
const folders = [{ root: "/work/app", name: "app" }, { root: "/work/b", name: "b" }];
const show = (root = "/work/app") => render(createElement(PersonalSettings, { folders, root }));
const approvers = () => screen.getAllByRole("button", { name: "Approve" }) as HTMLButtonElement[];
// The buttons take no press right after what they are about appeared.
const ready = () => vi.waitFor(() => expect(approvers().every((b) => !b.disabled)).toBe(true), { timeout: 3000 });

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  setLanguage("en");
});

describe("each state", () => {
  it("is loading, then says there are no hooks and where to add them", async () => {
    let answer!: (v: unknown) => void;
    api.Read.mockReturnValueOnce(new Promise((r) => (answer = r)));
    show();
    expect(screen.getByText("Reading your settings…")).toBeTruthy();
    await act(async () => answer(state()));
    expect(screen.getByText("No hooks. Add them in /home/me/.orch/hooks.yaml.")).toBeTruthy();
    expect(screen.getByText(/does not stop a hostile agent/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  });

  it("says why a hooks file is ignored, and what else was left out", async () => {
    api.Read.mockResolvedValue(state({ ignored: "hooks.yaml is writable by group or others (chmod go-w)", warnings: ["hook 2 is skipped: it names no event"] }));
    show();
    expect(await screen.findByText("The hooks file is ignored: hooks.yaml is writable by group or others (chmod go-w)")).toBeTruthy();
    expect(screen.getByText("hook 2 is skipped: it names no event")).toBeTruthy();
    expect(screen.queryByText(/No hooks\./)).toBeNull();
  });

  it("shows each hook whole, as text, never run or with its last result", async () => {
    const long = `"${"x".repeat(3000)}<img src=x>"`;
    api.Read.mockResolvedValue(state({ hooks: [hook("a", { command: ['"/bin/say"', long] }), hook("b", { approved: true, result: "exit 2", at: "2026-12-26T10:00:00Z" })] }));
    const view = show();
    expect(await screen.findByText(long)).toBeTruthy();
    expect(view.container.querySelector("img")).toBeNull();
    expect(view.container.innerHTML).not.toMatch(/truncate|line-clamp|max-h-/);
    expect(screen.getByText("Never run")).toBeTruthy();
    expect(screen.getByText(/^Last run: exit 2, /)).toBeTruthy();
    expect(screen.getByText("Waiting for your approval")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Approved" }).hasAttribute("disabled")).toBe(true);
  });

  it("shows an error with a retry", async () => {
    api.Read.mockRejectedValueOnce(new Error("boom")).mockResolvedValue(state());
    show();
    expect((await screen.findByRole("alert")).textContent).toBe("Could not read your settings: boom");
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText(/No hooks\./)).toBeTruthy();
  });

  it("gives a server's commands to copy, and nothing to approve", async () => {
    const command = "orch approve ocr --project-root '/srv/app'";
    api.Read.mockResolvedValue(state({ server: true, commands: [command] }));
    show();
    expect(await screen.findByText(`This project is on a server. Run there: ${command}`)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Copy command" }));
    expect(copied).toHaveBeenCalledWith(command);
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  });

  it.each([
    ["es", "Open Code Review va a enviar el código de este proyecto a OpenRouter (modelo acme/one).", "Aprobar"],
    ["pt", "O Open Code Review vai enviar o código deste projeto para OpenRouter (modelo acme/one).", "Aprovar"],
  ] as const)("asks in %s", async (lang, sentence, button) => {
    setLanguage(lang);
    api.Read.mockResolvedValue(state({ ocr: ocr() }));
    show();
    expect(await screen.findByText(sentence)).toBeTruthy();
    expect(screen.getByRole("button", { name: button })).toBeTruthy();
  });

  it("names another provider as one of the OCR settings, and shows a problem with no button", async () => {
    api.Read.mockResolvedValueOnce(state({ ocr: ocr({ provider: "acme" }) }));
    show();
    expect(await screen.findByText("Open Code Review will send this project's code to the provider acme of orch's own OCR settings (model acme/one).")).toBeTruthy();
    api.Read.mockResolvedValue(state({ ocr: ocr({ model: "", problem: "this project names no model" }) }));
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(await screen.findByText("this project names no model")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  });
});

describe("approving", () => {
  it("approves nothing on opening, and sends exactly what is on screen", async () => {
    api.Read.mockResolvedValue(state({ ocr: ocr() }));
    api.ApproveOCR.mockResolvedValue({ changed: false, state: state({ ocr: ocr({ approved: true }) }) });
    show();
    await screen.findByText(/acme\/one/);
    expect(approvers()[0].disabled).toBe(true);
    await ready();
    expect(api.ApproveOCR).not.toHaveBeenCalled();
    fireEvent.click(approvers()[0], { detail: 1 });
    expect(api.ApproveOCR).toHaveBeenCalledExactlyOnceWith("/work/app", ocr());
    expect(await screen.findByRole("button", { name: "Approved" })).toBeTruthy();
  });

  it("takes neither the second click of a double click nor a held key", async () => {
    api.Read.mockResolvedValue(state({ hooks: [hook("a")] }));
    show();
    await screen.findByText('"a"');
    await ready();
    fireEvent.click(approvers()[0], { detail: 2 });
    expect(fireEvent.keyDown(approvers()[0], { key: "Enter", repeat: true })).toBe(false);
    expect(fireEvent.keyDown(approvers()[0], { key: "Enter" })).toBe(true);
    expect(api.ApproveHook).not.toHaveBeenCalled();
  });

  it("holds the other rows after one is approved", async () => {
    api.Read.mockResolvedValue(state({ hooks: [hook("a"), hook("b")] }));
    api.ApproveHook.mockResolvedValue({ changed: false, state: state({ hooks: [hook("a", { approved: true }), hook("b")] }) });
    show();
    await screen.findByText('"b"');
    await ready();
    fireEvent.click(approvers()[0]);
    await screen.findByRole("button", { name: "Approved" });
    expect(approvers()[0].disabled).toBe(true);
    fireEvent.click(approvers()[0]);
    expect(api.ApproveHook).toHaveBeenCalledExactlyOnceWith("/work/app", "a");
  });

  it("says that it changed and shows the new one", async () => {
    api.Read.mockResolvedValue(state({ hooks: [hook("a")] }));
    api.ApproveHook.mockResolvedValue({ changed: true, state: state({ hooks: [hook("new")] }) });
    show();
    await screen.findByText('"a"');
    await ready();
    fireEvent.click(approvers()[0]);
    expect(await screen.findByText('"new"')).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toBe("This changed since it was shown, so nothing was approved. This is what is there now.");
    expect(screen.queryByText('"a"')).toBeNull();
  });

  it("says why an approval failed", async () => {
    api.Read.mockResolvedValue(state({ hooks: [hook("a")] }));
    api.ApproveHook.mockRejectedValue(new Error("approvals.json is open to group or others"));
    show();
    await screen.findByText('"a"');
    await ready();
    fireEvent.click(approvers()[0]);
    expect((await screen.findByRole("alert")).textContent).toBe("Not approved: approvals.json is open to group or others");
  });

  it("never shows one project's answer under another", async () => {
    let late!: (v: unknown) => void;
    api.Read.mockImplementation((root: string) => (root === "/work/app" ? new Promise((r) => (late = r)) : Promise.resolve(state({ hooks: [hook("of-b")] }))));
    show();
    fireEvent.change(screen.getByRole("combobox", { name: "Project" }), { target: { value: "/work/b" } });
    await screen.findByText('"of-b"');
    await act(async () => late(state({ hooks: [hook("of-app")] })));
    expect(screen.queryByText('"of-app"')).toBeNull();
  });
});
