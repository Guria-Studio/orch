// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Rail, type RailProps } from "./Rail";

afterEach(cleanup);

function mount(over: Partial<RailProps> = {}) {
  const props: RailProps = { view: null, panelShown: true, onTogglePanel: vi.fn(), onView: vi.fn(), onSettings: vi.fn(), attention: [], onOpenTask: vi.fn(), ...over };
  render(<Rail {...props} />);
  return props;
}

describe("Rail", () => {
  it("clicking Agents calls onView('agents')", () => {
    const p = mount();
    fireEvent.click(screen.getByRole("button", { name: "Agents" }));
    expect(p.onView).toHaveBeenCalledWith("agents");
  });

  it("clicking Quality calls onView('quality')", () => {
    const p = mount();
    fireEvent.click(screen.getByRole("button", { name: "Quality" }));
    expect(p.onView).toHaveBeenCalledWith("quality");
  });

  it("clicking Projects calls onTogglePanel", () => {
    const p = mount();
    const b = screen.getByRole("button", { name: "Projects" });
    expect(b.getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(b);
    expect(p.onTogglePanel).toHaveBeenCalledTimes(1);
  });

  it("Settings calls onSettings", () => {
    const p = mount();
    fireEvent.click(screen.getByRole("button", { name: /^Settings/ }));
    expect(p.onSettings).toHaveBeenCalledTimes(1);
  });

  it("the rail renders with panelShown false", () => {
    mount({ panelShown: false });
    expect(screen.getByRole("button", { name: "Projects" }).getAttribute("aria-pressed")).toBe("false");
  });
});
