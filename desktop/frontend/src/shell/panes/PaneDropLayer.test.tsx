// @vitest-environment jsdom
import { cleanup, createEvent, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { open, splitAt, EMPTY, leaves, type Layout } from "../../paneTree";
import type { Tab } from "../../tabs";
import { TAB_DRAG } from "../TabBar";
import { PaneDropLayer } from "./PaneDropLayer";

// A middle of 1000 × 1000 px with two panes side by side: the left holds B and C,
// the right holds A alone. jsdom has no layout, so the layer's box is stubbed.

const file = (path: string): Tab => ({ kind: "file", root: "/p", path });
const blank: Tab = { kind: "browser", id: "blank", url: "" };
const A = "file:/p:a";
const C = "file:/p:c";

function layout(): { l: Layout; left: string; right: string } {
  let l = EMPTY;
  for (const p of ["b", "c", "a"]) l = open(l, file(p));
  l = splitAt(l, "p0", "right", A, blank);
  const [left, right] = leaves(l).map((x) => x.id);
  return { l, left, right };
}

beforeEach(() => {
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, right: 1000, bottom: 1000, width: 1000, height: 1000, x: 0, y: 0, toJSON: () => ({}) });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const layer = () => screen.getByTestId("pane-drop-layer");
const preview = () => screen.queryByTestId("pane-drop-preview");

/** A drag event at (x, y) carrying a tab; jsdom's events have no coordinates, so they are set by hand. */
function drag(type: "dragOver" | "drop", x: number, y: number) {
  const dataTransfer = { types: [TAB_DRAG], dropEffect: "" };
  const ev = createEvent[type](layer(), { dataTransfer });
  Object.defineProperty(ev, "clientX", { value: x });
  Object.defineProperty(ev, "clientY", { value: y });
  fireEvent(layer(), ev);
  return dataTransfer;
}

describe("PaneDropLayer", () => {
  it("renders nothing when no tab is dragged", () => {
    const { l } = layout();
    render(<PaneDropLayer layout={l} draggingTab={null} onDropTab={() => {}} />);
    expect(screen.queryByTestId("pane-drop-layer")).toBeNull();
  });

  it("over a pane's lower edge it previews its lower half and announces it", () => {
    const { l } = layout();
    render(<PaneDropLayer layout={l} draggingTab={A} onDropTab={() => {}} />);
    const dt = drag("dragOver", 250, 990);
    expect(dt.dropEffect).toBe("move");
    expect(preview()?.style).toMatchObject({ left: "0%", top: "50%", width: "50%", height: "50%" });
    expect(screen.getByText("Split Left pane to the bottom")).toBeTruthy();
  });

  it("dropping calls onDropTab(leaf, zone)", () => {
    const { l, left } = layout();
    const onDropTab = vi.fn();
    render(<PaneDropLayer layout={l} draggingTab={A} onDropTab={onDropTab} />);
    drag("dragOver", 250, 990);
    drag("drop", 250, 990);
    expect(onDropTab).toHaveBeenCalledWith(left, "bottom");
    expect(screen.queryByTestId("pane-drop-layer")).toBeNull();
  });

  it("the centre of another pane previews the whole pane", () => {
    const { l, left } = layout();
    const onDropTab = vi.fn();
    render(<PaneDropLayer layout={l} draggingTab={A} onDropTab={onDropTab} />);
    drag("dragOver", 250, 500);
    expect(preview()?.style).toMatchObject({ left: "0%", top: "0%", width: "50%", height: "100%" });
    drag("drop", 250, 500);
    expect(onDropTab).toHaveBeenCalledWith(left, "center");
  });

  it("over the tab's own single-tab pane: no preview, no call, dropEffect none", () => {
    const { l } = layout();
    const onDropTab = vi.fn();
    render(<PaneDropLayer layout={l} draggingTab={A} onDropTab={onDropTab} />);
    for (const [x, y] of [[750, 990], [750, 500], [990, 500]]) {
      expect(drag("dragOver", x, y).dropEffect).toBe("none");
      expect(preview()).toBeNull();
      drag("drop", x, y);
    }
    expect(onDropTab).not.toHaveBeenCalled();
  });

  it("over its own pane with two tabs the edges preview and the centre does not", () => {
    const { l, left } = layout();
    const onDropTab = vi.fn();
    render(<PaneDropLayer layout={l} draggingTab={C} onDropTab={onDropTab} />);
    expect(drag("dragOver", 250, 990).dropEffect).toBe("move");
    expect(preview()?.style).toMatchObject({ top: "50%", height: "50%" });
    expect(drag("dragOver", 250, 500).dropEffect).toBe("none");
    expect(preview()).toBeNull();
    drag("drop", 250, 990);
    expect(onDropTab).toHaveBeenCalledWith(left, "bottom");
  });

  it("an edge that would leave a half under SPLIT_MIN draws nothing", () => {
    const { l } = layout(); // each pane is 500 px wide: a side split gives 250, and 240 is the least
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({ left: 0, top: 0, right: 900, bottom: 1000, width: 900, height: 1000, x: 0, y: 0, toJSON: () => ({}) });
    render(<PaneDropLayer layout={l} draggingTab={A} onDropTab={() => {}} />);
    expect(drag("dragOver", 5, 500).dropEffect).toBe("none"); // left pane 450 px: halves of 225
    expect(preview()).toBeNull();
    expect(drag("dragOver", 225, 990).dropEffect).toBe("move"); // bottom still splits: 1000 px high
  });

  it("the layer is gone after dragend", () => {
    const { l } = layout();
    render(<PaneDropLayer layout={l} draggingTab={A} onDropTab={() => {}} />);
    expect(screen.getByTestId("pane-drop-layer")).toBeTruthy();
    fireEvent.dragEnd(window);
    expect(screen.queryByTestId("pane-drop-layer")).toBeNull();
  });
});
