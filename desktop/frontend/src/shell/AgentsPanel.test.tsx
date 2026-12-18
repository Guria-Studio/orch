// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AgentsPanel } from "./AgentsPanel";

afterEach(cleanup);

function mount(working: number, waiting: number) {
  const onOpen = vi.fn();
  const { container } = render(<AgentsPanel counters={{ working, waiting }} onOpen={onOpen} />);
  return { onOpen, container };
}

describe("AgentsPanel", () => {
  it("shows 3 working and 1 waiting with their shapes", () => {
    const { container } = mount(3, 1);
    expect(screen.getByText("3 working")).toBeTruthy();
    expect(screen.getByText("1 waiting")).toBeTruthy();
    expect(container.querySelectorAll("circle")).toHaveLength(1);
    expect(container.querySelectorAll("polygon")).toHaveLength(1);
  });

  it("hides a counter at zero", () => {
    mount(2, 0);
    expect(screen.getByText("2 working")).toBeTruthy();
    expect(screen.queryByText(/waiting/)).toBeNull();
  });

  it("both at zero say no agents are running", () => {
    mount(0, 0);
    expect(screen.getByText("No agents running")).toBeTruthy();
    expect(screen.queryByText(/working/)).toBeNull();
  });

  it("a click calls onOpen", () => {
    const { onOpen } = mount(1, 1);
    fireEvent.click(screen.getByRole("button"));
    expect(onOpen).toHaveBeenCalledTimes(1);
  });

  it("the accessible name states both counts", () => {
    mount(3, 1);
    expect(screen.getByRole("button", { name: "Agents: 3 working, 1 waiting" })).toBeTruthy();
  });
});
