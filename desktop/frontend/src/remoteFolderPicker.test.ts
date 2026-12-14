import { describe, expect, it } from "vitest";
import { breadcrumbs, joinPath, parentPath, validateTypedPath } from "./remoteFolderPicker";

describe("remoteFolderPicker", () => {
  it("breadcrumbs of /home/me/src are three steps", () => {
    expect(breadcrumbs("/home/me/src")).toEqual([
      { name: "home", path: "/home" },
      { name: "me", path: "/home/me" },
      { name: "src", path: "/home/me/src" },
    ]);
  });

  it("joins a listed name onto its parent, and goes up", () => {
    expect(joinPath("/", "srv")).toBe("/srv");
    expect(joinPath("/home/me/", "src")).toBe("/home/me/src");
    expect(parentPath("/home/me/src")).toBe("/home/me");
    expect(parentPath("/home")).toBe("/");
  });

  it("refuses a relative or empty typed path before any call", () => {
    expect(validateTypedPath("src/app")).toEqual({ ok: false, reason: "relative" });
    expect(validateTypedPath("  ")).toEqual({ ok: false, reason: "empty" });
  });

  it("cleans an absolute typed path", () => {
    expect(validateTypedPath(" /srv/app/ ")).toEqual({ ok: true, path: "/srv/app" });
    expect(validateTypedPath("/")).toEqual({ ok: true, path: "/" });
  });
});
