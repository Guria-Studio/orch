import { describe, expect, it } from "vitest";

// Wails v3 binds a method under reflect's PkgPath + "." + type + "." + method.
// The desktop services live in package main, so the bound name is
// "main.Terminals.Attach", never "github.com/Guria-Studio/orch/desktop.Terminals.Attach":
// a Call.ByName with the module path fails at run time with "unknown bound
// method name". The generated bindings (../bindings, Call.ByID) are the way in.
// Sources are read with Vite's glob (no Node types in this project).

const sources = import.meta.glob<string>("./**/*.{ts,tsx}", { query: "?raw", import: "default", eager: true });

/** A string literal that starts with a module path, e.g. "github.com/x/y.T.M". */
const MODULE_PATH = /["'`][a-z0-9-]+(?:\.[a-z0-9-]+)+\/[\w./-]*/i;

/** Whether src calls Call.ByName with a module-path name, inline or through a constant. */
export function byNameWithModulePath(src: string): boolean {
  const code = src.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  return /\bCall\.ByName\s*\(/.test(code) && MODULE_PATH.test(code);
}

describe("bound method names", () => {
  it("flags a by-name call with the module path, inline or through a constant", () => {
    expect(byNameWithModulePath(`Call.ByName("github.com/Guria-Studio/orch/desktop.Terminals.Attach", id)`)).toBe(true);
    expect(
      byNameWithModulePath(`const NAME = "github.com/Guria-Studio/orch/desktop.Terminals.";\nCall.ByName(NAME + "Detach", id);`),
    ).toBe(true);
    expect(byNameWithModulePath(`import { Terminals } from "../bindings/github.com/Guria-Studio/orch/desktop";`)).toBe(false);
  });

  it("no source calls a bound method by its module-path name", () => {
    const offenders = Object.entries(sources)
      .filter(([path]) => !/\.test\.tsx?$/.test(path))
      .filter(([, src]) => byNameWithModulePath(src))
      .map(([path]) => path);
    expect(offenders).toEqual([]);
  });
});
