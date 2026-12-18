// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { SpendChart } from "./SpendChart";

// jsdom has no ResizeObserver and lays nothing out: the chart keeps its
// initialDimension, as recharts does there.
afterEach(cleanup);

const shown = (data: object) => ({ id: "s1", component: "spend", v: 1, at: "2026-12-17T10:00:00Z", source: "orch" as const, data });
const two = {
  days: 3,
  from: "2026-12-15",
  to: "2026-12-17",
  totals: { claude: 1.75, "<b>codex</b>": 0.3 },
  daily: [
    { day: "2026-12-15", by_backend: { claude: 0.75, "<b>codex</b>": 0.1 } },
    { day: "2026-12-16", by_backend: {} },
    { day: "2026-12-17", by_backend: { claude: 1, "<b>codex</b>": 0.2 } },
  ],
};
const draw = (data: object = two) => render(<SpendChart shown={shown(data)} />);

describe("SpendChart", () => {
  it("writes each provider's total in the legend", () => {
    draw();
    const legend = screen.getByRole("list", { name: /Total/ });
    expect(within(legend).getByText("claude")).toBeTruthy();
    expect(within(legend).getByText("$1.75")).toBeTruthy();
    expect(within(legend).getByText("$0.30")).toBeTruthy();
    expect(screen.getByText(/Total \$2\.05/)).toBeTruthy();
  });

  it("provider names are text, never markup", () => {
    const { container } = draw();
    expect(container.querySelector("b")).toBeNull();
    expect(screen.getAllByText("<b>codex</b>").length).toBeGreaterThan(0);
  });

  it("the table toggle is in tab order and shows one row per day with each provider's cost", () => {
    draw();
    const toggle = screen.getByRole("button", { name: "Show as table" });
    expect(toggle.tabIndex).toBeGreaterThanOrEqual(0);
    toggle.focus();
    expect(document.activeElement).toBe(toggle);
    fireEvent.click(toggle);
    const table = screen.getByRole("table", { name: "Spend per day and provider, Dec 15 – Dec 17" });
    const rows = within(table).getAllByRole("row");
    expect(rows).toHaveLength(1 + 3); // header + one per day
    expect(within(rows[0]).getByText("claude")).toBeTruthy();
    expect(within(rows[0]).getByText("<b>codex</b>")).toBeTruthy();
    expect(within(rows[1]).getByText("$0.75")).toBeTruthy();
    expect(within(rows[1]).getByText("$0.10")).toBeTruthy();
    expect(within(rows[2]).getAllByText("$0.00").length).toBeGreaterThan(0);
    expect(within(rows[3]).getByText("$1.00")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Show as chart" }).getAttribute("aria-pressed")).toBe("true");
  });

  it("each bar carries its day, provider and cost in its accessible name", () => {
    draw();
    expect(screen.getByRole("img", { name: "Dec 15, claude: $0.75" })).toBeTruthy();
    expect(screen.getByRole("img", { name: "Dec 17, <b>codex</b>: $0.20" })).toBeTruthy();
  });

  it("an all-empty period says no spend was recorded, not an empty chart", () => {
    draw({
      days: 14,
      from: "2026-12-04",
      to: "2026-12-17",
      totals: {},
      daily: Array.from({ length: 14 }, (_, i) => ({ day: `2026-12-${String(4 + i).padStart(2, "0")}`, by_backend: {} })),
    });
    expect(screen.getByText("No spend recorded in the last 14 days")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Show as table" })).toBeNull();
  });
});
