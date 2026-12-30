// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Rail, type RailProps } from "./Rail";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const advance = (ms: number) => act(() => void vi.advanceTimersByTime(ms));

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

  it("Settings calls onSettings", () => {
    const p = mount();
    fireEvent.click(screen.getByRole("button", { name: /^Settings/ }));
    expect(p.onSettings).toHaveBeenCalledTimes(1);
  });

  it("six buttons, each with an accessible name", () => {
    mount();
    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(6);
    for (const b of buttons) expect(b.getAttribute("aria-label")).toBeTruthy();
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

  it("hovering Tasks shows no tooltip at 299 ms and a role=tooltip reading Tasks with a ⇧⌘T kbd at 300 ms", () => {
    vi.useFakeTimers();
    mount();
    fireEvent.pointerEnter(screen.getByRole("button", { name: "Tasks" }));
    advance(299);
    expect(screen.queryByRole("tooltip")).toBeNull();
    advance(1);
    const tip = screen.getByRole("tooltip");
    expect(tip.textContent).toContain("Tasks");
    expect(tip.querySelector("kbd")?.textContent).toBe("⇧⌘T");
  });

  it("the Agents tooltip says Agents and carries no kbd", () => {
    vi.useFakeTimers();
    mount();
    fireEvent.pointerEnter(screen.getByRole("button", { name: "Agents" }));
    advance(300);
    const tip = screen.getByRole("tooltip");
    expect(tip.textContent).toBe("Agents");
    expect(tip.querySelector("kbd")).toBeNull();
  });

  it("focusing Settings with the keyboard shows its tooltip at once, with a ⌘, kbd, and aria-describedby points at it", () => {
    vi.useFakeTimers();
    mount();
    const b = screen.getByRole("button", { name: "Settings" });
    expect(b.hasAttribute("aria-describedby")).toBe(false);
    act(() => b.focus());
    const tip = screen.getByRole("tooltip");
    expect(tip.textContent).toContain("Settings");
    expect(tip.querySelector("kbd")?.textContent).toBe("⌘,");
    expect(tip.id).not.toBe("");
    expect(b.getAttribute("aria-describedby")).toBe(tip.id);
  });

  it("a focus that follows a mouse press shows no tooltip", () => {
    vi.useFakeTimers();
    mount();
    const b = screen.getByRole("button", { name: "Settings" });
    fireEvent.pointerDown(b);
    act(() => b.focus());
    expect(screen.queryByRole("tooltip")).toBeNull();
  });

  it("the tooltip hides on pointer leave, on blur and on Escape", () => {
    vi.useFakeTimers();
    mount();
    const tasks = screen.getByRole("button", { name: "Tasks" });
    fireEvent.pointerEnter(tasks);
    advance(300);
    expect(screen.getByRole("tooltip")).toBeTruthy();
    fireEvent.pointerLeave(tasks);
    expect(screen.queryByRole("tooltip")).toBeNull();

    const settings = screen.getByRole("button", { name: "Settings" });
    act(() => settings.focus());
    expect(screen.getByRole("tooltip")).toBeTruthy();
    act(() => settings.blur());
    expect(screen.queryByRole("tooltip")).toBeNull();

    act(() => settings.focus());
    expect(screen.getByRole("tooltip")).toBeTruthy();
    fireEvent.keyDown(settings, { key: "Escape" });
    expect(screen.queryByRole("tooltip")).toBeNull();
  });

  it("a click hides the tooltip, and a pointer that left before 300 ms shows none", () => {
    vi.useFakeTimers();
    mount();
    const tasks = screen.getByRole("button", { name: "Tasks" });
    fireEvent.pointerEnter(tasks);
    advance(300);
    fireEvent.click(tasks);
    expect(screen.queryByRole("tooltip")).toBeNull();

    const quality = screen.getByRole("button", { name: "Quality" });
    fireEvent.pointerEnter(quality);
    advance(100);
    fireEvent.pointerLeave(quality);
    advance(500);
    expect(screen.queryByRole("tooltip")).toBeNull();
  });

  it("no rail button has a title attribute", () => {
    mount();
    for (const b of screen.getAllByRole("button")) expect(b.hasAttribute("title")).toBe(false);
  });

  it("with panelShown true Projects is pressed, named Hide projects panel and highlighted, with a ⌘B tooltip; a click toggles", () => {
    vi.useFakeTimers();
    const p = mount({ panelShown: true });
    const b = screen.getByRole("button", { name: "Hide projects panel" });
    expect(b.getAttribute("aria-pressed")).toBe("true");
    expect(b.classList.contains("bg-accent")).toBe(true);
    act(() => b.focus());
    const tip = screen.getByRole("tooltip");
    expect(tip.textContent).toContain("Hide projects panel");
    expect(tip.querySelector("kbd")?.textContent).toBe("⌘B");
    fireEvent.click(b);
    expect(p.onTogglePanel).toHaveBeenCalledTimes(1);
  });

  it("with panelShown false Projects is not pressed, named Show projects panel and not highlighted; a click toggles", () => {
    const p = mount({ panelShown: false });
    const b = screen.getByRole("button", { name: "Show projects panel" });
    expect(b.getAttribute("aria-pressed")).toBe("false");
    expect(b.classList.contains("bg-accent")).toBe(false);
    fireEvent.click(b);
    expect(p.onTogglePanel).toHaveBeenCalledTimes(1);
  });

  // jsdom loads no Tailwind, so spacing is read off the classes that produce it.
  it("the views group has an 8px row gap (gap-2) and every rail button is 36 by 36 (size-9)", () => {
    mount();
    const group = screen.getByRole("button", { name: "Tasks" }).parentElement;
    expect(group?.classList.contains("gap-2")).toBe(true);
    for (const b of screen.getAllByRole("button")) expect(b.classList.contains("size-9")).toBe(true);
  });

  it("a horizontal separator sits between Skills and Settings", () => {
    mount();
    const sep = screen.getByRole("separator");
    expect(sep.getAttribute("aria-orientation")).toBe("horizontal");
    const skills = screen.getByRole("button", { name: "Skills" });
    const settings = screen.getByRole("button", { name: "Settings" });
    expect(skills.compareDocumentPosition(sep) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(sep.compareDocumentPosition(settings) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

// Of two colour classes on one element the stylesheet's order decides, not the
// string's: each state says its own, once.
describe("Rail colours", () => {
  const colours = (e: Element) => e.getAttribute("class")!.split(/\s+/).filter((c) => /^text-(fg|muted-fg|white|accent(-soft)?)(\/\d+)?$/.test(c));

  it("gives every button one text colour: white for the current one and the open panel, muted otherwise", () => {
    mount({ view: "quality", panelShown: true });
    for (const b of screen.getAllByRole("button")) {
      const on = b.getAttribute("aria-current") === "page" || b.getAttribute("aria-pressed") === "true";
      expect(colours(b), b.getAttribute("aria-label")!).toEqual([on ? "text-fg" : "text-muted-fg"]);
    }
  });
});
