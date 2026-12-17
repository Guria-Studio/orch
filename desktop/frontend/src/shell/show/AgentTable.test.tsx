// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { AgentTable } from "./AgentTable";

afterEach(cleanup);

const shown = (data: object) => ({ id: "s1", component: "table", v: 1, at: "2026-12-17T10:00:00Z", source: "agent" as const, data });
const ten = {
  title: "Flaky tests",
  columns: ["test", "runs", "fails"],
  rows: Array.from({ length: 10 }, (_, i) => [`Test${String.fromCharCode(74 - i)}`, String(10 - i), String((i * 7) % 10)]),
};
const draw = (data: object = ten) => render(<AgentTable shown={shown(data)} />);

describe("AgentTable", () => {
  it("a three-column, ten-row table renders every cell", () => {
    draw();
    const table = screen.getByRole("table", { name: "Flaky tests" });
    const rows = within(table).getAllByRole("row");
    expect(rows).toHaveLength(1 + 10);
    for (const r of ten.rows) for (const cell of r) expect(within(table).getAllByText(cell).length).toBeGreaterThan(0);
    for (const c of ten.columns) expect(within(rows[0]).getByText(c)).toBeTruthy();
  });

  it("sorting by the second column orders the rows and sets aria-sort", () => {
    draw();
    const header = () => screen.getAllByRole("columnheader")[1];
    expect(header().getAttribute("aria-sort")).toBe("none");
    fireEvent.click(within(header()).getByRole("button"));
    expect(header().getAttribute("aria-sort")).toBe("ascending");
    const runs = () => screen.getAllByRole("row").slice(1).map((r) => within(r).getAllByRole("cell")[1].textContent);
    expect(runs()).toEqual(["1", "2", "3", "4", "5", "6", "7", "8", "9", "10"]);
    fireEvent.click(within(header()).getByRole("button"));
    expect(header().getAttribute("aria-sort")).toBe("descending");
    expect(runs()[0]).toBe("10");
  });

  it("a cell of markup is text; nothing loads (NFR-1)", () => {
    const { container } = draw({ columns: ["a", "b"], rows: [["<img src=x onerror=alert(1)>", "[x](javascript:alert(1))"]] });
    expect(screen.getByText("<img src=x onerror=alert(1)>")).toBeTruthy();
    expect(screen.getByText("[x](javascript:alert(1))")).toBeTruthy();
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("a")).toBeNull();
  });

  it("rows have no activate action", () => {
    draw();
    for (const r of screen.getAllByRole("row").slice(1)) {
      expect(r.getAttribute("tabindex")).toBeNull();
      expect(r.className).not.toContain("cursor-pointer");
    }
  });

  it("without a title it takes the default name; with no rows it says so", () => {
    draw({ columns: ["a"], rows: [] });
    expect(screen.getByRole("table", { name: "Table" })).toBeTruthy();
    expect(screen.getByText("No rows")).toBeTruthy();
  });
});
