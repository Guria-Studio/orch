import { describe, expect, it } from "vitest";
import { STATE } from "./stateColors";
// @ts-ignore: no Node types in this project
import { readFileSync } from "node:fs";

// WCAG's ratios for the pairs the app draws, computed from the theme's own
// values: 4.5 for text, 3 for large text and for marks that carry meaning.
// Disabled controls are exempt.

type RGB = [number, number, number];
const theme: string = `${readFileSync("node_modules/tailwindcss/theme.css", "utf8")}\n${readFileSync("src/index.css", "utf8")}`;

const srgb = (x: number) => Math.min(255, Math.max(0, 255 * (x <= 0.0031308 ? 12.92 * x : 1.055 * x ** (1 / 2.4) - 0.055)));

// "bg-yellow-500/50" or "yellow-500" or "white": the colour and its alpha.
function colour(name: string): [RGB, number] {
  const [c, a] = name.replace(/^(bg|text|border)-/, "").split("/");
  const alpha = a ? Number(a) / 100 : 1;
  if (c === "white") return [[255, 255, 255], alpha];
  const all = [...theme.matchAll(new RegExp(`--color-${c}:\\s*([^;]+);`, "g"))];
  const value = all.slice(-1)[0]?.[1].trim();
  if (!value) throw new Error(`no colour ${c}`);
  if (value.startsWith("#")) return [[1, 3, 5].map((i) => parseInt(value.slice(i, i + 2), 16)) as RGB, alpha];
  const [L, C, h] = value.match(/oklch\(([^)]+)\)/)![1].split(/\s+/).map((v) => (v === "none" ? 0 : v.endsWith("%") ? parseFloat(v) / 100 : parseFloat(v)));
  const [p, q] = [C * Math.cos((h * Math.PI) / 180), C * Math.sin((h * Math.PI) / 180)];
  const l = (L + 0.3963377774 * p + 0.2158037573 * q) ** 3;
  const m = (L - 0.1055613458 * p - 0.0638541728 * q) ** 3;
  const s = (L - 0.0894841775 * p - 1.291485548 * q) ** 3;
  return [[srgb(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s), srgb(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s), srgb(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s)], alpha];
}

const over = (name: string, under: RGB): RGB => {
  const [c, a] = colour(name);
  return c.map((v, i) => v * a + under[i] * (1 - a)) as RGB;
};
const luminance = (c: RGB) => c.map((v) => v / 255).map((x) => (x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4)).reduce((n, x, i) => n + x * [0.2126, 0.7152, 0.0722][i], 0);
export function ratio(fg: string, bg: string, page = "bg"): number {
  const back = over(bg, colour(page)[0]);
  const [a, b] = [luminance(over(fg, back)), luminance(back)].sort((x, y) => y - x);
  return (a + 0.05) / (b + 0.05);
}

const SURFACES = ["bg", "card", "sidebar", "muted"];

describe("contrast", () => {
  it.each([
    ["white", "accent"],
    ["white", "accent/90"],
    ["white", "amber-700"],
    ["white", "amber-800"],
    ["white", "red-600"],
    ["white", "red-700"],
  ])("%s on a %s button is readable", (fg, bg) => expect(ratio(fg, bg, "card")).toBeGreaterThanOrEqual(4.5));

  it.each(SURFACES)("quiet text, down to its faintest, is readable on %s", (bg) => {
    for (const fg of ["muted-fg", "muted-fg/70", "fg/60", "accent-soft"]) expect(ratio(fg, bg), fg).toBeGreaterThanOrEqual(4.5);
  });

  it("Allow and Reject of a chat are readable", () => {
    for (const fg of ["emerald-300", "red-300"]) expect(ratio(fg, "card"), fg).toBeGreaterThanOrEqual(4.5);
  });

  it.each(SURFACES)("the app's purple is a mark on %s", (bg) => expect(ratio("accent", bg)).toBeGreaterThanOrEqual(3));

  it.each(["bg", "card", "sidebar"])("every state's mark, border and text stand out on %s", (bg) => {
    for (const [state, c] of Object.entries(STATE)) {
      if ("text" in c) expect(ratio(c.text, bg), `${state} text`).toBeGreaterThanOrEqual(4.5);
      if (state === "todo" || state === "backlog") {
        expect(ratio(c.dot.split(" ").slice(-1)[0], bg), `${state} dot`).toBeGreaterThanOrEqual(3);
        continue;
      }
      expect(ratio(c.dot, bg), `${state} dot`).toBeGreaterThanOrEqual(3);
      expect(ratio(c.border, bg), `${state} border`).toBeGreaterThanOrEqual(3);
    }
  });

  // What no pair above covers must not be written.
  const sources = import.meta.glob<string>("./**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true });
  it.each([
    ["quiet text fainter than 70", /text-muted-fg\/[1-6]0(?!\d)/],
    ["text fainter than 60", /(?<![\w-])text-fg\/[1-5]0(?!\d)/],
    ["white on the light amber", /bg-amber-600(?![\d/])|hover:bg-red-500(?![\d/])/],
    ["a whole usage card dimmed past reading", /\|\| dim \? "opacity-60"/],
    ["the purple as text", /(?<![\w-])text-accent(?![\w-])(?!\/)/],
  ])("never writes %s", (_, bad) => {
    expect(Object.entries(sources).filter(([f, s]) => !/\.test\.|\/perms\/|PermissionsCard|AllowClaude/.test(f) && bad.test(s)).map(([f]) => f)).toEqual([]);
  });
});
