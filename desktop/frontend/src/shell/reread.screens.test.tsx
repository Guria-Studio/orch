// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  skills: { List: vi.fn(), OrchSkills: vi.fn() },
  personal: { Read: vi.fn(), OCRTool: vi.fn() },
  projects: { About: vi.fn(), CLIUsage: vi.fn(), UsageSpend: vi.fn(), SetPrefs: vi.fn() },
  chat: { InstalledAgents: vi.fn() },
  browser: { State: vi.fn(), Listening: vi.fn() },
  tunnels: { List: vi.fn() },
  git: { TaskDiff: vi.fn(), TaskDiffFile: vi.fn() },
  toasts: vi.fn(),
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Skills: h.skills,
  Personal: h.personal,
  Projects: h.projects,
  ChatService: h.chat,
  Browser: h.browser,
  Tunnels: h.tunnels,
  Git: h.git,
  Servers: {},
  Findings: {},
  Telemetry: { Setting: () => Promise.resolve(null) },
  Updates: { State: () => Promise.resolve(null) },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() }, Clipboard: {} }));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn() }));
vi.mock("./SettingsUpdates", () => ({ UpdatesGroup: () => null }));
vi.mock("./SettingsTelemetry", () => ({ TelemetryGroup: () => null }));
vi.mock("./TaskDiffEditor", () => ({
  default: ({ path, sides }: { path: string; sides: { Head: { text: string } } }) => <div>{`editor ${path}: ${sides.Head.text}`}</div>,
}));

import { setLanguage } from "../i18n";
import "../i18n/personal";
import { toasts } from "../toasts";
import { BrowserStart } from "./BrowserStart";
import { SettingsPage } from "./Settings";
import { SkillsView } from "./Skills";
import { TaskDiffTab } from "./TaskDiffTab";

const settle = () => act(async () => new Promise((r) => setTimeout(r, 0)));
// The window comes back to the front, long enough after the last time.
const comeBack = async () => {
  vi.setSystemTime(Date.now() + 120_000);
  await act(async () => void window.dispatchEvent(new Event("focus")));
  await settle();
};

beforeEach(() => vi.useFakeTimers({ toFake: ["Date"] }));
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.resetAllMocks();
  vi.restoreAllMocks();
  setLanguage("en");
});

const skill = (name: string) => ({ name, source: "claude", description: "", targets: [] });
const prefs = { defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] };
const page = (section: "general" | "about" | "usage" | "personal", folders: { root: string; name: string }[] = []) => (
  <SettingsPage section={section} onSection={() => {}} prefs={prefs} onSaved={() => {}} onChanged={() => {}} workspaces={[]} folders={folders} servers={{ servers: [], onServer: () => {}, onTerminal: () => {} }} />
);
const about = (version: string) => ({ version, onPath: `/bin/orch-${version}`, orch: "", orchSource: "", orchVersion: "", orchMismatch: false, settings: "/x", keepAwake: false });

