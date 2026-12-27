// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ send: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Telemetry: { WindowError: h.send } }));

import { ErrorBoundary } from "./ErrorBoundary";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

// React's component stack names components, and a name can hold the person's
// text: none of it is read.
it("reports a view that failed to render, without its component stack", () => {
  vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.spyOn(console, "error").mockImplementation(() => {});
  const Broken = () => {
    throw Object.assign(new Error("hunter2"), { stack: "Broken@wails://x/assets/index-a1.js:9:8" });
  };
  Broken.displayName = "Jdoe_secret_project";
  render(
    <ErrorBoundary fallback={() => null}>
      <Broken />
    </ErrorBoundary>,
  );
  expect(h.send.mock.calls).toEqual([["render", [{ file: "assets/index-a1.js", line: 9, col: 8 }]]]);
});
