import { describe, expect, it } from "vitest";
import { actualSize, classifyWheel, minZoom, wheelZoomFactor, zoomAt, type Latch, type View, type WheelInput } from "./canvasView";

const bounds = { min: 0.25, max: 3 };
const world = (v: View, p: { x: number; y: number }) => ({ x: (p.x - v.x) / v.z, y: (p.y - v.y) / v.z });

describe("zoomAt", () => {
  it("keeps the world point under the pointer fixed", () => {
    const v: View = { z: 1, x: 40, y: -10 };
    const at = { x: 300, y: 200 };
    const out = zoomAt(v, 1.5, at, bounds);
    expect(out.z).toBeCloseTo(1.5, 9);
    const before = world(v, at);
    const after = world(out, at);
    expect(after.x).toBeCloseTo(before.x, 9);
    expect(after.y).toBeCloseTo(before.y, 9);
  });

  it("clamps to the maximum and keeps the point fixed", () => {
    const v: View = { z: 2, x: 0, y: 0 };
    const at = { x: 300, y: 200 };
    const out = zoomAt(v, 5, at, bounds);
    expect(out.z).toBe(3);
    expect(world(out, at).x).toBeCloseTo(world(v, at).x, 9);
  });

  it("clamps to the minimum", () => {
    expect(zoomAt({ z: 0.5, x: 0, y: 0 }, 0.1, { x: 10, y: 10 }, bounds).z).toBe(0.25);
  });
});

describe("minZoom", () => {
  it("is the floor when the world fits above it", () => {
    // fits at (1000 - 48) / 2380 = 0.4
    expect(minZoom({ w: 2380, h: 100 }, { w: 1000, h: 600 })).toBe(0.25);
  });
  it("is the fit zoom when the world needs less than the floor", () => {
    // fits at (1000 - 48) / 9520 = 0.1
    expect(minZoom({ w: 9520, h: 100 }, { w: 1000, h: 600 })).toBeCloseTo(0.1, 9);
  });
});

describe("actualSize", () => {
  it("sets zoom 1 and leaves the port's centre on the same world point", () => {
    const port = { w: 800, h: 600 };
    const v: View = { z: 0.5, x: 30, y: 70 };
    const centre = { x: 400, y: 300 };
    const out = actualSize(v, port);
    expect(out.z).toBe(1);
    expect(world(out, centre).x).toBeCloseTo(world(v, centre).x, 9);
    expect(world(out, centre).y).toBeCloseTo(world(v, centre).y, 9);
  });
});

const ev = (o: Partial<WheelInput>): WheelInput => ({ deltaX: 0, deltaY: 0, deltaMode: 0, ctrlKey: false, metaKey: false, timeStamp: 1000, ...o });

describe("classifyWheel", () => {
  const table: [string, Partial<WheelInput>, "zoom" | "pan"][] = [
    ["ctrlKey pinch", { ctrlKey: true, deltaY: 1.2 }, "zoom"],
    ["metaKey with deltaX", { metaKey: true, deltaX: 3 }, "zoom"],
    ["line-mode wheel", { deltaMode: 1, deltaY: 3 }, "zoom"],
    ["fractional two-axis swipe", { deltaY: 1.5, deltaX: 0.8 }, "pan"],
    ["tiny integer delta", { deltaY: 2 }, "pan"],
    ["mouse notch", { deltaY: 100 }, "zoom"],
  ];
  it.each(table)("%s", (_n, e, kind) => {
    expect(classifyWheel(ev(e), null).kind).toBe(kind);
  });

  it("latches the kind for 180 ms after the event", () => {
    const first = classifyWheel(ev({ deltaY: 2, timeStamp: 1000 }), null);
    expect(first.latch).toEqual({ kind: "pan", until: 1180 });
    const soon = classifyWheel(ev({ deltaY: 100, timeStamp: 1050 }), first.latch);
    expect(soon.kind).toBe("pan");
    expect(soon.latch).toEqual({ kind: "pan", until: 1230 });
    const late = classifyWheel(ev({ deltaY: 100, timeStamp: 1250 }), first.latch as Latch);
    expect(late.kind).toBe("zoom");
  });
});

describe("wheelZoomFactor", () => {
  it("zooms in on a negative delta and out on a positive one", () => {
    expect(wheelZoomFactor(ev({ deltaY: -100 }))).toBeGreaterThan(1);
    expect(wheelZoomFactor(ev({ deltaY: 100 }))).toBeLessThan(1);
    expect(wheelZoomFactor(ev({ deltaY: -100 }))).toBeCloseTo(Math.exp(0.25), 9);
  });
});
