import { describe, expect, it } from "vitest";
import { models, optionsFor, reviewable, sameModel, stateOf } from "./recipes";

const choice = (over = {}) => ({ exec: "openrouter/qwen/coder", review: "z-ai/glm", provider: "", ...over });

describe("the options sent for each recipe", () => {
  it("Simple sends only its name", () => {
    expect(optionsFor("simple", choice())).toEqual({ recipe: "simple", exec: "", review: "", ocrProvider: "", workBranch: "" });
  });

  it("Economic sends the two models, and leaves the rest to the recipe", () => {
    expect(optionsFor("economic", choice())).toEqual({ recipe: "economic", exec: "openrouter/qwen/coder", review: "z-ai/glm", ocrProvider: "", workBranch: "" });
    expect(optionsFor("economic", choice({ review: "" }))).toBeNull();
    expect(optionsFor("economic", choice({ exec: "" }))).toBeNull();
  });

  it("Own sends the server's model and the provider's name, typed", () => {
    expect(optionsFor("own", choice({ exec: "lab/coder", review: " big ", provider: " lab " }))).toEqual({ recipe: "own", exec: "lab/coder", review: "big", ocrProvider: "lab", workBranch: "" });
    expect(optionsFor("own", choice({ exec: "lab/coder", provider: "" }))).toBeNull();
  });

  it("refuses the same model to run and to review", () => {
    for (const review of ["qwen/coder", "openrouter/qwen/coder"]) {
      expect(sameModel("economic", choice({ review }))).toBe(true);
      expect(optionsFor("economic", choice({ review }))).toBeNull();
    }
    expect(sameModel("own", choice({ exec: "lab/coder", review: "coder", provider: "lab" }))).toBe(true);
    expect(sameModel("economic", choice())).toBe(false);
    expect(sameModel("simple", choice({ review: "qwen/coder" }))).toBe(false);
  });
});

describe("the states of the CLIs' lists", () => {
  const list = { opencode: ["openrouter/a/b", "anthropic/c"], pi: [{ id: "lab/coder", context: "64K" }], errors: ["pi: slow"] };

  it("is loading, a list, a failure or an old orch", () => {
    expect(stateOf(null)).toEqual({ kind: "loading" });
    expect(stateOf({ list })).toEqual({ kind: "ok", list });
    expect(stateOf({ error: new Error("boom") })).toEqual({ kind: "failed", error: "boom" });
    const old = Object.assign(new Error("orch is too old"), { cause: { code: "init.recipe_unsupported", params: {} } });
    expect(stateOf({ error: old }).kind).toBe("unsupported");
  });

  it("offers OpenRouter's to Economic and pi's to Own", () => {
    expect(models("economic", list)).toEqual(["openrouter/a/b"]);
    expect(models("own", list)).toEqual(["lab/coder"]);
    expect(models("own", { errors: [] })).toEqual([]);
  });

  it("counts the CLIs that can review", () => {
    expect(reviewable(["claude"])).toBe(false);
    expect(reviewable(["claude", "pi"])).toBe(false);
    expect(reviewable(["claude", "codex"])).toBe(true);
  });
});
