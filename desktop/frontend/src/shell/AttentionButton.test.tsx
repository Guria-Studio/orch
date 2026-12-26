// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AttentionItem } from "../attention";
import { AttentionButton } from "./AttentionButton";

afterEach(cleanup);

const items: AttentionItem[] = [
  { projectBase: "alpha", projectName: "Alpha", projectRoot: "/p/alpha", taskId: "F1.T1", title: "Wire the thing", reason: "question", at: "2026-12-18T10:00:00Z", detail: "" },
  { projectBase: "beta", projectName: "Beta", projectRoot: "/p/beta", taskId: "F2.T3", title: "Fix the build", reason: "ci_failing", at: "2026-12-18T11:00:00Z", detail: "" },
];

function mount(list: AttentionItem[] = items) {
  const onOpenTask = vi.fn();
  render(<AttentionButton items={list} onOpenTask={onOpenTask} />);
  return onOpenTask;
}

describe("AttentionButton", () => {
  it("renders nothing without items", () => {
    mount([]);
    expect(screen.queryAllByRole("button")).toHaveLength(0);
  });

  it("names the count: 2 need you", () => {
    mount();
    expect(screen.getByRole("button", { name: "2 need you" })).toBeTruthy();
  });

  it("names a single task in the singular", () => {
    mount(items.slice(0, 1));
    expect(screen.getByRole("button", { name: "1 needs you" })).toBeTruthy();
  });

  it("a click opens the list with project, task id, title and reason", () => {
    mount();
    fireEvent.click(screen.getByRole("button", { name: "2 need you" }));
    expect(screen.getByText("Alpha · F1.T1")).toBeTruthy();
    expect(screen.getByText("Wire the thing")).toBeTruthy();
    expect(screen.getByText("Question pending")).toBeTruthy();
    expect(screen.getByText("Beta · F2.T3")).toBeTruthy();
    expect(screen.getByText("Fix the build")).toBeTruthy();
    expect(screen.getByText("CI failing")).toBeTruthy();
  });

  it("Enter on an item calls onOpenTask with its projectBase and task id and closes", () => {
    const onOpenTask = mount();
    fireEvent.click(screen.getByRole("button", { name: "2 need you" }));
    fireEvent.keyDown(screen.getByRole("button", { name: /Beta/ }), { key: "Enter" });
    expect(onOpenTask).toHaveBeenCalledTimes(1);
    expect(onOpenTask).toHaveBeenCalledWith("beta", "F2.T3");
    expect(screen.queryByText("Fix the build")).toBeNull();
  });

  it("Esc closes and focuses the dot", () => {
    mount();
    const dot = screen.getByRole("button", { name: "2 need you" });
    fireEvent.click(dot);
    expect(screen.getByText("Wire the thing")).toBeTruthy();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    expect(screen.queryByText("Wire the thing")).toBeNull();
    expect(document.activeElement).toBe(dot);
  });

  it("arrow keys move between items", () => {
    mount();
    fireEvent.click(screen.getByRole("button", { name: "2 need you" }));
    const first = screen.getByRole("button", { name: /Alpha/ });
    const second = screen.getByRole("button", { name: /Beta/ });
    expect(document.activeElement).toBe(first);
    fireEvent.keyDown(first, { key: "ArrowDown" });
    expect(document.activeElement).toBe(second);
    fireEvent.keyDown(second, { key: "ArrowUp" });
    expect(document.activeElement).toBe(first);
  });
});

