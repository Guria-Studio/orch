// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { RefreshButton } from "./RefreshButton";

afterEach(cleanup);

describe("RefreshButton", () => {
  it("calls onRefresh on a click", () => {
    const onRefresh = vi.fn();
    render(<RefreshButton onRefresh={onRefresh} busy={false} />);
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it("is disabled and aria-busy while busy", () => {
    const onRefresh = vi.fn();
    render(<RefreshButton onRefresh={onRefresh} busy />);
    const b = screen.getByRole("button", { name: "Refresh" }) as HTMLButtonElement;
    expect(b.disabled).toBe(true);
    expect(b.getAttribute("aria-busy")).toBe("true");
    fireEvent.click(b);
    expect(onRefresh).not.toHaveBeenCalled();
  });
});
