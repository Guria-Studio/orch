// @vitest-environment jsdom
import { cleanup, createEvent, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useRef, useState } from "react";
import { afterEach, describe, expect, it } from "vitest";
import type { Layout, Leaf } from "../../paneTree";
import { PaneDividers } from "./PaneDividers";

afterEach(cleanup);

const leaf = (id: string): Leaf => ({ kind: "leaf", id, tabs: [], active: "" });
const split = (axis: "row" | "column"): Layout => ({
  root: { kind: "split", id: "s", axis, sizes: [0.5, 0.5], children: [leaf("a"), leaf("b")] },
  focus: "a",
  next: 3,
});

// The middle is 1000 x 800 px: jsdom has no layout, so its rect is stubbed.
function Harness({ initial }: { initial: Layout }) {
  const [layout, setLayout] = useState(initial);
  const box = useRef<HTMLElement | null>(null);
  return (
    <section
      ref={(el) => {
        if (el) el.getBoundingClientRect = () => ({ width: 1000, height: 800, left: 0, top: 0, right: 1000, bottom: 800, x: 0, y: 0, toJSON: () => ({}) });
        box.current = el;
      }}
    >
      <PaneDividers layout={layout} setLayout={setLayout} box={box} />
    </section>
  );
}

const sep = () => screen.getByRole("separator");
const attr = (name: string) => Number(sep().getAttribute(name));
const now = () => attr("aria-valuenow");

// jsdom has no PointerEvent: build the event and give it the fields the handler reads.
function pointer(type: "pointerDown" | "pointerMove" | "pointerUp", el: Element, x: number, y: number) {
  const ev = createEvent[type](el, { button: 0 });
  Object.defineProperties(ev, { clientX: { value: x }, clientY: { value: y }, pointerId: { value: 1 } });
  fireEvent(el, ev);
}

describe("PaneDividers keyboard", () => {
  it("moves a vertical divider left 2 % with ←, and End takes it to its bound", () => {
    render(<Harness initial={split("row")} />);
    expect(sep().getAttribute("aria-orientation")).toBe("vertical");
    expect(now()).toBe(50);
    fireEvent.keyDown(sep(), { key: "ArrowLeft" });
    expect(now()).toBe(48);
    fireEvent.keyDown(sep(), { key: "ArrowRight" });
    fireEvent.keyDown(sep(), { key: "ArrowRight" });
    expect(now()).toBe(52);
    expect(attr("aria-valuemax")).toBe(76); // 1000 px less the other pane's 240
    fireEvent.keyDown(sep(), { key: "End" });
    expect(now()).toBe(76);
    fireEvent.keyDown(sep(), { key: "Home" });
    expect(now()).toBe(24);
    expect(attr("aria-valuemin")).toBe(24);
  });

  it("answers ↑ ↓ on a horizontal divider and not ← →", () => {
    render(<Harness initial={split("column")} />);
    expect(sep().getAttribute("aria-orientation")).toBe("horizontal");
    fireEvent.keyDown(sep(), { key: "ArrowLeft" });
    fireEvent.keyDown(sep(), { key: "ArrowRight" });
    expect(now()).toBe(50);
    fireEvent.keyDown(sep(), { key: "ArrowUp" });
    expect(now()).toBe(48);
    fireEvent.keyDown(sep(), { key: "ArrowDown" });
    fireEvent.keyDown(sep(), { key: "ArrowDown" });
    expect(now()).toBe(52);
  });

  it("leaves ↑ ↓ alone on a vertical divider", () => {
    render(<Harness initial={split("row")} />);
    fireEvent.keyDown(sep(), { key: "ArrowUp" });
    fireEvent.keyDown(sep(), { key: "ArrowDown" });
    expect(now()).toBe(50);
  });
});

describe("PaneDividers pointer", () => {
  it("a drag of 100 px in a 1000 px box moves the divider 10 %", async () => {
    render(<Harness initial={split("row")} />);
    pointer("pointerDown", sep(), 500, 100);
    pointer("pointerMove", sep(), 600, 100);
    pointer("pointerUp", sep(), 600, 100);
    await waitFor(() => expect(now()).toBe(60));
  });

  it("a drag past the minimum stops at it", async () => {
    render(<Harness initial={split("row")} />);
    pointer("pointerDown", sep(), 500, 100);
    pointer("pointerMove", sep(), 5000, 100);
    pointer("pointerUp", sep(), 5000, 100);
    await waitFor(() => expect(now()).toBe(76));
  });
});
