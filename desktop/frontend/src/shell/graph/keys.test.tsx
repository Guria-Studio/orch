// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useRef } from "react";
import { afterEach, describe, expect, it } from "vitest";
import type { View } from "../../canvasView";
import type { CanvasApi, CanvasNode } from "./canvasApi";
import { useCanvasKeys } from "./useCanvasKeys";

afterEach(cleanup);

const PORT = { w: 400, h: 300 };
const WORLD = { w: 1000, h: 600 };

function Harness({ view, nodes }: { view: { current: View }; nodes: CanvasNode[] }) {
  const viewport = useRef<HTMLDivElement | null>(null);
  const api: CanvasApi = {
    viewport,
    port: () => PORT,
    world: WORLD,
    nodes,
    view: () => view.current,
    setView: (v) => {
      view.current = v;
    },
    onSettle: () => () => {},
    bounds: () => ({ min: 0.25, max: 3 }),
    wheel: "always",
    active: () => true,
    setActive: () => {},
  };
  useCanvasKeys(api);
  return (
    <div ref={viewport} role="group" aria-label="canvas" tabIndex={0}>
      <input aria-label="field" />
      <button data-canvas-node="far">far</button>
      <button data-canvas-node="near">near</button>
    </div>
  );
}

function setup(start: View = { z: 1, x: 0, y: 0 }) {
  const view = { current: start };
  const nodes: CanvasNode[] = [
    { id: "far", rect: { x: 700, y: 100, w: 100, h: 50 }, tone: "#000" },
    { id: "near", rect: { x: 50, y: 50, w: 100, h: 50 }, tone: "#000" },
  ];
  render(<Harness view={view} nodes={nodes} />);
  const vp = screen.getByRole("group", { name: "canvas" });
  vp.focus();
  return { view, vp };
}

describe("useCanvasKeys", () => {
  it("F fits the drawing", () => {
    const { view, vp } = setup({ z: 2, x: -50, y: -50 });
    fireEvent.keyDown(vp, { key: "f" });
    expect(view.current.z).toBeCloseTo((PORT.w - 48) / WORLD.w);
  });

  it("+ twice zooms 1.44x and 0 returns to 100%", () => {
    const { view, vp } = setup();
    fireEvent.keyDown(vp, { key: "+" });
    fireEvent.keyDown(vp, { key: "=" });
    expect(view.current.z).toBeCloseTo(1.44);
    fireEvent.keyDown(vp, { key: "0" });
    expect(view.current.z).toBe(1);
  });

  it("- zooms out about the centre", () => {
    const { view, vp } = setup();
    fireEvent.keyDown(vp, { key: "-" });
    expect(view.current.z).toBeCloseTo(1 / 1.2);
    // the world point at the centre stays at the centre
    expect((PORT.w / 2 - view.current.x) / view.current.z).toBeCloseTo(PORT.w / 2);
  });

  it("arrows pan 48 px and shift-arrows 192 px", () => {
    const { view, vp } = setup();
    fireEvent.keyDown(vp, { key: "ArrowRight" });
    expect(view.current.x).toBe(-48);
    fireEvent.keyDown(vp, { key: "ArrowRight", shiftKey: true });
    expect(view.current.x).toBe(-240);
    fireEvent.keyDown(vp, { key: "ArrowDown" });
    expect(view.current.y).toBe(-48);
  });

  it("Tab onto a card off to the right pans until it is in view, zoom unchanged", () => {
    const { view } = setup();
    screen.getByRole("button", { name: "far" }).focus();
    expect(view.current.z).toBe(1);
    // right edge 800 + 24 margin lands on 400
    expect(view.current.x).toBe(-424);
  });

  it("focus on a card already in view does not move the view", () => {
    const { view } = setup();
    screen.getByRole("button", { name: "near" }).focus();
    expect(view.current).toEqual({ z: 1, x: 0, y: 0 });
  });

  it("a key typed in an input inside the canvas does not pan", () => {
    const { view } = setup();
    const input = screen.getByLabelText("field");
    fireEvent.keyDown(input, { key: "ArrowRight" });
    fireEvent.keyDown(input, { key: "f" });
    expect(view.current).toEqual({ z: 1, x: 0, y: 0 });
  });
});
