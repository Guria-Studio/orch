import { describe, expect, it } from "vitest";
import { reveal } from "./canvasView";

const port = { w: 400, h: 300 };

describe("reveal", () => {
  it("returns the same view when the rect is already inside", () => {
    const v = { z: 1, x: 0, y: 0 };
    expect(reveal(v, { x: 50, y: 50, w: 100, h: 60 }, port)).toBe(v);
  });

  it("pans just enough for a rect off the right edge and its margin", () => {
    const v = { z: 1, x: 0, y: 0 };
    const out = reveal(v, { x: 500, y: 50, w: 100, h: 60 }, port);
    // right edge 600 + 24 margin must land on the port's 400
    expect(out).toEqual({ z: 1, x: -224, y: 0 });
  });

  it("pans back for a rect off the left edge, keeping the zoom", () => {
    const out = reveal({ z: 2, x: -400, y: 0 }, { x: 100, y: 40, w: 50, h: 20 }, port);
    // screen left = -200; it needs +24 margin, so the shift is 224
    expect(out).toEqual({ z: 2, x: -176, y: 0 });
  });

  it("handles the vertical axis too", () => {
    const out = reveal({ z: 1, x: 0, y: 0 }, { x: 50, y: 400, w: 50, h: 50 }, port);
    expect(out).toEqual({ z: 1, x: 0, y: -174 });
  });

  it("keeps the leading edge of a rect larger than the port", () => {
    const out = reveal({ z: 1, x: 0, y: 0 }, { x: 500, y: 0, w: 900, h: 10 }, port);
    expect(out.x).toBe(-476);
  });
});
