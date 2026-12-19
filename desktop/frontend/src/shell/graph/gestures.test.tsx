// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fitView } from "../../canvasView";
import { GraphCanvas } from "./GraphCanvas";

const PORT = { w: 800, h: 400 };
const DRAWING = { width: 400, height: 200 };

// requestAnimationFrame is driven by hand; timers are faked for the settle.
let frames: FrameRequestCallback[] = [];
const nextFrame = () =>
  act(() => {
    const run = frames;
    frames = [];
    for (const f of run) f(0);
  });
const settle = () => act(() => void vi.advanceTimersByTime(150));

beforeEach(() => {
  frames = [];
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

function mount(wheel?: "always" | "after-activate") {
  render(
    <GraphCanvas drawing={DRAWING} nodes={[]} viewKey="" label="Task graph" wheel={wheel}>
      <span />
    </GraphCanvas>,
  );
  return screen.getByRole("group", { name: "Task graph" });
}

const readView = (viewport: HTMLElement) => {
  const m = /translate\((-?[\d.e-]+)px, (-?[\d.e-]+)px\) scale\(([\d.e-]+)\)/.exec(
    viewport.querySelector<HTMLElement>("[data-canvas-world]")!.style.transform,
  )!;
  return { x: Number(m[1]), y: Number(m[2]), z: Number(m[3]) };
};

// Each wheel gets its own time, a second apart, so no event rides the last one's latch.
let clock = 1000;
function wheel(el: Element, init: WheelEventInit) {
  const e = new WheelEvent("wheel", { bubbles: true, cancelable: true, ...init });
  Object.defineProperty(e, "timeStamp", { value: (clock += 1000) });
  return !act(() => void el.dispatchEvent(e)) && e.defaultPrevented ? false : !e.defaultPrevented;
}

function gesture(el: Element, type: string, init: { scale: number; clientX?: number; clientY?: number }) {
  const e = Object.assign(new Event(type, { bubbles: true, cancelable: true }), { clientX: 0, clientY: 0, ...init });
  act(() => void el.dispatchEvent(e));
  return e;
}

const status = () => screen.getByRole("status").textContent;
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

describe("wheel on an always canvas", () => {
  it("zooms on a line-mode wheel and keeps the world point under the pointer", async () => {
    const vp = mount();
    await nextFrame();
    const before = readView(vp);
    wheel(vp, { deltaMode: 1, deltaY: -3, clientX: 100, clientY: 100 });
    await nextFrame();
    const after = readView(vp);
    expect(after.z).toBeGreaterThan(before.z);
    expect((100 - after.x) / after.z).toBeCloseTo((100 - before.x) / before.z, 6);
    expect((100 - after.y) / after.z).toBeCloseTo((100 - before.y) / before.z, 6);
  });

  it("pans on a swipe and leaves the zoom", async () => {
    const vp = mount();
    await nextFrame();
    const before = readView(vp);
    wheel(vp, { deltaX: 0.8, deltaY: 1.5, clientX: 100, clientY: 100 });
    await nextFrame();
    const after = readView(vp);
    expect(after.z).toBe(before.z);
    expect(after.x).toBeCloseTo(before.x - 0.8, 6);
    expect(after.y).toBeCloseTo(before.y - 1.5, 6);
  });

  it("zooms on a ctrl wheel (a pinch)", async () => {
    const vp = mount();
    await nextFrame();
    const before = readView(vp);
    wheel(vp, { ctrlKey: true, deltaY: 2, clientX: 100, clientY: 100 });
    await nextFrame();
    expect(readView(vp).z).toBeLessThan(before.z);
  });
});

describe("activation (FR-9)", () => {
  it("lets the page scroll until the canvas is clicked, and again after the pointer leaves", async () => {
    const vp = mount("after-activate");
    await nextFrame();
    const fit = readView(vp);
    expect(screen.getByText("Click to zoom with the wheel")).toBeTruthy();
    expect(wheel(vp, { deltaY: 100 })).toBe(true); // not prevented
    await nextFrame();
    expect(readView(vp)).toEqual(fit);

    fireEvent.pointerDown(vp, { pointerId: 1, button: 0 });
    expect(screen.queryByText("Click to zoom with the wheel")).toBeNull();
    expect(wheel(vp, { deltaMode: 1, deltaY: -3, clientX: 100, clientY: 100 })).toBe(false);
    await nextFrame();
    const zoomed = readView(vp);
    expect(zoomed.z).toBeGreaterThan(fit.z);

    expect(wheel(vp, { deltaX: 0.8, deltaY: 1.5 })).toBe(false);
    await nextFrame();
    const panned = readView(vp);
    expect(panned.z).toBe(zoomed.z);
    expect(panned.x).not.toBe(zoomed.x);

    fireEvent.pointerLeave(vp);
    expect(screen.getByText("Click to zoom with the wheel")).toBeTruthy();
    expect(wheel(vp, { deltaY: 100 })).toBe(true);
  });

  it("zooms an inactive canvas on a meta wheel", async () => {
    const vp = mount("after-activate");
    await nextFrame();
    const before = readView(vp);
    expect(wheel(vp, { metaKey: true, deltaY: -10, clientX: 100, clientY: 100 })).toBe(false);
    await nextFrame();
    expect(readView(vp).z).toBeGreaterThan(before.z);
  });
});

describe("pinch", () => {
  it("doubles the zoom on a gesturechange of scale 2", async () => {
    const vp = mount();
    click("Actual size (100 %)");
    await nextFrame();
    expect(readView(vp).z).toBe(1);
    const e = gesture(vp, "gesturechange", { scale: 2, clientX: 100, clientY: 100 });
    await nextFrame();
    expect(e.defaultPrevented).toBe(true);
    expect(readView(vp).z).toBeCloseTo(2, 6);
  });

  it("ignores a ctrl wheel inside a gesture", async () => {
    const vp = mount();
    click("Actual size (100 %)");
    gesture(vp, "gesturestart", { scale: 1 });
    gesture(vp, "gesturechange", { scale: 1.5, clientX: 100, clientY: 100 });
    await nextFrame();
    wheel(vp, { ctrlKey: true, deltaY: -50, clientX: 100, clientY: 100 });
    await nextFrame();
    expect(readView(vp).z).toBeCloseTo(1.5, 6);
  });
});

describe("controls", () => {
  it("Fit shows the whole world and 100 % gives zoom 1", async () => {
    const vp = mount();
    await nextFrame();
    const fit = fitView({ w: DRAWING.width, h: DRAWING.height }, PORT);
    click("Actual size (100 %)");
    await nextFrame();
    expect(readView(vp).z).toBe(1);
    expect(status()).toBe("100 %");
    click("Fit to view");
    await nextFrame();
    const v = readView(vp);
    expect(v.z).toBeCloseTo(fit.z, 6);
    expect(v.x).toBeCloseTo(fit.x, 6);
    expect(v.y).toBeCloseTo(fit.y, 6);
  });

  it("+ and − step by 1.2 around the centre", async () => {
    const vp = mount();
    click("Actual size (100 %)");
    click("Zoom in");
    await nextFrame();
    expect(readView(vp).z).toBeCloseTo(1.2, 6);
    click("Zoom out");
    await nextFrame();
    expect(readView(vp).z).toBeCloseTo(1, 6);
  });

  it("disables + at zoom 3, and the status reads 300 % only after the gesture settles", async () => {
    const vp = mount();
    await nextFrame();
    expect(screen.getByRole("status").getAttribute("aria-live")).toBe("polite");
    wheel(vp, { ctrlKey: true, deltaY: -1000, clientX: 100, clientY: 100 });
    await nextFrame();
    expect(readView(vp).z).toBe(3);
    expect(status()).not.toBe("300 %");
    settle();
    expect(status()).toBe("300 %");
    expect((screen.getByRole("button", { name: "Zoom in" }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Zoom out" }) as HTMLButtonElement).disabled).toBe(false);
  });
});
