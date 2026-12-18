// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { AgentChart } from "./AgentChart";

// jsdom has no ResizeObserver and lays nothing out: the chart keeps its
// initialDimension, as recharts does there.
afterEach(cleanup);

const shown = (data: object) => ({ id: "s1", component: "chart", v: 1, at: "2026-12-17T10:00:00Z", source: "agent" as const, data });
const bars = {
  kind: "bar",
  title: "Test runs",
  labels: ["mon", "tue", "wed", "thu", "fri"],
  series: [
    { name: "passed", values: [10, 12, 9, 14, 11] },
    { name: "failed", values: [1, 0, 2, 0, 3] },
  ],
};
const draw = (data: object = bars) => render(<AgentChart shown={shown(data)} />);

describe("AgentChart", () => {
  it("a two-series bar chart names both series in its legend", () => {
    const { container } = draw();
    const legend = screen.getByRole("list", { name: "Test runs" });
    expect(within(legend).getByText("passed")).toBeTruthy();
    expect(within(legend).getByText("failed")).toBeTruthy();
    expect(container.querySelector(".recharts-bar")).toBeTruthy();
    expect(container.querySelector(".recharts-line")).toBeNull();
  });

  it("each point carries its label, series and value in its accessible name", () => {
    draw();
    expect(screen.getByRole("img", { name: "tue, passed: 12" })).toBeTruthy();
    expect(screen.getByRole("img", { name: "fri, failed: 3" })).toBeTruthy();
  });

  it("kind line draws a line chart, its points named", () => {
    const { container } = draw({ ...bars, kind: "line" });
    expect(container.querySelector(".recharts-line")).toBeTruthy();
    expect(container.querySelector(".recharts-bar")).toBeNull();
    expect(screen.getByRole("img", { name: "wed, failed: 2" })).toBeTruthy();
  });

  it("the table toggle is reachable with Tab and shows one row per label", () => {
    draw();
    const toggle = screen.getByRole("button", { name: "Show as table" });
    expect(toggle.tabIndex).toBeGreaterThanOrEqual(0);
    toggle.focus();
    expect(document.activeElement).toBe(toggle);
    fireEvent.click(toggle);
    const table = screen.getByRole("table", { name: "Test runs, as a table" });
    const rows = within(table).getAllByRole("row");
    expect(rows).toHaveLength(1 + 5); // header + one per label
    expect(within(rows[0]).getByText("passed")).toBeTruthy();
    expect(within(rows[0]).getByText("failed")).toBeTruthy();
    expect(within(rows[2]).getByText("tue")).toBeTruthy();
    expect(within(rows[2]).getByText("12")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Show as chart" }).getAttribute("aria-pressed")).toBe("true");
  });

  it("a series name like a markdown link is text, and no link exists (NFR-1)", () => {
    const { container } = draw({ ...bars, series: [{ name: "[x](javascript:alert(1))", values: [1, 2, 3, 4, 5] }] });
    expect(screen.getAllByText("[x](javascript:alert(1))").length).toBeGreaterThan(0);
    expect(container.querySelector("a")).toBeNull();
    expect(container.querySelector("[href]")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show as table" }));
    expect(container.querySelector("a")).toBeNull();
  });

  it("labels and the title with markup are text; nothing loads (NFR-1)", () => {
    const { container } = draw({ ...bars, title: "<img src=x onerror=alert(1)>", labels: ["<script>alert(1)</script>", "b", "c", "d", "e"] });
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("script")).toBeNull();
    expect(screen.getByRole("list", { name: "<img src=x onerror=alert(1)>" })).toBeTruthy();
  });

  it("a huge value and a gap are written, not dropped or thrown", () => {
    draw({ kind: "bar", labels: ["a", "b"], series: [{ name: "s", values: [1e300, null] }] });
    expect(screen.getByRole("img", { name: /^a, s: 1(,|\.)?0{3}/ })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show as table" }));
    expect(screen.getByRole("table", { name: "Chart, as a table" })).toBeTruthy();
    expect(screen.getByText("—")).toBeTruthy();
  });
});
