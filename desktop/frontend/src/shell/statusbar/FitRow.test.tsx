// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { FitRow } from "./FitRow";

// jsdom has no layout: the widths are what each element says it is.
const natural: Record<string, number> = { running: 100, spend: 100, projects: 80, quota: 150, "quota-compact": 60, more: 30 };
let rowWidth = 0;
let observers: (() => void)[] = [];

beforeEach(() => {
  observers = [];
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(cb: () => void) {
        observers.push(cb);
      }
      observe() {}
      disconnect() {}
    },
  );
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    const width = this.hasAttribute("data-fit-row") ? rowWidth : (natural[this.dataset.fit ?? ""] ?? 0);
    return { width, height: 24, top: 0, left: 0, right: width, bottom: 24, x: 0, y: 0, toJSON: () => ({}) } as DOMRect;
  });
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

// What the user sees: the measuring row draws every item once more, invisibly.
const seen = (text: string) => screen.queryAllByText(text, { ignore: "[data-fit-measure] *, script, style" }).length > 0;

function row(onSpend = vi.fn()) {
  const view = render(
    <FitRow
      items={{
        running: <span>3 running</span>,
        spend: (
          <button type="button" onClick={onSpend}>
            Spend $4
          </button>
        ),
        projects: <span>2 projects</span>,
      }}
    />,
  );
  return { ...view, onSpend };
}

describe("FitRow", () => {
  it("shows every item and no More button when the row is wide enough", () => {
    rowWidth = 1000;
    row();
    expect(seen("3 running")).toBe(true);
    expect(screen.getByRole("button", { name: "Spend $4" })).toBeTruthy();
    expect(seen("2 projects")).toBe(true);
    expect(screen.queryByRole("button", { name: "More" })).toBeNull();
  });

  it("shows More on a narrow row and lists the hidden items in its menu", () => {
    rowWidth = 250; // 100 + 100 + 80 + gaps does not fit; running + More does
    row();
    expect(seen("3 running")).toBe(true);
    expect(seen("2 projects")).toBe(false);
    expect(screen.queryByRole("button", { name: "Spend $4" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "More" }));
    const menu = screen.getByRole("group", { name: "More" });
    expect(menu.textContent).toContain("Spend $4");
    expect(menu.textContent).toContain("2 projects");
  });

  it("calls an item's action when it is activated in the menu", () => {
    rowWidth = 250;
    const { onSpend } = row();
    fireEvent.click(screen.getByRole("button", { name: "More" }));
    fireEvent.click(screen.getByRole("button", { name: "Spend $4" }));
    expect(onSpend).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("group", { name: "More" })).toBeNull();
  });

  it("closes the menu on Escape and puts the focus back on More", () => {
    rowWidth = 250;
    row();
    const more = screen.getByRole("button", { name: "More" });
    fireEvent.click(more);
    expect(screen.getByRole("group", { name: "More" })).toBeTruthy();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    expect(screen.queryByRole("group", { name: "More" })).toBeNull();
    expect(document.activeElement).toBe(more);
  });

  it("re-reads the widths when the footer is resized", () => {
    rowWidth = 250;
    row();
    expect(screen.getByRole("button", { name: "More" })).toBeTruthy();
    rowWidth = 1000;
    act(() => observers.forEach((cb) => cb()));
    expect(screen.queryByRole("button", { name: "More" })).toBeNull();
    expect(seen("2 projects")).toBe(true);
  });

  it("keeps a measuring row that is aria-hidden and has nothing to tab to", () => {
    rowWidth = 1000;
    const { container } = row();
    const measuring = container.querySelector<HTMLElement>("[data-fit-measure]")!;
    expect(measuring.getAttribute("aria-hidden")).toBe("true");
    expect(measuring.style.visibility).toBe("hidden");
    const focusable = measuring.querySelectorAll<HTMLElement>("a[href], button, input, select, textarea, [tabindex]");
    expect(focusable.length).toBeGreaterThan(0); // the Spend button is in there, once more
    focusable.forEach((el) => expect(el.getAttribute("tabindex")).toBe("-1"));
  });

  it("compacts the quota item before hiding anything above it", () => {
    rowWidth = 200; // running 100 + quota 150 + gap does not fit; running + compact 60 + gap does
    render(<FitRow items={{ running: <span>3 running</span>, quota: <span>Codex 40% 5h · 12% wk</span> }} quotaCompact={<span>Codex 40%</span>} />);
    expect(seen("Codex 40%")).toBe(true);
    expect(seen("Codex 40% 5h · 12% wk")).toBe(false);
    expect(screen.queryByRole("button", { name: "More" })).toBeNull();
  });
});
