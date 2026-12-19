import { describe, expect, it } from "vitest";
import { NEVER_HIDDEN, ORDER, PRIORITY, level, type Slot } from "./statusBar";

const SLOTS: Slot[] = ["running", "update", "server", "quota", "branch", "spend", "ports", "agents", "terminals", "refresh", "done", "projects"];

describe("level", () => {
  it("is ok below 70, near from 70, at from 90", () => {
    expect(level(69)).toBe("ok");
    expect(level(70)).toBe("near");
    expect(level(89)).toBe("near");
    expect(level(90)).toBe("at");
  });
});

describe("slots", () => {
  it("lists every slot exactly once in ORDER and in PRIORITY", () => {
    expect([...ORDER].sort()).toEqual([...SLOTS].sort());
    expect([...PRIORITY].sort()).toEqual([...SLOTS].sort());
  });
  it("puts running and the update notice first in priority and never hides them", () => {
    expect(PRIORITY.slice(0, 2)).toEqual(["running", "update"]);
    expect(NEVER_HIDDEN).toEqual(["running", "update"]);
  });
});
