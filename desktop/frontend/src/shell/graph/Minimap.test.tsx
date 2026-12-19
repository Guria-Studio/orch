// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { View } from "../../canvasView";
import type { CanvasApi } from "./canvasApi";
import { Minimap } from "./Minimap";
import { minimapHidden } from "./minimapPref";

const PORT = { w: 800, h: 600 };
const WORLD = { w: 2000, h: 1000 };
const SCALE = 0.09; // min(180 / 2000, 120 / 1000)

function makeApi(initial: View) {
  let v = initial;
  const listeners = new Set<(v: View) => void>();
  const api: CanvasApi = {
    viewport: { current: null },
    port: () => PORT,
    world: WORLD,
    nodes: [{ id: "a", rect: { x: 0, y: 0, w: 200, h: 100 }, tone: "red" }],
    view: () => v,
    setView(next, how) {
      v = next;
      if (how?.settle) for (const fn of [...listeners]) fn(next);
    },
    onSettle(fn) {
      listeners.add(fn);
      return () => void listeners.delete(fn);
    },
    bounds: () => ({ min: 0.25, max: 3 }),
    wheel: "always",
    active: () => true,
    setActive() {},
  };
  return api;
}

let frames: Array<() => void> = [];
const flush = () =>
  act(() => {
    const run = frames;
    frames = [];
    for (const fn of run) fn();
  });

const svgOf = (c: HTMLElement) => c.querySelector("svg") as SVGSVGElement;
const viewportRect = (c: HTMLElement) => svgOf(c).querySelectorAll("rect")[1] as SVGRectElement;

beforeEach(() => {
  window.localStorage.clear();
  frames = [];
  vi.stubGlobal("requestAnimationFrame", (fn: () => void) => frames.push(fn));
  vi.stubGlobal("cancelAnimationFrame", () => {});
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("Minimap", () => {
  it("draws the viewport rectangle in the top-left quarter when zoomed to 2 on the corner", () => {
    const { container } = render(<Minimap api={makeApi({ z: 2, x: 0, y: 0 })} />);
    flush();
    const r = viewportRect(container);
    expect(Number(r.getAttribute("x"))).toBe(0);
    expect(Number(r.getAttribute("y"))).toBe(0);
    // port 800 × 600 at z 2 covers 400 × 300 of the 2000 × 1000 world
    expect(Number(r.getAttribute("width")) * SCALE).toBeLessThan(180 / 2);
    expect(Number(r.getAttribute("height")) * SCALE).toBeLessThan(120 / 2);
    expect(svgOf(container).getAttribute("aria-hidden")).toBe("true");
  });

  it("centres the view near the bottom-right when its corner is clicked", () => {
    const api = makeApi({ z: 2, x: 0, y: 0 });
    const { container } = render(<Minimap api={api} />);
    fireEvent.click(svgOf(container), { clientX: 2000 * SCALE, clientY: 1000 * SCALE });
    const v = api.view();
    expect((PORT.w / 2 - v.x) / v.z).toBeCloseTo(2000, 0);
    expect((PORT.h / 2 - v.y) / v.z).toBeCloseTo(1000, 0);
  });

  it("pans the view live when the rectangle is dragged", () => {
    const api = makeApi({ z: 2, x: 0, y: 0 });
    const { container } = render(<Minimap api={api} />);
    const r = viewportRect(container);
    fireEvent.pointerDown(r, { button: 0, clientX: 10, clientY: 10, pointerId: 1 });
    fireEvent.pointerMove(r, { clientX: 30, clientY: 10, pointerId: 1 });
    // 20 minimap px are 20 / scale world px; the view moves the other way, times the zoom
    expect(api.view().x).toBeCloseTo((-20 / SCALE) * 2, 3);
    expect(api.view().y).toBeCloseTo(0, 3);
    fireEvent.pointerUp(r, { pointerId: 1 });
  });

  it("is not rendered at Fit", () => {
    const { container } = render(<Minimap api={makeApi({ z: 0.3, x: 100, y: 100 })} />);
    expect(container.firstChild).toBeNull();
  });

  it("hides, remembers it, and stays hidden on remount", () => {
    const first = render(<Minimap api={makeApi({ z: 2, x: 0, y: 0 })} />);
    fireEvent.click(screen.getByRole("button", { name: "Hide minimap" }));
    expect(first.container.querySelector("svg")).toBeNull();
    expect(window.localStorage.getItem("orch.minimap")).toBe("off");
    first.unmount();
    const second = render(<Minimap api={makeApi({ z: 2, x: 0, y: 0 })} />);
    expect(second.container.querySelector("svg")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show minimap" }));
    expect(second.container.querySelector("svg")).not.toBeNull();
    expect(window.localStorage.getItem("orch.minimap")).toBeNull();
  });

  it("shows the minimap and does not throw when localStorage throws", () => {
    const boom = () => {
      throw new Error("denied");
    };
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(boom);
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(boom);
    vi.spyOn(Storage.prototype, "removeItem").mockImplementation(boom);
    expect(minimapHidden()).toBe(false);
    const { container } = render(<Minimap api={makeApi({ z: 2, x: 0, y: 0 })} />);
    expect(container.querySelector("svg")).not.toBeNull();
    expect(() => fireEvent.click(screen.getByRole("button", { name: "Hide minimap" }))).not.toThrow();
  });
});
