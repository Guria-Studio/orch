import { describe, expect, it } from "vitest";
import { AVATAR_HUES, avatar } from "./avatar";

describe("avatar", () => {
  it.each([
    ["orch", "OR"],
    ["my-app", "MA"],
    ["fooBar", "FB"],
    ["x", "X"],
    ["some_long.name here", "SL"],
  ])("initials of %s are %s", (name, initials) => {
    expect(avatar(name).initials).toBe(initials);
  });

  it("gives the same hue on every call", () => {
    expect(avatar("orch").hue).toBe(avatar("orch").hue);
    expect(avatar("my-app").hue).toBe(avatar("my-app").hue);
  });

  it("pins the hue of two names, so a change to the hash fails", () => {
    // FNV-1a("orch") = 3693839543, index 11; FNV-1a("my-app") = 4014489609, index 9.
    expect(avatar("orch").hue).toBe(330);
    expect(avatar("my-app").hue).toBe(275);
  });

  it("keeps every palette hue in range", () => {
    expect(AVATAR_HUES.length).toBeGreaterThan(0);
    for (const h of AVATAR_HUES) {
      expect(h).toBeGreaterThanOrEqual(0);
      expect(h).toBeLessThan(360);
    }
    for (const n of ["a", "orch", "my-app", "ñandú", "日本語"]) expect(AVATAR_HUES).toContain(avatar(n).hue);
  });
});
