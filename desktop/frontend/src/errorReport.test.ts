// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";

// bridge stands in for a Go side that fails. It is not a vi.fn: vitest 5 fails a
// test for what a mock throws or rejects, caught or not.
const h = vi.hoisted(() => ({ send: vi.fn(), bridge: null as null | (() => unknown) }));
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Telemetry: { WindowError: (...args: unknown[]) => (h.bridge ? h.bridge() : h.send(...args)) },
}));

const at = "open@wails://wails.localhost/assets/index-a1.js:12:345\nwails://wails.localhost/assets/chunk-b.js:1:2";
const positions = [
  { file: "assets/index-a1.js", line: 12, col: 345 },
  { file: "assets/chunk-b.js", line: 1, col: 2 },
];
const thrown = (error: Error, stack = at) => Object.assign(error, { stack });

async function load() {
  vi.resetModules();
  return await import("./errorReport");
}

beforeEach(() => {
  h.send.mockReset().mockResolvedValue(undefined);
  h.bridge = null;
});

describe("the window's error reports", () => {
  it("sends the kind and the positions, never the text", async () => {
    const { reportWindowError } = await load();
    const secret = "jdoe hunter2 assets/secret-project.js:7:7";
    for (const e of [new Error(secret), new TypeError(secret), new ReferenceError(secret), new RangeError(secret), new SyntaxError(secret)]) {
      reportWindowError("error", thrown(e, `${e.name}: ${secret}\n    at acme (${at})`));
    }
    reportWindowError("render", thrown(new Error(secret)));
    expect(h.send.mock.calls.map((c) => c[0])).toEqual(["error", "type", "reference", "range", "syntax"]);
    expect(h.send.mock.calls[0][1]).toEqual(positions);
    expect(JSON.stringify(h.send.mock.calls)).not.toMatch(/jdoe|hunter2|secret|acme|localhost/);
  });

  it("keeps the kind of a rejection and of a render", async () => {
    const { reportWindowError } = await load();
    reportWindowError("rejection", thrown(new TypeError("x")));
    reportWindowError("render", thrown(new TypeError("x")));
    expect(h.send.mock.calls.map((c) => c[0])).toEqual(["rejection", "render"]);
  });

  it("hears window.onerror and unhandled rejections", async () => {
    const { installErrorReports } = await load();
    installErrorReports();
    window.dispatchEvent(new ErrorEvent("error", { error: thrown(new Error("x")) }));
    window.dispatchEvent(Object.assign(new Event("unhandledrejection"), { reason: thrown(new Error("x")) }));
    // A script's error with no error object still says where.
    window.dispatchEvent(new ErrorEvent("error", { filename: "wails://x/assets/index-a1.js", lineno: 3, colno: 4 }));
    expect(h.send.mock.calls.map((c) => c[0])).toEqual(["error", "rejection", "error"]);
    expect(h.send.mock.calls[2][1]).toEqual([{ file: "assets/index-a1.js", line: 3, col: 4 }]);
  });

  it("leaves out what is not a fault of the window", async () => {
    const { reportWindowError } = await load();
    const named = (name: string) => thrown(Object.assign(new Error(name), { name }));
    reportWindowError("error", thrown(new Error("ResizeObserver loop completed with undelivered notifications.")));
    reportWindowError("rejection", named("Canceled"));
    reportWindowError("rejection", named("CancelError"));
    reportWindowError("rejection", named("CancelledRejectionError"));
    reportWindowError("rejection", named("RuntimeError"));
    reportWindowError("rejection", "jdoe said no");
    reportWindowError("rejection", undefined);
    reportWindowError("error", thrown(new Error("x"), "nowhere of ours"));
    expect(h.send).not.toHaveBeenCalled();
  });

  it("never loops on its own failure, and stops at a few a minute", async () => {
    const { reportWindowError } = await load();
    let calls = 0;
    h.bridge = () => {
      calls++;
      reportWindowError("error", thrown(new Error("inside")));
      throw new Error("no bridge");
    };
    expect(() => reportWindowError("error", thrown(new Error("x")))).not.toThrow();
    expect(calls).toBe(1);
    h.bridge = () => {
      calls++;
      return Promise.reject(new Error("gone"));
    };
    for (let i = 0; i < 1000; i++) reportWindowError("error", thrown(new Error("x")));
    await new Promise((r) => setTimeout(r, 10));
    expect(calls).toBe(5);
  });
});
