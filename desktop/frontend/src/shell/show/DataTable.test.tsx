// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { DataTable, type DataColumn } from "./DataTable";

afterEach(cleanup);

type Row = { id: string; name: string; n: number };
const rows: Row[] = [
  { id: "a", name: "beta", n: 2 },
  { id: "b", name: "alpha", n: 10 },
  { id: "c", name: "gamma", n: 1 },
];
const columns: DataColumn<Row>[] = [
  { id: "name", header: "Name", value: (r) => r.name },
  { id: "n", header: "N", value: (r) => r.n },
];
const names = () => screen.getAllByRole("row").slice(1).map((r) => within(r).getAllByRole("cell")[0].textContent);

describe("DataTable", () => {
  it("sorts by a column ascending, then descending, and says so with aria-sort", () => {
    render(<DataTable label="things" columns={columns} rows={rows} rowKey={(r) => r.id} />);
    expect(names()).toEqual(["beta", "alpha", "gamma"]); // as given
    const header = () => screen.getByRole("columnheader", { name: "N" });
    expect(header().getAttribute("aria-sort")).toBe("none");
    fireEvent.click(within(header()).getByRole("button"));
    expect(header().getAttribute("aria-sort")).toBe("ascending");
    expect(names()).toEqual(["gamma", "beta", "alpha"]);
    fireEvent.click(within(header()).getByRole("button"));
    expect(header().getAttribute("aria-sort")).toBe("descending");
    expect(names()).toEqual(["alpha", "beta", "gamma"]);
  });

  it("activates a focused row with Enter", () => {
    const activate = vi.fn();
    render(<DataTable label="things" columns={columns} rows={rows} rowKey={(r) => r.id} onActivate={activate} activateLabel={(r) => `Open ${r.id}`} />);
    const row = screen.getByRole("row", { name: "Open b" });
    expect(row.tabIndex).toBe(0);
    row.focus();
    fireEvent.keyDown(row, { key: "Enter" });
    expect(activate).toHaveBeenCalledWith(rows[1]);
  });

  it("does not activate a row while activation is disabled, and says why", () => {
    const activate = vi.fn();
    render(<DataTable label="things" columns={columns} rows={rows} rowKey={(r) => r.id} onActivate={activate} activateLabel={(r) => `Open ${r.id}`} disabledReason="the server is offline" />);
    const row = screen.getByRole("row", { name: "Open a" });
    expect(row.getAttribute("aria-disabled")).toBe("true");
    fireEvent.keyDown(row, { key: "Enter" });
    fireEvent.click(row);
    expect(activate).not.toHaveBeenCalled();
    expect(screen.getByText("the server is offline")).toBeTruthy();
  });

  it("renders agent text as text", () => {
    render(<DataTable label="things" columns={columns} rows={[{ id: "x", name: "<img src=x onerror=alert(1)>", n: 0 }, { id: "y", name: "[x](javascript:alert(1))", n: 0 }]} rowKey={(r) => r.id} />);
    expect(screen.getByText("<img src=x onerror=alert(1)>")).toBeTruthy();
    expect(screen.getByText("[x](javascript:alert(1))")).toBeTruthy();
    expect(document.querySelector("img")).toBeNull();
    expect(document.querySelector("a")).toBeNull();
  });
});
