// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import "./i18n/personal";
import { setLanguage } from "./i18n";
import { PersonalSettings } from "./shell/SettingsPersonal";

// Open Code Review in Settings: optional, its state in plain words, and every
// command run by the person, in a terminal tab.

const api = vi.hoisted(() => ({ Read: vi.fn(), ApproveOCR: vi.fn(), ApproveHook: vi.fn(), OCRTool: vi.fn() }));
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Personal: api }));
const opened = vi.hoisted(() => vi.fn());
vi.mock("@wailsio/runtime", () => ({ Browser: { OpenURL: opened }, Clipboard: { SetText: vi.fn() } }));

const state = (over = {}) => ({ server: false, commands: [], ocr: null, hooks: [], hooksPath: "/h/.orch/hooks.yaml", ignored: "", warnings: [], ...over });
// What Go answers: the folder written out and quoted.
const KEY = "mkdir -p -m 700 '/h/.orch/ocr' && OCR_HOME='/h/.orch/ocr' ocr config provider";
const TEST = "OCR_HOME='/h/.orch/ocr' ocr llm test";
const tool = (over = {}) => ({ installed: true, version: "1.15.1", minimum: "1.15.1", tooOld: false, problem: "", other: "", brew: true, keyCommand: KEY, testCommand: TEST, ...over });
const run = vi.fn();
const show = (over = {}, found = tool()) => {
  api.Read.mockResolvedValue(state(over));
  api.OCRTool.mockResolvedValue(found);
  return render(createElement(PersonalSettings, { folders: [{ root: "/work/app", name: "app" }], root: "/work/app", onTerminal: run }));
};
const press = async (name: string) => fireEvent.click(await screen.findByRole("button", { name }), { detail: 1 });

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  setLanguage("en");
});

