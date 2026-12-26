import { describe, expect, it } from "vitest";
import { routeText, type Route } from "./routeList";

const route = (more: Partial<Route> = {}): Route => ({ key: "pi/qwen", backend: "pi", cli_model: "qwen3", ...more });

describe("routeText", () => {
  it.each([
    ["a small route with every skill off", route({ task_size: "small", skills_off: "all" }), "Small", ""],
    ["a normal route", route(), "Normal", ""],
    ["no skill turned off", route({ backend: "gemini", task_size: "small", skills_off: "none" }), "Small", "gemini cannot turn skills off: they stay on."],
    ["some skills turned off", route({ backend: "muse", task_size: "small", skills_off: "partial" }), "Small", "muse turns off only the skills it takes from other CLIs."],
    ["no task_size", route({ skills_off: "none" }), "Normal", ""],
  ])("%s", (_, row, size, skills) => {
    expect(routeText(row)).toEqual({ size, skills });
  });
});
