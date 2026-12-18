// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { peekReveal, requestReveal, takeReveal } from "../reveal";
import { tabKey } from "../tabs";

// A fake Monaco: a model of 100 lines of "0123456789" and an editor that records what it was asked.
const fake = vi.hoisted(() => {
  const calls: { fn: string; arg: unknown }[] = [];
  const text = Array.from({ length: 100 }, () => "0123456789").join("\n");
  const model = {
    getLineCount: () => 100,
    getLineLength: () => 10,
    getValue: () => text,
    setValue: vi.fn(),
    getAlternativeVersionId: () => 1,
    onDidChangeContent: () => ({ dispose() {} }),
    dispose() {},
  };
  const editor = {
    addCommand() {},
    focus: () => calls.push({ fn: "focus", arg: null }),
    setSelection: (arg: unknown) => calls.push({ fn: "setSelection", arg }),
    revealLineInCenter: (arg: unknown) => calls.push({ fn: "revealLineInCenter", arg }),
    dispose() {},
  };
  const monaco = {
    Uri: { file: (p: string) => p },
    KeyMod: { CtrlCmd: 1 },
    KeyCode: { KeyS: 2 },
    languages: { getLanguages: () => [] },
    editor: { getModel: () => null, createModel: () => model, create: () => editor },
  };
  return { calls, model, text, monaco };
});
vi.mock("./monacoSetup", () => ({ monaco: fake.monaco, THEME: "t" }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: {} }));

import FileEditor from "./FileEditor";

const ROOT = "/r";
const PATH = "a.ts";
const key = tabKey({ kind: "file", root: ROOT, path: PATH });
const file = { path: PATH, text: fake.text, version: "v1", size: 10, binary: false, truncated: false };
const mount = () => render(<FileEditor root={ROOT} path={PATH} file={file as never} onDisk={() => {}} />);
const asked = (fn: string) => fake.calls.filter((c) => c.fn === fn).map((c) => c.arg);

beforeEach(() => {
  fake.calls.length = 0;
  fake.model.setValue.mockClear();
});
afterEach(() => {
  cleanup();
  takeReveal(key);
});

describe("FileEditor reveal", () => {
  it("selects the match and centres its line when a reveal is pending, and consumes it", () => {
    requestReveal(key, { line: 42, column: 3, length: 4 });

    mount();

    expect(asked("setSelection")).toEqual([{ startLineNumber: 42, startColumn: 3, endLineNumber: 42, endColumn: 7 }]);
    expect(asked("revealLineInCenter")).toEqual([42]);
    expect(fake.calls[0].fn).toBe("focus"); // after ed.focus()
    expect(peekReveal(key)).toBeUndefined();
  });

  it("clamps a line past the end to the last line and a column past the end to the line's end", () => {
    requestReveal(key, { line: 500, column: 99 });

    mount();

    expect(asked("setSelection")).toEqual([{ startLineNumber: 100, startColumn: 11, endLineNumber: 100, endColumn: 11 }]);
    expect(asked("revealLineInCenter")).toEqual([100]);
  });

  it("does nothing when no reveal is pending", () => {
    mount();

    expect(asked("setSelection")).toEqual([]);
    expect(asked("revealLineInCenter")).toEqual([]);
  });

  it("moves the same editor to a second result while mounted, leaving the text alone", () => {
    mount();

    requestReveal(key, { line: 10, column: 1, length: 2 });
    requestReveal(key, { line: 20, column: 5 });

    expect(asked("revealLineInCenter")).toEqual([10, 20]);
    expect(asked("setSelection")).toEqual([
      { startLineNumber: 10, startColumn: 1, endLineNumber: 10, endColumn: 3 },
      { startLineNumber: 20, startColumn: 5, endLineNumber: 20, endColumn: 5 },
    ]);
    expect(fake.model.setValue).not.toHaveBeenCalled();
    expect(peekReveal(key)).toBeUndefined();
  });

  it("moves back to a line it was on before: every request counts", () => {
    requestReveal(key, { line: 10 });
    mount();

    requestReveal(key, { line: 20 });
    requestReveal(key, { line: 10 });

    expect(asked("revealLineInCenter")).toEqual([10, 20, 10]);
    expect(peekReveal(key)).toBeUndefined();
  });

  it("stops listening when unmounted: a later reveal waits for the next editor", () => {
    const view = mount();
    view.unmount();

    requestReveal(key, { line: 30 });

    expect(asked("revealLineInCenter")).toEqual([]);
    expect(peekReveal(key)).toEqual({ line: 30 });
  });
});