describe("Open Code Review in Settings", () => {
  it("says it is optional, and asks the machine nothing until Set up", async () => {
    show();
    expect(await screen.findByText("Optional. Without Open Code Review orch works the same and another AI reviews each task.")).toBeTruthy();
    expect(screen.getByText("Not the reviewer of this project.")).toBeTruthy();
    expect(api.OCRTool).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: "Install" })).toBeNull();
    await press("Set up");
    expect(await screen.findByText("Installed (1.15.1).")).toBeTruthy();
    await press("Not now");
    expect(screen.queryByText("Installed (1.15.1).")).toBeNull();
    expect(run).not.toHaveBeenCalled();
  });

  it("installs only on a click, with the command in sight", async () => {
    show({}, tool({ installed: false, version: "" }));
    await press("Set up");
    expect(await screen.findByText("Not installed.")).toBeTruthy();
    expect(screen.getByText("brew install open-code-review")).toBeTruthy();
    expect(run).not.toHaveBeenCalled();
    const install = screen.getByRole("button", { name: "Install" });
    fireEvent.click(install, { detail: 2 });
    expect(fireEvent.keyDown(install, { key: "Enter", repeat: true })).toBe(false);
    expect(run).not.toHaveBeenCalled();
    fireEvent.click(install, { detail: 1 });
    expect(run).toHaveBeenCalledExactlyOnceWith("/work/app", "brew install open-code-review");
    expect(screen.queryByRole("button", { name: "Set up the key" })).toBeNull();
  });

  it("with no Homebrew shows the download page and offers no install", async () => {
    show({}, tool({ installed: false, version: "", brew: false }));
    await press("Set up");
    await press("Download page");
    expect(opened).toHaveBeenCalledWith("https://github.com/alibaba/open-code-review/releases");
    expect(screen.queryByRole("button", { name: "Install" })).toBeNull();
    expect(screen.queryByText(/brew install/)).toBeNull();
  });

  it("opens the key and the connection test in a terminal, and says what each does", async () => {
    show();
    await press("Set up");
    await press("Set up the key");
    expect(run).toHaveBeenLastCalledWith("/work/app", KEY);
    await press("Test the connection");
    expect(run).toHaveBeenLastCalledWith("/work/app", TEST);
    // What runs is what is shown.
    expect(screen.getByText(KEY)).toBeTruthy();
    expect(screen.getByText(TEST)).toBeTruthy();
    expect(screen.getByText(/Any model of that list will do/).textContent).toContain("separate from this one");
    expect(screen.getByText(/orch never sees it/).textContent).toContain(".zshrc");
    expect(screen.getByText(/may cost a fraction of a cent/)).toBeTruthy();
  });

  it.each([
    [{ version: "1.9.0", tooOld: true }, "Version 1.9.0 is too old (1.15.1 or newer). Update it with: brew upgrade open-code-review"],
    [{ version: "1.9.0", tooOld: true, brew: false }, "Version 1.9.0 is too old (1.15.1 or newer)."],
    [{ version: "", problem: "`ocr version` printed no version number" }, "Could not check it: `ocr version` printed no version number"],
  ])("says plainly what is wrong (%o)", async (over, words) => {
    show({}, tool(over));
    await press("Set up");
    expect(await screen.findByText(words)).toBeTruthy();
  });

  it.each([
    ["en", "Set up", "Could not check it: another program called ocr is on the PATH (/usr/local/bin/ocr)"],
    ["es", "Configurar", "No se pudo comprobar: en el PATH hay otro programa llamado ocr (/usr/local/bin/ocr)"],
    ["pt", "Configurar", "Não foi possível verificar: há outro programa chamado ocr no PATH (/usr/local/bin/ocr)"],
  ] as const)("names another program called ocr, and runs none of it (%s)", async (lang, open, words) => {
    setLanguage(lang);
    show({}, tool({ version: "", other: "/usr/local/bin/ocr" }));
    await press(open);
    expect(await screen.findByText(words)).toBeTruthy();
    expect(screen.queryByText(/ocr config provider|ocr llm test|brew/)).toBeNull();
  });

  it("says a check that failed, and checks again when asked", async () => {
    show();
    api.OCRTool.mockRejectedValueOnce(new Error("boom"));
    await press("Set up");
    expect(await screen.findByText("Could not check it: boom")).toBeTruthy();
    await press("Check again");
    expect(await screen.findByText("Installed (1.15.1).")).toBeTruthy();
  });

  it("is open, with its approval, in a project that asked for it", async () => {
    show({ ocr: { folder: "/work/app", origin: "", provider: "openrouter", model: "acme/one", approved: false, problem: "" } });
    expect(await screen.findByText("The reviewer of this project.")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Approve" })).toBeTruthy();
    expect(await screen.findByText("Installed (1.15.1).")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Not now" })).toBeTruthy();
  });

  it("gives a server's commands to run there, with no buttons", async () => {
    show({ server: true, commands: ["orch approve ocr --project-root '/srv/app'"] });
    await press("Set up");
    for (const c of ["brew install open-code-review", 'mkdir -p -m 700 "$HOME/.orch/ocr" && OCR_HOME="$HOME/.orch/ocr" ocr config provider', 'OCR_HOME="$HOME/.orch/ocr" ocr llm test']) expect(screen.getByText(c)).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Install|key|connection/ })).toBeNull();
    expect(api.OCRTool).not.toHaveBeenCalled();
  });

  it.each([
    ["es", "Opcional. Sin Open Code Review orch funciona igual y otra IA revisa cada tarea.", "Configurar", "Ahora no"],
    ["pt", "Opcional. Sem o Open Code Review o orch funciona igual e outra IA revisa cada tarefa.", "Configurar", "Agora não"],
  ] as const)("speaks %s", async (lang, optional, open, later) => {
    setLanguage(lang);
    show();
    expect(await screen.findByText(optional)).toBeTruthy();
    await press(open);
    expect(screen.getByRole("button", { name: later })).toBeTruthy();
  });
});
