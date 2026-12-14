import { expect, test } from "vitest";
import type { Entry, Prefs } from "./models";

// A compile-time check: Entry moved to the workspace seam and Prefs stayed in
// the desktop, and both are exported from src/models.ts. tsc fails this file
// if either goes missing; at run time there is nothing to assert beyond that.
test("models exports a moved type and a desktop-only one", () => {
  const entry: Pick<Entry, "name"> = { name: "a" };
  const prefs: Pick<Prefs, never> = {};
  expect(entry.name).toBe("a");
  expect(prefs).toEqual({});
});
