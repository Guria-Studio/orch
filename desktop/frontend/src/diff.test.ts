import { describe, expect, it } from "vitest";
import { hunks, lineDiff } from "./diff";

const show = (old: string, neu: string) =>
  lineDiff(old, neu)
    .map((l) => l.op + l.text)
    .join("\n");

describe("lineDiff", () => {
  // Review of #644: the first cut compared lines as sets, so a line that
  // also appears elsewhere ("}") vanished from the diff.
  it("keeps a repeated line that changed", () => {
    expect(show("a {\n}\nb {\n}", "a {\n}\nb {\n  x\n}")).toBe(" a {\n }\n b {\n+  x\n }");
    expect(show("}\n}", "}")).toBe(" }\n-}");
  });

  it("marks a new file all added and a deleted one all removed", () => {
    expect(show("", "x\ny")).toBe("+x\n+y");
    expect(show("x", "")).toBe("-x");
  });
});

describe("hunks", () => {
  it("folds unchanged runs beyond the context into one gap", () => {
    const lines = lineDiff("1\n2\n3\n4\n5\n6\n7\n8", "1\n2\n3\n4\n5\n6\n7\nX");
    expect(hunks(lines, 1).map((l) => (l ? l.op + l.text : "…"))).toEqual(["…", " 7", "-8", "+X"]);
  });
});
