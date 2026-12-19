import { describe, expect, it } from "vitest";
import { SPLIT_MIN } from "./paneGeometry";
import { canSplit, zoneAt } from "./paneZones";

const whole = { x: 0, y: 0, w: 1, h: 1 };
const box = { w: 1000, h: 800 };
const STRIP = 40;

describe("zoneAt", () => {
  it("a point 10 px from the bottom is the bottom edge", () => {
    expect(zoneAt(whole, { x: 500, y: 790 }, box, STRIP)).toBe("bottom");
  });
  it("the centre is the centre", () => {
    expect(zoneAt(whole, { x: 500, y: 400 }, box, STRIP)).toBe("center");
  });
  it("over the strip it is the centre, even by the left edge", () => {
    expect(zoneAt(whole, { x: 5, y: 20 }, box, STRIP)).toBe("center");
  });
  it("the left, right and top edges", () => {
    expect(zoneAt(whole, { x: 10, y: 400 }, box, STRIP)).toBe("left");
    expect(zoneAt(whole, { x: 990, y: 400 }, box, STRIP)).toBe("right");
    expect(zoneAt(whole, { x: 500, y: 60 }, box, STRIP)).toBe("top");
  });
  it("the band is 25 % of the side, at most 120 px", () => {
    // 1000 px wide: the band is 120, not 250.
    expect(zoneAt(whole, { x: 119, y: 400 }, box, STRIP)).toBe("left");
    expect(zoneAt(whole, { x: 121, y: 400 }, box, STRIP)).toBe("center");
    // A 200 px pane: the band is 50.
    const small = { x: 0, y: 0, w: 0.2, h: 1 };
    expect(zoneAt(small, { x: 49, y: 400 }, box, STRIP)).toBe("left");
    expect(zoneAt(small, { x: 51, y: 400 }, box, STRIP)).toBe("center");
  });
  it("in a corner the nearest edge wins", () => {
    expect(zoneAt(whole, { x: 30, y: 790 }, box, STRIP)).toBe("bottom");
    expect(zoneAt(whole, { x: 5, y: 700 }, box, STRIP)).toBe("left");
  });
  it("measures a pane that is not at the origin from its own rect", () => {
    const right = { x: 0.5, y: 0, w: 0.5, h: 1 };
    expect(zoneAt(right, { x: 510, y: 400 }, box, STRIP)).toBe("left");
    expect(zoneAt(right, { x: 750, y: 400 }, box, STRIP)).toBe("center");
  });
});

describe("canSplit", () => {
  it("a 400 px wide pane refuses left/right at 240 and allows top/bottom at 600 px high", () => {
    const r = { x: 0, y: 0, w: 0.4, h: 0.75 }; // 400 × 600 in a 1000 × 800 box
    expect(canSplit(r, "left", box, SPLIT_MIN)).toBe(false);
    expect(canSplit(r, "right", box, SPLIT_MIN)).toBe(false);
    expect(canSplit(r, "top", box, SPLIT_MIN)).toBe(true);
    expect(canSplit(r, "bottom", box, SPLIT_MIN)).toBe(true);
  });
  it("defaults to SPLIT_MIN: 500 px splits, 450 px does not", () => {
    expect(canSplit({ x: 0, y: 0, w: 0.5, h: 1 }, "left", box)).toBe(true);
    expect(canSplit({ x: 0, y: 0, w: 0.45, h: 1 }, "left", box)).toBe(false);
  });
});