describe("screens read again when the window comes back", () => {
  it("Skills, keeping what is typed", async () => {
    h.skills.List.mockResolvedValueOnce({ skills: [skill("demo")], warnings: [{ source: "codex", message: "no" }] }).mockResolvedValue({ skills: [skill("demo"), skill("example")], warnings: [{ source: "codex", message: "no" }] });
    const toast = vi.spyOn(toasts, "push");
    render(<SkillsView />);
    await screen.findByText("demo");
    const path = screen.getByRole("textbox", { name: /folder|path/i });
    fireEvent.change(path, { target: { value: "/demo/skill" } });
    await comeBack();
    expect(screen.getByText("example")).toBeTruthy();
    expect((path as HTMLInputElement).value).toBe("/demo/skill");
    expect(toast).toHaveBeenCalledTimes(1); // the same warning is not said again
  });

  it("Skills keeps the list, silently, when that read fails", async () => {
    h.skills.List.mockResolvedValueOnce({ skills: [skill("demo")] }).mockRejectedValue(new Error("boom"));
    const toast = vi.spyOn(toasts, "push");
    render(<SkillsView />);
    await screen.findByText("demo");
    await comeBack();
    expect(h.skills.List).toHaveBeenCalledTimes(2);
    expect(screen.getByText("demo")).toBeTruthy();
    expect(toast).not.toHaveBeenCalled();
  });

  it("General: the orch CLI and the agents' skills", async () => {
    h.projects.About.mockResolvedValueOnce(about("v1")).mockResolvedValue(about("v2"));
    h.chat.InstalledAgents.mockResolvedValue([{ cli: "claude", name: "Demo agent" }]);
    h.skills.OrchSkills.mockResolvedValueOnce([{ target: "claude", state: "missing", dir: "/x" }]).mockResolvedValue([{ target: "claude", state: "installed", dir: "/x" }]);
    render(page("general"));
    await screen.findByText("/bin/orch-v1");
    await comeBack();
    expect(screen.getByText("/bin/orch-v2")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Install/ })).toBeNull();
  });

  it("About", async () => {
    h.projects.About.mockResolvedValueOnce(about("v1")).mockResolvedValue(about("v2"));
    render(page("about"));
    await screen.findByText("v1");
    await comeBack();
    expect(screen.getByText("v2")).toBeTruthy();
  });

  it("Usage, keeping a budget half typed", async () => {
    const cli = { id: "demo", name: "Demo CLI", detected: true, via: "PATH", off: false };
    h.projects.CLIUsage.mockResolvedValueOnce([cli]).mockResolvedValue([cli, { ...cli, id: "example", name: "Example CLI" }]);
    h.projects.UsageSpend.mockResolvedValueOnce([{ cli: "demo" }]).mockResolvedValueOnce([{ cli: "demo", budget: { weekly: 9, currency: "USD" } }]).mockRejectedValue(new Error("boom"));
    render(page("usage"));
    const budget = (await screen.findByRole("textbox")) as HTMLInputElement;
    fireEvent.change(budget, { target: { value: "12" } });
    await comeBack();
    expect(screen.getByText("Example CLI")).toBeTruthy();
    expect(budget.value).toBe("12");
    await comeBack(); // a read that fails takes nothing away
    expect(screen.getByRole("textbox")).toBe(budget);
    expect(budget.value).toBe("12");
  });

  it("Review and hooks, and the OCR check, keeping the model being typed", async () => {
    const state = (path: string) => ({ server: false, hooks: [], warnings: [], ignored: "", hooksPath: path, commands: [], ocr: null });
    const tool = (version: string) => ({ installed: true, version, minimum: "1", tooOld: false, problem: "", other: "", brew: false, keyCommand: "", testCommand: "" });
    h.personal.Read.mockResolvedValueOnce(state("/demo/a")).mockResolvedValue(state("/demo/b"));
    h.personal.OCRTool.mockResolvedValueOnce(tool("1.0")).mockResolvedValue(tool("2.0"));
    render(
      <SettingsPage section="personal" onSection={() => {}} prefs={prefs} onSaved={() => {}} onChanged={() => {}} workspaces={[]} folders={[{ root: "/demo", name: "demo", project: { root: "/demo" } as never }]} root="/demo" servers={{ servers: [], onServer: () => {}, onTerminal: () => {} }} />,
    );
    await screen.findByText(/\/demo\/a/);
    fireEvent.click(screen.getByRole("button", { name: /set ?up/i }));
    await screen.findByText(/1\.0/);
    fireEvent.click(screen.getByRole("button", { name: /use/i }));
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "demo-model" } });
    await comeBack();
    expect(screen.getByText(/\/demo\/b/)).toBeTruthy();
    expect(screen.getByText(/2\.0/)).toBeTruthy();
    expect((screen.getByRole("textbox") as HTMLInputElement).value).toBe("demo-model");
  });

  it("the browser's start page", async () => {
    h.browser.State.mockResolvedValue({ recent: [], hidden: [] });
    h.tunnels.List.mockResolvedValue([]);
    const port = (n: number) => ({ port: n, url: `http://127.0.0.1:${n}`, process: "demo", matched: true });
    h.browser.Listening.mockResolvedValueOnce([port(3000)]).mockResolvedValue([port(3000), port(4000)]);
    render(<BrowserStart root="/demo" onOpen={() => {}} />);
    await screen.findByText("localhost:3000");
    await comeBack();
    expect(screen.getByText("localhost:4000")).toBeTruthy();
  });

  it("the task diff, keeping the file that is open", async () => {
    const list = (files: object[]) => ({ source: { kind: "branch" }, baseRef: "main", mergeBase: "mb", head: "", files, truncated: false });
    const side = (text: string) => ({ Base: { text: "" }, Head: { text } });
    h.git.TaskDiff.mockResolvedValueOnce(list([{ status: "M", path: "a.txt" }])).mockResolvedValue(list([{ status: "A", path: "0.txt" }, { status: "M", path: "a.txt" }]));
    h.git.TaskDiffFile.mockResolvedValueOnce(side("one")).mockResolvedValue(side("two"));
    render(<TaskDiffTab root="/demo" task="T1" />);
    fireEvent.click(await screen.findByText("a.txt"));
    await screen.findByText("editor a.txt: one");
    await comeBack();
    expect(screen.getByText("0.txt")).toBeTruthy();
    expect(screen.getByText("editor a.txt: two")).toBeTruthy();
    expect(screen.getByRole("option", { selected: true }).textContent).toContain("a.txt");
  });

  it("the task diff leaves alone a file chosen while it reads", async () => {
    const list = { source: { kind: "branch" }, baseRef: "main", mergeBase: "mb", head: "", files: [{ status: "M", path: "a.txt" }, { status: "M", path: "b.txt" }], truncated: false };
    const side = (text: string) => ({ Base: { text: "" }, Head: { text } });
    let answer!: (l: unknown) => void;
    h.git.TaskDiff.mockResolvedValueOnce(list).mockReturnValueOnce(new Promise((r) => (answer = r)));
    h.git.TaskDiffFile.mockImplementation((_r: string, _t: string, e: { path: string }) => Promise.resolve(side(e.path)));
    render(<TaskDiffTab root="/demo" task="T1" />);
    fireEvent.click(await screen.findByText("a.txt"));
    await screen.findByText("editor a.txt: a.txt");
    await comeBack();
    fireEvent.click(screen.getByText("b.txt"));
    await screen.findByText("editor b.txt: b.txt");
    await act(async () => answer(list));
    await settle();
    expect(screen.getByText("editor b.txt: b.txt")).toBeTruthy();
  });
});
