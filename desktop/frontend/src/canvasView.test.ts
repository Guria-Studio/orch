import { describe, expect, it } from "vitest";
import { fitView, fromSaved, panBy, toSaved, ZOOM_FLOOR, ZOOM_MAX, ZOOM_STEP, type View } from "./canvasView";

describe("fitView", () => {
  it("fits a 2000 x 1000 world in an 800 x 600 port with 24 px of padding, centred on both axes", () => {
    const v = fitView({ w: 2000, h: 1000 }, { w: 800, h: 600 });
    expect(v.z).toBeCloseTo(0.376, 3); // (800 - 48) / 2000, the width is the tight axis
    expect(v.x).toBeCloseTo(24, 6);
    expect(v.y).toBeCloseTo((600 - 1000 * v.z) / 2, 6);
  });

  it("centres a drawing that is tight on the height on the x axis", () => {
    const v = fitView({ w: 500, h: 2000 }, { w: 800, h: 600 });
    expect(v.z).toBeCloseTo(0.276, 3); // (600 - 48) / 2000
    expect(v.x).toBeCloseTo((800 - 500 * v.z) / 2, 6);
    expect(v.y).toBeCloseTo(24, 6);
  });

  it("does not magnify a small drawing past actual size", () => {
    expect(fitView({ w: 100, h: 50 }, { w: 800, h: 600 }).z).toBe(1);
  });

  it("is the identity view for a port or a world with no size", () => {
    expect(fitView({ w: 100, h: 100 }, { w: 0, h: 0 })).toEqual({ z: 1, x: 0, y: 0 });
    expect(fitView({ w: 0, h: 0 }, { w: 800, h: 600 })).toEqual({ z: 1, x: 0, y: 0 });
  });
});

describe("panBy", () => {
  it("adds to x and y and leaves the zoom", () => {
    expect(panBy({ z: 2, x: 10, y: -5 }, -200, 30)).toEqual({ z: 2, x: -190, y: 25 });
  });
});

describe("toSaved / fromSaved", () => {
  const port = { w: 800, h: 600 };
  const views: View[] = [
    { z: 1, x: 0, y: 0 },
    { z: 0.376, x: 24, y: 112 },
    { z: 2.5, x: -1234.5, y: 77.25 },
  ];
  it.each(views)("round-trips %o", (v) => {
    const back = fromSaved(toSaved(v, port), port);
    expect(back.z).toBeCloseTo(v.z, 9);
    expect(back.x).toBeCloseTo(v.x, 6);
    expect(back.y).toBeCloseTo(v.y, 6);
  });

  it("remembers the world point at the viewport's centre", () => {
    expect(toSaved({ z: 2, x: 100, y: 50 }, port)).toEqual({ z: 2, cx: 150, cy: 125 });
  });

  it("keeps the centre when the window is resized", () => {
    const s = toSaved({ z: 1, x: 0, y: 0 }, port);
    const bigger = fromSaved(s, { w: 1000, h: 800 });
    expect(bigger).toEqual({ z: 1, x: 100, y: 100 });
  });
});

describe("constants", () => {
  it("are those the arch fixes", () => {
    expect([ZOOM_MAX, ZOOM_FLOOR, ZOOM_STEP]).toEqual([3, 0.25, 1.2]);
  });
});
