// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { CanvasNode } from "./canvasApi";
import { GraphCanvas } from "./GraphCanvas";

// requestAnimationFrame is driven by hand: a frame runs when the test says so.
let frames: FrameRequestCallback[] = [];
const nextFrame = () =>
  act(() => {
    const run = frames;
    frames = [];
    for (const f of run) f(0);
  });

beforeEach(() => {
  frames = [];
  vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => frames.push(cb));
  vi.stubGlobal("cancelAnimationFrame", () => {});
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const nodes: CanvasNode[] = [{ id: "A", rect: { x: 0, y: 0, w: 100, h: 40 }, tone: "#fff" }];

function mount(onClick = vi.fn(), status = "todo") {
  const ui = (s: string) => (
    <GraphCanvas drawing={{ width: 400, height: 200 }} nodes={nodes} viewKey="" label="Task graph">
      <div role="button" data-canvas-node="A" onClick={onClick} style={{ position: "absolute", width: 100, height: 40 }}>
        A {s}
      </div>
    </GraphCanvas>
  );
  const r = render(ui(status));
  return { onClick, rerender: (s: string) => r.rerender(ui(s)) };
}

const world = () => screen.getByRole("group", { name: "Task graph" }).querySelector<HTMLElement>("[data-canvas-world]")!;
const tx = () => Number(/translate\((-?[\d.]+)px/.exec(world().style.transform)?.[1]);

// A drag, as the pointer sends it: down on `from`, moves, up.
function drag(from: Element, dx: number, dy = 0) {
  fireEvent.pointerDown(from, { pointerId: 1, button: 0, clientX: 300, clientY: 100 });
  fireEvent.pointerMove(from, { pointerId: 1, clientX: 300 + dx / 2, clientY: 100 + dy / 2 });
  fireEvent.pointerMove(from, { pointerId: 1, clientX: 300 + dx, clientY: 100 + dy });
  fireEvent.pointerUp(from, { pointerId: 1, clientX: 300 + dx, clientY: 100 + dy });
}

describe("GraphCanvas", () => {
  it("has the accessible name it was given, is focusable and shows no scrollbar", () => {
    mount();
    const viewport = screen.getByRole("group", { name: "Task graph" });
    expect(viewport.getAttribute("tabindex")).toBe("0");
    expect(viewport.style.overflow).toBe("hidden");
  });

  it("takes a fixed height when given one", () => {
    render(
      <GraphCanvas drawing={{ width: 10, height: 10 }} nodes={[]} viewKey="" label="Jobs" height={360}>
        <span />
      </GraphCanvas>,
    );
    expect(screen.getByRole("group", { name: "Jobs" }).style.height).toBe("360px");
  });

  it("pans with the background drag: 200 px left moves the layer by -200 after the frame", async () => {
    mount();
    await nextFrame();
    const x0 = tx();
    drag(screen.getByRole("group", { name: "Task graph" }), -200);
    expect(tx()).toBe(x0); // nothing is written before the frame
    await nextFrame();
    expect(tx()).toBe(x0 - 200);
  });

  it("shows the grabbing cursor while a pan runs and grab otherwise", () => {
    mount();
    const viewport = screen.getByRole("group", { name: "Task graph" });
    expect(viewport.style.cursor).toBe("grab");
    fireEvent.pointerDown(viewport, { pointerId: 1, button: 0, clientX: 0, clientY: 0 });
    fireEvent.pointerMove(viewport, { pointerId: 1, clientX: 30, clientY: 0 });
    expect(viewport.style.cursor).toBe("grabbing");
    fireEvent.pointerUp(viewport, { pointerId: 1, clientX: 30, clientY: 0 });
    expect(viewport.style.cursor).toBe("grab");
  });

  it("pans from a card and the card's click is not called", async () => {
    const { onClick } = mount();
    await nextFrame();
    const x0 = tx();
    const card = screen.getByRole("button", { name: /^A\s/ });
    drag(card, -120);
    fireEvent.click(card); // the click the browser sends after the release
    await nextFrame();
    expect(tx()).toBe(x0 - 120);
    expect(onClick).not.toHaveBeenCalled();
  });

  it("calls the card's click for a press that moved 2 px", () => {
    const { onClick } = mount();
    const card = screen.getByRole("button", { name: /^A\s/ });
    drag(card, 2);
    fireEvent.click(card);
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it("lets the click after a pan through once, not forever", () => {
    const { onClick } = mount();
    const card = screen.getByRole("button", { name: /^A\s/ });
    drag(card, 50);
    fireEvent.click(card);
    fireEvent.click(card);
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it("leaves the transform as it was when a card's status changes (FR-7)", async () => {
    const { rerender } = mount();
    drag(screen.getByRole("group", { name: "Task graph" }), -75);
    await nextFrame();
    const before = world().style.transform;
    rerender("done");
    await nextFrame();
    expect(screen.getByRole("button", { name: /done/ })).toBeTruthy();
    expect(world().style.transform).toBe(before);
  });
});
