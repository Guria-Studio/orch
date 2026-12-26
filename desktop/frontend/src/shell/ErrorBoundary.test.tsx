// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ErrorBoundary } from "./ErrorBoundary";

// The first component test in desktop/frontend: the default environment is
// node, this file opts into jsdom with the docblock above. Without vitest
// globals @testing-library cannot register its own cleanup, so it runs here.
afterEach(() => {
  cleanup();
  window.removeEventListener("error", swallow);
  vi.restoreAllMocks();
});

// A render error is expected here, and only noise in the output: React 18 in
// development rethrows it as a window error event (which jsdom prints unless
// it is prevented), logs it, and the boundary warns about it.
function swallow(event: ErrorEvent) {
  event.preventDefault();
}

beforeEach(() => {
  window.addEventListener("error", swallow);
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.spyOn(console, "warn").mockImplementation(() => {});
});

let broken = true;

function Child() {
  if (broken) throw new Error("chunk failed to load");
  return <p>the view</p>;
}

function fallback(error: unknown, reset: () => void) {
  return (
    <div role="alert">
      <span>{error instanceof Error ? error.message : String(error)}</span>
      <button onClick={reset}>Retry</button>
    </div>
  );
}

describe("ErrorBoundary", () => {
  it("renders the fallback with the error a child threw", () => {
    broken = true;
    render(
      <ErrorBoundary fallback={fallback}>
        <Child />
      </ErrorBoundary>,
    );

    expect(screen.getByRole("alert").textContent).toContain("chunk failed to load");
    expect(screen.queryByText("the view")).toBeNull();
  });

  it("renders the children again after the fallback's reset", () => {
    broken = true;
    render(
      <ErrorBoundary fallback={fallback}>
        <Child />
      </ErrorBoundary>,
    );
    expect(screen.getByRole("alert")).toBeTruthy();

    broken = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(screen.getByText("the view")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("renders the children again when resetKey changes, and keeps the fallback while it stays", () => {
    broken = true;
    const view = (resetKey: string) => (
      <ErrorBoundary resetKey={resetKey} fallback={fallback}>
        <Child />
      </ErrorBoundary>
    );
    const { rerender } = render(view("a"));
    expect(screen.getByRole("alert")).toBeTruthy();

    broken = false;
    rerender(view("a"));
    expect(screen.getByRole("alert")).toBeTruthy();

    rerender(view("b"));
    expect(screen.getByText("the view")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("tries once, not for ever, when the new resetKey's children throw too", () => {
    broken = true;
    const view = (resetKey: string) => (
      <ErrorBoundary resetKey={resetKey} fallback={fallback}>
        <Child />
      </ErrorBoundary>
    );
    const { rerender } = render(view("a"));
    rerender(view("b"));
    expect(screen.getByRole("alert").textContent).toContain("chunk failed to load");
  });
});
