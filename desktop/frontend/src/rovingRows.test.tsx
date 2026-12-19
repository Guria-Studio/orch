// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useRef, useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useRovingRows } from "./rovingRows";

afterEach(cleanup);

const noop = () => {};

function Host({ id, folded = false, onToggle = noop, children }: { id: string; folded?: boolean; onToggle?: () => void; children?: React.ReactNode }) {
  return (
    <div>
      <div data-row={`host:${id}`} aria-expanded={!folded} tabIndex={-1}>
        <button data-row-toggle tabIndex={-1} onClick={onToggle}>
          {`toggle ${id}`}
        </button>
      </div>
      {!folded && children}
    </div>
  );
}

function Project({ id, active, extra }: { id: string; active?: string; extra?: boolean }) {
  const row = (key: string, expanded?: boolean) => (
    <div key={key} data-row={key} tabIndex={-1} aria-current={active === key ? "true" : undefined} aria-expanded={expanded} onClick={() => clicks(key)}>
      {key}
    </div>
  );
  return (
    <>
      {row(`project:${id}`, true)}
      {row(`checkout:${id}`)}
      {row(`wt:${id}:a`)}
      {row(`wt:${id}:b`)}
      {extra && row(`wt:${id}:c`)}
    </>
  );
}

const clicks = vi.fn();

function Tree({ active, foldedB = false, onToggleB = noop, extra }: { active?: string; foldedB?: boolean; onToggleB?: () => void; extra?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useRovingRows(ref);
  return (
    <div ref={ref}>
      <Host id="a">
        <Project id="a" active={active} extra={extra} />
      </Host>
      <Host id="b" folded={foldedB} onToggle={onToggleB}>
        <Project id="b" active={active} />
      </Host>
    </div>
  );
}

const row = (key: string) => document.querySelector<HTMLElement>(`[data-row="${key}"]`)!;
const tabStops = () => Array.from(document.querySelectorAll<HTMLElement>("[data-row]")).filter((r) => r.tabIndex === 0);

describe("useRovingRows", () => {
  it("keeps one tab stop: the aria-current row, else the first", () => {
    const { unmount } = render(<Tree />);
    expect(tabStops().map((r) => r.dataset.row)).toEqual(["host:a"]);
    unmount();
    render(<Tree active="wt:b:a" />);
    expect(tabStops().map((r) => r.dataset.row)).toEqual(["wt:b:a"]);
  });

  it("moves with the arrows across hosts and stops at the ends", () => {
    render(<Tree />);
    row("wt:a:b").focus();
    fireEvent.keyDown(row("wt:a:b"), { key: "ArrowDown" });
    expect(document.activeElement).toBe(row("host:b"));
    fireEvent.keyDown(row("host:b"), { key: "ArrowUp" });
    expect(document.activeElement).toBe(row("wt:a:b"));
    row("host:a").focus();
    fireEvent.keyDown(row("host:a"), { key: "ArrowUp" });
    expect(document.activeElement).toBe(row("host:a"));
    row("wt:b:b").focus();
    fireEvent.keyDown(row("wt:b:b"), { key: "ArrowDown" });
    expect(document.activeElement).toBe(row("wt:b:b"));
  });

  it("unfolds on → and folds on ← through the row's toggle", () => {
    const onToggleB = vi.fn();
    const { rerender } = render(<Tree foldedB onToggleB={onToggleB} />);
    row("host:b").focus();
    fireEvent.keyDown(row("host:b"), { key: "ArrowRight" });
    expect(onToggleB).toHaveBeenCalledTimes(1);
    rerender(<Tree onToggleB={onToggleB} />);
    fireEvent.keyDown(row("host:b"), { key: "ArrowLeft" });
    expect(onToggleB).toHaveBeenCalledTimes(2);
  });

  it("→ on an expanded row moves to the next row", () => {
    render(<Tree />);
    row("host:a").focus();
    fireEvent.keyDown(row("host:a"), { key: "ArrowRight" });
    expect(document.activeElement).toBe(row("project:a"));
  });

  it("← on a worktree row focuses its project row", () => {
    render(<Tree />);
    row("wt:b:b").focus();
    fireEvent.keyDown(row("wt:b:b"), { key: "ArrowLeft" });
    expect(document.activeElement).toBe(row("project:b"));
  });

  it("Enter clicks the focused row", () => {
    clicks.mockClear();
    render(<Tree />);
    row("wt:a:a").focus();
    fireEvent.keyDown(row("wt:a:a"), { key: "Enter" });
    expect(clicks).toHaveBeenCalledWith("wt:a:a");
  });

  it("Shift+F10 and the ContextMenu key dispatch one contextmenu on the row", () => {
    render(<Tree />);
    const r = row("wt:a:a");
    const seen = vi.fn();
    r.addEventListener("contextmenu", seen);
    r.focus();
    fireEvent.keyDown(r, { key: "F10", shiftKey: true });
    expect(seen).toHaveBeenCalledTimes(1);
    fireEvent.keyDown(r, { key: "ContextMenu" });
    expect(seen).toHaveBeenCalledTimes(2);
    fireEvent.keyDown(r, { key: "F10" });
    expect(seen).toHaveBeenCalledTimes(2);
  });

  it.each([
    ["b", false],
    ["k", false],
    ["o", false],
    ["p", false],
    ["f", true],
  ])("leaves ⌘%s to the window", (key, shiftKey) => {
    render(<Tree />);
    const onWindow = vi.fn();
    window.addEventListener("keydown", onWindow);
    const r = row("wt:a:a");
    r.focus();
    const notPrevented = fireEvent.keyDown(r, { key, metaKey: true, shiftKey });
    window.removeEventListener("keydown", onWindow);
    expect(notPrevented).toBe(true);
    expect(onWindow).toHaveBeenCalledTimes(1);
    expect(onWindow.mock.calls[0][0].defaultPrevented).toBe(false);
  });

  it("keeps a single tab stop when a row is added", async () => {
    function Grow() {
      const [extra, setExtra] = useState(false);
      return (
        <>
          <button onClick={() => setExtra(true)}>grow</button>
          <Tree extra={extra} />
        </>
      );
    }
    render(<Grow />);
    fireEvent.click(screen.getByText("grow"));
    await waitFor(() => expect(row("wt:a:c")).toBeTruthy());
    await waitFor(() => expect(row("wt:a:c").tabIndex).toBe(-1));
    expect(tabStops()).toHaveLength(1);
  });
});
