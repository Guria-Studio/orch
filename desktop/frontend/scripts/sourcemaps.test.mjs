import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterAll, describe, expect, it } from "vitest";
import { move, sourceAt } from "./sourcemaps.mjs";

const dir = mkdtempSync(join(tmpdir(), "sourcemaps-"));
afterAll(() => rmSync(dir, { recursive: true, force: true }));

// Line 2 of the bundle: column 1 is line 6 of the source, column 11 its line 7.
const map = { version: 3, sources: ["../../../src/shell/Pane.tsx"], mappings: ";AAKA,UACA" };

describe("the window's sourcemaps", () => {
  it("leave the build and still say where a position is", () => {
    const dist = join(dir, "dist");
    const kept = join(dir, "kept");
    mkdirSync(join(dist, "assets"), { recursive: true });
    writeFileSync(join(dist, "assets/index-a1.js"), "x");
    writeFileSync(join(dist, "assets/index-a1.js.map"), JSON.stringify(map));
    expect(move(dist, kept)).toBe(1);
    expect(existsSync(join(dist, "assets/index-a1.js.map"))).toBe(false);
    expect(existsSync(join(dist, "assets/index-a1.js"))).toBe(true);
    expect(sourceAt(kept, "assets/index-a1.js:2:1")).toBe("src/shell/Pane.tsx:6:1");
    expect(sourceAt(kept, "assets/index-a1.js:2:11")).toBe("src/shell/Pane.tsx:7:1");
    expect(sourceAt(kept, "assets/index-a1.js:2:500")).toBe("src/shell/Pane.tsx:7:1");
    expect(() => sourceAt(kept, "assets/index-a1.js:1:1")).toThrow(/no source/);
    expect(() => sourceAt(kept, "assets/other.js:1:1")).toThrow();
    expect(() => sourceAt(kept, "nonsense")).toThrow(/assets/);
  });

  it("are not forgotten: a build with none fails", () => {
    const empty = join(dir, "empty");
    mkdirSync(empty);
    expect(() => move(empty, join(dir, "none"))).toThrow(/no sourcemaps/);
  });
});
