// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import "./i18n/personal";
import { PersonalSettings } from "./shell/SettingsPersonal";

// Using Open Code Review in a project: two keys of its config, saved after
// saying what it sends and that it costs. Saving approves nothing.

const api = vi.hoisted(() => ({ Read: vi.fn(), ApproveOCR: vi.fn(), ApproveHook: vi.fn(), OCRTool: vi.fn() }));
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Personal: api }));
vi.mock("@wailsio/runtime", () => ({ Browser: { OpenURL: vi.fn() }, Clipboard: { SetText: vi.fn() } }));

const state = (over = {}) => ({ server: false, commands: [], ocr: null, hooks: [], hooksPath: "/h/.orch/hooks.yaml", ignored: "", warnings: [], ...over });
const asked = { folder: "/work/app", origin: "", provider: "openrouter", model: "acme/one", approved: false, problem: "" };
const project = { project_id: "app", project_root: "/work/app" };
const fetched = vi.fn();
const reply = (ok: boolean, body: unknown) => ({ ok, status: ok ? 200 : 400, text: async () => JSON.stringify(body) });
const warning = "It will send this project's code to OpenRouter, and it costs money there.";

const show = async (over = {}, folder = {}) => {
  api.Read.mockResolvedValue(state(over));
  api.OCRTool.mockResolvedValue({ installed: false, version: "", minimum: "1.15.1", tooOld: false, problem: "", other: "", brew: true, keyCommand: "k", testCommand: "t" });
  fetched.mockResolvedValue(reply(true, {}));
  vi.stubGlobal("fetch", fetched);
  render(createElement(PersonalSettings, { folders: [{ root: "/work/app", name: "app", project: project as never, ...folder }], root: "/work/app" }));
  await screen.findByText("Optional. Without Open Code Review orch works the same and another AI reviews each task.");
  const setup = screen.queryByRole("button", { name: "Set up" });
  if (setup) fireEvent.click(setup);
};
const press = async (name: string) => fireEvent.click(await screen.findByRole("button", { name }), { detail: 1 });
const sent = () => fetched.mock.calls.map(([url, init]) => [url, init.method, JSON.parse(init.body)]);
const type = (value: string) => fireEvent.change(screen.getByRole("textbox", { name: "OpenRouter model" }), { target: { value } });

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

describe("Use Open Code Review in a project", () => {
  it("no model is preselected and Save is off without one", async () => {
    await show();
    await press("Use it in this project");
    expect((screen.getByRole("textbox", { name: "OpenRouter model" }) as HTMLInputElement).value).toBe("");
    const save = screen.getByRole("button", { name: "Save" }) as HTMLButtonElement;
    expect(save.disabled).toBe(true);
    type("   ");
    expect(save.disabled).toBe(true);
    expect(fetched).not.toHaveBeenCalled();
  });

  it("saving sets reviewer and model and approves nothing", async () => {
    await show();
    await press("Use it in this project");
    type(" acme/one ");
    api.Read.mockResolvedValue(state({ ocr: asked }));
    await press("Save");
    expect(await screen.findByRole("button", { name: "Approve" })).toBeTruthy();
    expect(sent()).toEqual([["/p/app/api/config", "PATCH", { set: { "verify.reviewer": "ocr", "verify.review_model": "acme/one" } }]]);
    expect(api.ApproveOCR).not.toHaveBeenCalled();
  });

  it("the warning is shown before saving", async () => {
    await show();
    expect(screen.queryByText(warning)).toBeNull();
    await press("Use it in this project");
    expect(screen.getByText(warning)).toBeTruthy();
    expect(fetched).not.toHaveBeenCalled();
  });

  it("stopping unsets both", async () => {
    await show({ ocr: asked });
    expect(screen.queryByRole("button", { name: "Use it in this project" })).toBeNull();
    api.Read.mockResolvedValue(state());
    await press("Stop using it");
    await waitFor(() => expect(screen.getByText("Not the reviewer of this project.")).toBeTruthy());
    expect(sent()).toEqual([["/p/app/api/config", "PATCH", { set: { "verify.reviewer": "", "verify.review_model": "" } }]]);
  });

  it("a server project has no button", async () => {
    await show({ server: true });
    expect(screen.queryByRole("button", { name: /Use it|Stop using/ })).toBeNull();
  });

  it("a folder with no orch project has no button", async () => {
    await show({}, { project: null });
    expect(screen.queryByRole("button", { name: /Use it|Stop using/ })).toBeNull();
  });

  it("a refused save says why", async () => {
    await show();
    await press("Use it in this project");
    type("acme/one");
    fetched.mockResolvedValue(reply(false, { detail: "verify.review_model: not an id" }));
    await press("Save");
    expect((await screen.findByRole("alert")).textContent).toBe("Not saved: verify.review_model: not an id");
    expect(api.Read).toHaveBeenCalledTimes(1);
  });
});
