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

  it("six buttons, each with an accessible name", () => {
    mount();
    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(6);
    for (const b of buttons) expect(b.getAttribute("aria-label")).toBeTruthy();
  });

  it("the Tasks tooltip names ⇧⌘T and the Projects one ⌘B", () => {
    mount();
    expect(screen.getByRole("button", { name: "Tasks" }).getAttribute("title")).toContain("⇧⌘T");
    expect(screen.getByRole("button", { name: "Projects" }).getAttribute("title")).toContain("⌘B");
  });

  it("the Agents tooltip says Agents", () => {
    mount();
    expect(screen.getByRole("button", { name: "Agents" }).getAttribute("title")).toBe("Agents");
  });

  it("only the button of the current view has aria-current=page", () => {
    mount({ view: "quality" });
    const current = screen.getAllByRole("button").filter((b) => b.getAttribute("aria-current") === "page");
    expect(current).toHaveLength(1);
    expect(current[0].getAttribute("aria-label")).toBe("Quality");
  });

  it("no button is current when view is null", () => {
    mount({ view: null });
    expect(screen.getAllByRole("button").filter((b) => b.hasAttribute("aria-current"))).toHaveLength(0);
  });

  it("Projects' aria-pressed follows panelShown and a click calls onTogglePanel", () => {
    const p = mount({ panelShown: false });
    const b = screen.getByRole("button", { name: "Projects" });
    expect(b.getAttribute("aria-pressed")).toBe("false");
    fireEvent.click(b);
    expect(p.onTogglePanel).toHaveBeenCalledTimes(1);
  });

  it("Settings is last and calls onSettings", () => {
    const p = mount();
    const buttons = screen.getAllByRole("button");
    const last = buttons[buttons.length - 1];
    expect(last.getAttribute("aria-label")).toBe("Settings");
    fireEvent.click(last);
    expect(p.onSettings).toHaveBeenCalledTimes(1);
  });

  it("the drag cell holds no button", () => {
    mount();
    const drag = document.querySelector(".drag");
    expect(drag).not.toBeNull();
    expect(drag?.querySelector("button")).toBeNull();
  });

  it("the rail still renders every button with panelShown false", () => {
    mount({ panelShown: false });
    expect(screen.getAllByRole("button")).toHaveLength(6);
  });
});