describe("AttentionButton reasons and a died run", () => {
  const words = {
    run_died: "Run died",
    question: "Question pending",
    blocked: "Blocked",
    stalled: "Agent stalled",
    looping: "Agent looping",
    ci_failing: "CI failing",
    budget_wait: "Waiting for budget",
  } as const;
  const died: AttentionItem = { projectBase: "gamma", projectName: "Gamma", projectRoot: "/p/gamma", taskId: "", title: "", reason: "run_died", at: "", detail: "" };
  const open = () => fireEvent.click(screen.getByRole("button", { name: /need/ }));

  it.each(Object.entries(words))("%s has its words", (reason, text) => {
    mount([{ ...items[0], reason: reason as AttentionItem["reason"] }]);
    open();
    expect(screen.getByText(text)).toBeTruthy();
  });

  it("a died run shows the project alone and calls onOpenProject", () => {
    const onOpenTask = vi.fn();
    const onOpenProject = vi.fn();
    render(<AttentionButton items={[died]} onOpenTask={onOpenTask} onOpenProject={onOpenProject} />);
    open();
    expect(screen.getByText("Gamma")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Gamma/ }));
    expect(onOpenProject).toHaveBeenCalledWith("gamma");
    expect(onOpenTask).not.toHaveBeenCalled();
    expect(screen.queryByText("Run died")).toBeNull();
  });

  it("without onOpenProject a died run is plain text and the arrow keys skip it", () => {
    mount([items[0], died, items[1]]);
    open();
    expect(screen.getByText("Run died")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Gamma/ })).toBeNull();
    const first = screen.getByRole("button", { name: /Alpha/ });
    const last = screen.getByRole("button", { name: /Beta/ });
    fireEvent.keyDown(first, { key: "ArrowDown" });
    expect(document.activeElement).toBe(last);
    fireEvent.keyDown(last, { key: "ArrowDown" });
    expect(document.activeElement).toBe(first);
    fireEvent.keyDown(first, { key: "ArrowUp" });
    expect(document.activeElement).toBe(last);
  });

  it("focuses the first row that is a button when the died run comes first", () => {
    mount([died, items[0]]);
    open();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: /Alpha/ }));
  });
});

describe("AttentionButton with a cut list", () => {
  it("says there are more than it counts", () => {
    mount([{ ...items[0], more: true }]);
    const dot = screen.getByRole("button", { name: "1+ need you" });
    expect(dot.textContent).toBe("1+!");
  });
});

describe("AttentionButton with more rows than the window holds", () => {
  it("scrolls inside its own list, and the arrows do not move the page", () => {
    const scrolled = vi.fn(function (this: Element) {});
    Element.prototype.scrollIntoView = scrolled;
    const focus = vi.spyOn(HTMLElement.prototype, "focus");
    mount();
    fireEvent.click(screen.getByRole("button", { name: "2 need you" }));
    const list = screen.getByRole("group");
    expect(list.className).toContain("overflow-y-auto");
    expect(list.className).toMatch(/max-h-\[calc\(100vh-/);

    focus.mockClear();
    scrolled.mockClear();
    fireEvent.keyDown(screen.getByRole("button", { name: /Alpha/ }), { key: "ArrowDown" });
    expect(focus).toHaveBeenCalledWith({ preventScroll: true });
    expect(scrolled).toHaveBeenCalledWith({ block: "nearest" });
    expect(scrolled.mock.contexts[0]).toBe(screen.getByRole("button", { name: /Beta/ }));
    focus.mockRestore();
    delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView;
  });

  it("words a reason it does not know in neutral terms", () => {
    mount([{ ...items[0], reason: "other" }]);
    fireEvent.click(screen.getByRole("button", { name: "1 needs you" }));
    expect(screen.getByText("Needs attention")).toBeTruthy();
  });
});

describe("AttentionButton with paused servers", () => {
  const down = (detail: string): AttentionItem => ({ ...items[0], reason: "server_down", detail });

  it("shows one row per server, each with its reason in words", () => {
    const errors = vi.spyOn(console, "error");
    mount([down("http://a:1 (down): pi/a"), down("http://b:1 (failing): pi/b")]);
    fireEvent.click(screen.getByRole("button", { name: "2 need you" }));
    expect(screen.getAllByText("Model server not available")).toHaveLength(2);
    expect(screen.getByText("http://a:1 (is not answering): pi/a")).toBeTruthy();
    expect(screen.getByText("http://b:1 (keeps failing): pi/b")).toBeTruthy();
    expect(errors).not.toHaveBeenCalled(); // one task, one reason: still two keys
    errors.mockRestore();
  });
});
