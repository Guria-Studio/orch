// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Workspace } from "../api";
import { setLanguage } from "../i18n";
import { InitOrchDialog } from "./InitOrch";

// Choosing a recipe when a folder is set up.

const api = vi.hoisted(() => ({ InitOrch: vi.fn(), InitOrchWithRecipe: vi.fn(), RecipeModels: vi.fn() }));
const chat = vi.hoisted(() => ({ ConnectedAgents: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: api, ChatService: chat }));

const list = { opencode: ["openrouter/qwen/coder", "openrouter/z-ai/glm", "anthropic/x"], pi: [{ id: "lab/coder", context: "64K" }], errors: [] as string[] };
const workspace = { root: "/code/app", name: "app", project: null } as Workspace;

const show = async (agents = ["claude", "codex"], models: unknown = list) => {
  chat.ConnectedAgents.mockResolvedValue(agents.map((id) => ({ id, name: id })));
  if (models instanceof Error) api.RecipeModels.mockRejectedValue(models);
  else api.RecipeModels.mockResolvedValue(models);
  api.InitOrch.mockResolvedValue("");
  api.InitOrchWithRecipe.mockResolvedValue("");
  const view = render(createElement(InitOrchDialog, { workspace, onClose: () => {}, onDone: () => {} }));
  await act(async () => {});
  return view;
};
const radio = (name: RegExp) => screen.getByRole("radio", { name }) as HTMLInputElement;
const select = (name: string) => screen.getByRole("listbox", { name }) as HTMLSelectElement;
const init = () => screen.getByRole("button", { name: "Initialize orch" }) as HTMLButtonElement;
const press = () => act(async () => void fireEvent.click(init()));
const approve = "Approve OCR. Until then another AI reviews and spends its quota";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  setLanguage("en");
});

describe("Initialize with a recipe", () => {
  it("has Simple selected, says who will review, and initializes as before", async () => {
    await show();
    expect(radio(/^Simple/).checked).toBe(true);
    expect(screen.getByText("Each task is reviewed by another installed CLI, at its default model")).toBeTruthy();
    expect(screen.queryByText(approve)).toBeNull();
    await press();
    expect(api.InitOrch).toHaveBeenCalledWith("/code/app");
    expect(api.InitOrchWithRecipe).not.toHaveBeenCalled();
  });

  it("says nobody reviews with one AI CLI", async () => {
    await show(["claude"]);
    expect(screen.getByText("With one AI CLI installed, nobody reviews the tasks")).toBeTruthy();
  });

  it("Economic: picks from OpenRouter's list, says the cap and the key limit, then to approve OCR", async () => {
    await show();
    fireEvent.click(radio(/^Economic/));
    expect(screen.getByText(/20 million tokens a day/).textContent).toContain("credit limit");
    expect(init().disabled).toBe(true);
    expect([...select("Model for the small tasks").options].map((o) => o.value)).toEqual(["openrouter/qwen/coder", "openrouter/z-ai/glm"]);
    fireEvent.change(screen.getByRole("searchbox", { name: "Search: Model for the small tasks" }), { target: { value: "qwen" } });
    expect([...select("Model for the small tasks").options].map((o) => o.value)).toEqual(["openrouter/qwen/coder"]);
    fireEvent.change(select("Model for the small tasks"), { target: { value: "openrouter/qwen/coder" } });
    fireEvent.change(screen.getByRole("combobox", { name: "Model that reviews" }), { target: { value: "qwen/coder" } });
    expect(screen.getByText("A model cannot review its own work. Pick another.")).toBeTruthy();
    expect(init().disabled).toBe(true);
    fireEvent.change(screen.getByRole("combobox", { name: "Model that reviews" }), { target: { value: "z-ai/glm" } });
    expect(screen.queryByText(approve)).toBeNull();
    await press();
    expect(api.InitOrchWithRecipe).toHaveBeenCalledWith("/code/app", { recipe: "economic", exec: "openrouter/qwen/coder", review: "z-ai/glm", ocrProvider: "", workBranch: "" });
    expect(screen.getByText(approve)).toBeTruthy();
  });

  it("Own: pi's list, a typed reviewer and provider", async () => {
    await show();
    fireEvent.click(radio(/^Own/));
    fireEvent.change(select("Model for the small tasks"), { target: { value: "lab/coder" } });
    fireEvent.change(screen.getByRole("textbox", { name: "Model that reviews" }), { target: { value: "big" } });
    expect(init().disabled).toBe(true);
    fireEvent.change(screen.getByRole("textbox", { name: "Provider name in OCR's settings" }), { target: { value: "lab" } });
    await press();
    expect(api.InitOrchWithRecipe).toHaveBeenCalledWith("/code/app", { recipe: "own", exec: "lab/coder", review: "big", ocrProvider: "lab", workBranch: "" });
    expect(screen.getByText(approve)).toBeTruthy();
  });

  it("says to log in when a list is empty, and asks again", async () => {
    await show(["claude"], { errors: ["opencode: not logged in"] });
    fireEvent.click(radio(/^Economic/));
    expect(screen.getByText("No models listed. Log in to the CLI and retry")).toBeTruthy();
    expect(screen.getByText("opencode: not logged in")).toBeTruthy();
    expect(screen.getByText("opencode auth login")).toBeTruthy();
    api.RecipeModels.mockResolvedValue(list);
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Retry" })));
    expect(select("Model for the small tasks")).toBeTruthy();
  });

  it("says why the list failed, and still sets up Simple", async () => {
    await show(["claude"], new Error("boom"));
    fireEvent.click(radio(/^Economic/));
    expect(screen.getByText("Could not list the models: boom")).toBeTruthy();
    fireEvent.click(radio(/^Simple/));
    expect(init().disabled).toBe(false);
  });

  it("shows only today's dialog for an old orch, and says why", async () => {
    const old = Object.assign(new Error("too old"), { cause: { code: "init.recipe_unsupported", params: {} } });
    await show(["claude"], old);
    expect(screen.queryByRole("radio")).toBeNull();
    expect(screen.getByText(/too old for recipes/)).toBeTruthy();
    await press();
    expect(api.InitOrch).toHaveBeenCalledWith("/code/app");
  });

  it.each([
    ["es", /^Económica/, /límite de crédito/],
    ["pt", /^Econômica/, /limite de crédito/],
  ] as const)("speaks %s", async (lang, name, limit) => {
    setLanguage(lang);
    await show();
    fireEvent.click(radio(name));
    expect(screen.getByText(limit)).toBeTruthy();
  });
});
