import type { RecipeModels, RecipeOptions } from "../bindings/github.com/Guria-Studio/orch/internal/workspace/models";
import { causeOf, errorText } from "./coded";

// The recipes of `orch init --recipe` (internal/recipe), as the Initialize
// dialog offers them. Pure. orch never asks for a key.

export const RECIPES = ["simple", "economic", "own"] as const;
export type Recipe = (typeof RECIPES)[number];
/** What the person picked or typed; "" is nothing yet. */
export type Choice = { exec: string; review: string; provider: string };

/** The recipe would have its own model review its work. */
export function sameModel(recipe: Recipe, c: Choice): boolean {
  const provider = recipe === "own" ? c.provider.trim() : "openrouter";
  const review = c.review.trim();
  return recipe !== "simple" && review !== "" && (c.exec === review || c.exec === `${provider}/${review}`);
}

/** What InitOrchWithRecipe gets, or null while the recipe lacks a choice or is refused. */
export function optionsFor(recipe: Recipe, c: Choice): RecipeOptions | null {
  const none = { recipe, exec: "", review: "", ocrProvider: "", workBranch: "" };
  if (recipe === "simple") return none;
  const review = c.review.trim();
  const provider = c.provider.trim();
  if (!c.exec || !review || (recipe === "own" && !provider) || sameModel(recipe, c)) return null;
  return { ...none, exec: c.exec, review, ocrProvider: recipe === "own" ? provider : "" };
}

export type ListState = { kind: "loading" } | { kind: "ok"; list: RecipeModels } | { kind: "unsupported"; error: string } | { kind: "failed"; error: string };

export function stateOf(read: { list: RecipeModels } | { error: unknown } | null): ListState {
  if (!read) return { kind: "loading" };
  if ("list" in read) return { kind: "ok", list: read.list };
  return { kind: causeOf(read.error)?.code === "init.recipe_unsupported" ? "unsupported" : "failed", error: errorText(read.error) };
}

/** The models the small tasks of a recipe can run on. */
export function models(recipe: Recipe, list: RecipeModels): string[] {
  if (recipe === "own") return (list.pi ?? []).map((m) => m.id);
  return (list.opencode ?? []).filter((m) => m.startsWith("openrouter/"));
}

// The CLIs `orch ci review` runs (internal/ci.ReviewBackends): under Simple a
// task is reviewed by another of them.
const REVIEWERS = new Set(["claude", "gemini", "codex", "opencode"]);

export const reviewable = (agents: readonly string[]) => new Set(agents.filter((a) => REVIEWERS.has(a))).size > 1;
