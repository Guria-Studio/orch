import { describe, expect, it } from "vitest";
import { clear, click, range, toggle } from "./selection";

const order = ["a", "b", "c", "d", "e"];
const paths = (s: { paths: Set<string> }) => [...s.paths].sort();

describe("the file tree's selection", () => {
  it("a click selects just that row and makes it the anchor", () => {
    const s = click("b");
    expect(paths(s)).toEqual(["b"]);
    expect(s.anchor).toBe("b");
    expect(paths(click("c"))).toEqual(["c"]); // a later click replaces it, whatever the state was
  });

  it("toggle adds a row, removes it when it was in, and the toggled row is the anchor either way", () => {
    const on = toggle(click("a"), "c");
    expect(paths(on)).toEqual(["a", "c"]);
    expect(on.anchor).toBe("c");
    const off = toggle(on, "a");
    expect(paths(off)).toEqual(["c"]);
    expect(off.anchor).toBe("a");
  });

  it("toggle does not change the selection it was given", () => {
    const before = click("a");
    toggle(before, "b");
    expect(paths(before)).toEqual(["a"]);
  });

  it("a range goes from the anchor down to the row, both included", () => {
    const s = range(click("b"), "d", order);
    expect(paths(s)).toEqual(["b", "c", "d"]);
    expect(s.anchor).toBe("b");
  });

  it("a range goes up from the anchor too, and replaces what was selected", () => {
    const s = range(toggle(click("a"), "d"), "b", order);
    expect(paths(s)).toEqual(["b", "c", "d"]);
    expect(s.anchor).toBe("d");
  });

  it("a range after a toggle starts at the toggled row, the new anchor", () => {
    const s = range(toggle(click("a"), "c"), "e", order);
    expect(paths(s)).toEqual(["c", "d", "e"]);
  });

  it("a range whose anchor is not on screen (or not set) is a plain click", () => {
    expect(paths(range(click("zz"), "c", order))).toEqual(["c"]);
    expect(paths(range(clear(), "c", order))).toEqual(["c"]);
    expect(range(clear(), "c", order).anchor).toBe("c");
  });

  it("clear leaves nothing selected", () => {
    expect(clear().paths.size).toBe(0);
  });
});
