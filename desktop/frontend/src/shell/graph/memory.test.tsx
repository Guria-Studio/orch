// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fitView } from "../../canvasView";
import { GRAPH_VIEWS_KEY, ciGraphKey, loadView, saveView, taskGraphKey } from "../../graphViews";
import type { CanvasNode } from "./canvasApi";
import { GraphCanvas } from "./GraphCanvas";
import { SAVE_DELAY_MS } from "./useViewMemory";

const PORT = { w: 800, h: 400 };
const WORLD = { w: 1600, h: 400 };

// rAF is driven by hand; only the timers the hook uses are faked.
let frames: FrameRequestCallback[] = [];
const nextFrame = () =>
  act(() => {
    const run = frames;
    frames = [];
    for (const f of run) f(0);
  });
const quiet = () => act(() => void vi.advanceTimersByTime(SAVE_DELAY_MS));

beforeEach(() => {
  frames = [];
  localStorage.clear();
  vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
  vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => frames.push(cb));
  vi.stubGlobal("cancelAnimationFrame", () => {});
  Object.defineProperty(HTMLElement.prototype, "clientWidth", { configurable: true, get: () => PORT.w });
  Object.defineProperty(HTMLElement.prototype, "clientHeight", { configurable: true, get: () => PORT.h });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(HTMLElement.prototype, "clientWidth");
  Reflect.deleteProperty(HTMLElement.prototype, "clientHeight");
});

// One card on the left edge of the drawing, one on the right.
const nodes: CanvasNode[] = [
  { id: "L", rect: { x: 0, y: 180, w: 100, h: 40 }, tone: "#fff" },
  { id: "R", rect: { x: 1400, y: 180, w: 100, h: 40 }, tone: "#fff" },
];

const canvas = (viewKey: string, label = "Graph") => (
  <GraphCanvas drawing={{ width: WORLD.w, height: WORLD.h }} nodes={nodes} viewKey={viewKey} label={label}>
    <div />
  </GraphCanvas>
);
const group = (label = "Graph") => screen.getByRole("group", { name: label });
const transform = (label = "Graph") => group(label).querySelector<HTMLElement>("[data-canvas-world]")!.style.transform;
const fitTransform = () => {
  const f = fitView({ w: WORLD.w, h: WORLD.h }, PORT);
  return `translate(${f.x}px, ${f.y}px) scale(${f.z})`;
};
// The right half of the drawing at 1.5×: its centre (1200, 200) mid-viewport.
const RIGHT_HALF = { z: 1.5, cx: 1200, cy: 200 };
const rightHalfTransform = "translate(-1400px, -100px) scale(1.5)";

async function show(viewKey: string, label?: string) {
  const r = render(canvas(viewKey, label));
  await nextFrame();
  return r;
}

describe("view memory", () => {
  it("brings A back at 1.5 on its right half, with B at Fit in between", async () => {
    saveView(taskGraphKey("/a"), RIGHT_HALF);

    const a1 = await show(taskGraphKey("/a"));
    expect(group().getAttribute("data-zoom")).toBe("1.50");
    expect(transform()).toBe(rightHalfTransform);
    a1.unmount();

    const b = await show(taskGraphKey("/b"));
    expect(transform()).toBe(fitTransform());
    b.unmount();

    await show(taskGraphKey("/a"));
    expect(transform()).toBe(rightHalfTransform);
  });

  it("saves a pan after 250 ms of quiet, and not before", async () => {
    await show(taskGraphKey("/a"));
    const g = group();
    fireEvent.pointerDown(g, { pointerId: 1, button: 0, clientX: 300, clientY: 100 });
    fireEvent.pointerMove(g, { pointerId: 1, clientX: 200, clientY: 100 });
    fireEvent.pointerUp(g, { pointerId: 1, clientX: 200, clientY: 100 });
    expect(loadView(taskGraphKey("/a"))).toBeNull();
    await quiet();
    const f = fitView({ w: WORLD.w, h: WORLD.h }, PORT);
    const saved = loadView(taskGraphKey("/a"))!;
    expect(saved.z).toBeCloseTo(f.z);
    expect(saved.cx).toBeCloseTo((PORT.w / 2 - (f.x - 100)) / f.z);
  });

  it("saves a pending view on unmount without waiting for the quiet time", async () => {
    const r = await show(taskGraphKey("/a"));
    const g = group();
    fireEvent.pointerDown(g, { pointerId: 1, button: 0, clientX: 300, clientY: 100 });
    fireEvent.pointerMove(g, { pointerId: 1, clientX: 100, clientY: 100 });
    fireEvent.pointerUp(g, { pointerId: 1, clientX: 100, clientY: 100 });
    r.unmount();
    expect(loadView(taskGraphKey("/a"))).not.toBeNull();
  });

  it("keeps two views for two workflows of the same project", async () => {
    saveView(ciGraphKey("/a", "build.yml"), RIGHT_HALF);
    saveView(ciGraphKey("/a", "test.yml"), { z: 0.5, cx: 400, cy: 200 });

    const r = render(
      <>
        {canvas(ciGraphKey("/a", "build.yml"), "build")}
        {canvas(ciGraphKey("/a", "test.yml"), "test")}
      </>,
    );
    await nextFrame();
    expect(transform("build")).toBe(rightHalfTransform);
    expect(transform("test")).toBe("translate(200px, 100px) scale(0.5)");
    r.unmount();
  });

  it("opens at Fit when the saved area holds no card any more", async () => {
    saveView(taskGraphKey("/a"), { z: 1.5, cx: 90000, cy: 200 });
    await show(taskGraphKey("/a"));
    expect(transform()).toBe(fitTransform());
  });

  it("remembers nothing for the key \"\"", async () => {
    const r = await show("");
    const g = group();
    fireEvent.pointerDown(g, { pointerId: 1, button: 0, clientX: 300, clientY: 100 });
    fireEvent.pointerMove(g, { pointerId: 1, clientX: 100, clientY: 100 });
    fireEvent.pointerUp(g, { pointerId: 1, clientX: 100, clientY: 100 });
    await quiet();
    r.unmount();
    expect(localStorage.getItem(GRAPH_VIEWS_KEY)).toBeNull();
  });

  it("does not save a graph the operator never touched", async () => {
    const r = await show(taskGraphKey("/a"));
    await quiet();
    r.unmount();
    expect(localStorage.getItem(GRAPH_VIEWS_KEY)).toBeNull();
  });
});
