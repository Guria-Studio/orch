import { afterEach, describe, expect, it } from "vitest";
import type { Handover } from "./api";
import { shownModel } from "./handover";
import { setLanguage } from "./i18n";

afterEach(() => setLanguage("en"));

const h = (over: Partial<Handover> = {}): Handover => ({ from: "pi/small", to: "claude/sonnet", cause: "stalled", at: "2026-12-26T14:02:11Z", after_s: 612, ...over });
const of = (handover?: Handover | null) => shownModel({ model: "pi/small", ...(handover === undefined ? {} : { handover }) });

describe("shownModel", () => {
  it.each([undefined, null])("is the task's own model, with no note, without a hand-over (%s)", (none) => {
    expect(of(none)).toEqual({ model: "pi/small", note: null });
  });

  it("is the route that has the task now, and says from whom, why and after how long", () => {
    expect(of(h())).toEqual({ model: "claude/sonnet", note: "From pi/small: cut while silent, after 10m 12s" });
  });

  it.each([
    ["verify", "checks kept failing"],
    ["failed", "the agent kept failing"],
    ["timeout", "it ran out of time"],
    ["stalled", "cut while silent"],
    ["looping", "cut while repeating itself"],
    ["ci", "CI kept failing"],
    ["attempt", "it could not do it"],
    ["brand_new", "it could not do it"],
    ["", "it could not do it"],
  ])("words the cause %j", (cause, why) => {
    expect(of(h({ cause, after_s: 5 })).note).toBe(`From pi/small: ${why}, after 5s`);
  });

  it.each([
    ["es", "De pi/small: cortada por silencio, a los 5s", "De pi/small: cortada por silencio"],
    ["pt", "De pi/small: cortada por silêncio, após 5 s", "De pi/small: cortada por silêncio"],
  ] as const)("speaks %s", (lang, timed, untimed) => {
    setLanguage(lang);
    expect(of(h({ after_s: 5 })).note).toBe(timed);
    expect(of(h({ after_s: 0 })).note).toBe(untimed);
  });

  it.each([0, -3, NaN, undefined, "612"])("says no time when after_s is %s", (after_s) => {
    expect(of(h({ after_s: after_s as number })).note).toBe("From pi/small: cut while silent");
  });

  it("reads an empty from as the task's model, and ignores a hand-over that goes nowhere", () => {
    expect(of(h({ from: "" })).note).toBe("From pi/small: cut while silent, after 10m 12s");
    expect(of(h({ to: "" }))).toEqual({ model: "pi/small", note: null });
  });
});
