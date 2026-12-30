import { describe, expect, it } from "vitest";
import { compile } from "tailwindcss";
// Vitest hands a .css import back empty, ?raw included, and this project has
// no Node types: read the two files directly.
// @ts-ignore
import { readFileSync } from "node:fs";

// Tailwind drops a class it cannot resolve without a word: a popup written with
// bg-popover, a colour this theme never defined, had no background at all.
// Every colour class in the sources must produce CSS from index.css's @theme
// blocks plus Tailwind's own palette.

const sources = import.meta.glob<string>("./**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true });

const appCss: string = readFileSync("src/index.css", "utf8");
const tailwindTheme: string = readFileSync("node_modules/tailwindcss/theme.css", "utf8");

// SVG attribute names written as strings (shell/rowIcons.ts), not classes.
const NOT_CLASSES = new Set(["stroke-width", "stroke-linecap", "stroke-linejoin"]);

const theme = appCss.match(/@theme[^{]*\{[^}]*\}/g)?.join("\n") ?? "";

const UTILITY = /(?<=[\s"'`:!])(?:bg|text|border(?:-[trblxyse])?|ring(?:-offset)?|outline|fill|stroke|from|via|to|divide|placeholder|accent|caret|decoration|shadow)-[a-zA-Z0-9_./%#()\[\]-]*[a-zA-Z0-9\])%]/g;

const code = (src: string) => src.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|\s)\/\/.*$/gm, "$1");

const files = Object.entries(sources).filter(([f]) => !/\.test\.tsx?$/.test(f));

describe("theme colours", () => {
  it("has a theme to read", () => {
    expect(theme).toContain("--color-bg");
    expect(files.length).toBeGreaterThan(100);
  });

  it("every colour class names a colour Tailwind can resolve", async () => {
    const tw = await compile(`${tailwindTheme}\n${theme}\n@tailwind utilities;`);
    const known = new Map<string, boolean>();
    let out = tw.build([]);
    const resolves = (cls: string) => {
      let ok = known.get(cls);
      if (ok === undefined) {
        const next = tw.build([cls]);
        ok = next !== out;
        out = next;
        known.set(cls, ok);
      }
      return ok;
    };
    const unknown: string[] = [];
    for (const [file, src] of files) {
      for (const cls of new Set(code(src).match(UTILITY))) if (!NOT_CLASSES.has(cls) && !resolves(cls)) unknown.push(`${file}: ${cls}`);
    }
    expect(unknown).toEqual([]);
  });

  it("every var(--color-*) is defined", () => {
    const defined = new Set([...`${tailwindTheme}\n${appCss}`.matchAll(/(--color-[a-z0-9-]+)\s*:/g)].map((m) => m[1]));
    const missing = files.flatMap(([file, src]) => [...code(src).matchAll(/var\((--color-[a-z0-9-]+)\)/g)].filter((m) => !defined.has(m[1])).map((m) => `${file}: ${m[1]}`));
    expect(missing).toEqual([]);
  });

  // bg-muted is a surface; the colour for quiet text is text-muted-fg.
  it("never writes text in the muted surface colour", () => {
    const bad = files.filter(([, src]) => /(?<![\w-])text-muted(?![\w-])/.test(code(src))).map(([file]) => file);
    expect(bad).toEqual([]);
  });
});
