// @vitest-environment jsdom
import { act, cleanup, render } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { requestReveal } from "../reveal";

// Two file tabs of one pane: FileView gets the next file's path while the text
// of the one before is still in its state. The real FileEditor over a fake
// Monaco, whose cursor stays inside its text as the real one's does.
type View = { line: number };
const fake = vi.hoisted(() => ({
  editors: [] as { path: string; opened: string; line: number }[],
  onFocus: null as null | ((path: string, type: (text: string) => void) => void),
}));
vi.mock("./monacoSetup", () => {
  type Model = ReturnType<typeof createModel>;
  const createModel = (text: string, _lang: string, uri: string) => {
    let changed = () => {};
    let version = 1;
    const m = {
      uri,
      text,
      getValue: () => m.text,
      setValue: (next: string) => {
        m.text = next;
        version++;
        changed();
      },
      getLineCount: () => m.text.split("\n").length,
      getLineLength: () => 10,
      getAlternativeVersionId: () => version,
      onDidChangeContent: (fn: () => void) => ((changed = fn), { dispose: () => void (changed = () => {}) }),
      dispose() {},
    };
    return m;
  };
  const create = (_host: unknown, { model }: { model: Model }) => {
    const state = { path: model.uri, opened: model.text, line: 1 };
    fake.editors.push(state);
    const go = (line: number) => void (state.line = Math.min(line, model.getLineCount()));
    return {
      addCommand() {},
      updateOptions() {},
      revealLineInCenter() {},
      setSelection: (s: { startLineNumber: number }) => go(s.startLineNumber),
      saveViewState: (): View => ({ line: state.line }),
      restoreViewState: (v: View) => go(v.line),
      focus: () => fake.onFocus?.(model.uri, (text) => model.setValue(text + model.text)),
      dispose() {},
    };
  };
  return {
    THEME: "t",
    monaco: { Uri: { file: (p: string) => p }, KeyMod: { CtrlCmd: 1 }, KeyCode: { KeyS: 2 }, languages: { getLanguages: () => [] }, editor: { getModel: () => null, createModel, create } },
  };
});
const LONG = Array.from({ length: 100 }, (_, i) => `b${i + 1}`).join("\n");
const texts: Record<string, string> = { "a.ts": "all of a", "b.ts": LONG };
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Files: { Read: async (_root: string, path: string) => ({ text: texts[path], version: `version of ${path}`, size: 1, binary: false, truncated: false }) },
}));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));

import { dirtyKeys, draftOf, dropDraft, keepViewState } from "../editor";
import { FileView } from "./Files";

const key = (path: string) => `file:/r:${path}`;
const view = (path: string) => <FileView root="/r" path={path} onOpenFile={() => {}} />;
let pane: ReturnType<typeof render>;
const show = async (path: string) => {
  await act(async () => void (pane ? pane.rerender(view(path)) : (pane = render(view(path)))));
  await act(async () => {});
};
const last = () => fake.editors[fake.editors.length - 1];

beforeEach(async () => {
  pane = undefined!;
  await import("./FileEditor");
});
afterEach(() => {
  cleanup();
  fake.editors.length = 0;
  fake.onFocus = null;
  for (const k of dirtyKeys()) dropDraft(k);
  for (const p of Object.keys(texts)) keepViewState(key(p), undefined);
});

it("a key typed as soon as the next file's editor is there goes to that file's text", async () => {
  await show("a.ts");
  fake.onFocus = (path, type) => {
    fake.onFocus = null;
    expect(path).toBe("/r/b.ts");
    type("x");
  };
  await show("b.ts");
  expect(draftOf(key("b.ts"))).toEqual({ root: "/r", path: "b.ts", text: `x${LONG}`, base: "version of b.ts" });
  expect(fake.editors.map((e) => [e.path, e.opened])).toEqual([["/r/a.ts", texts["a.ts"]], ["/r/b.ts", LONG]]);
  expect(draftOf(key("a.ts"))).toBeUndefined();
});

it("a file comes back at the line it was left on, whatever was shown in between", async () => {
  await show("b.ts");
  last().line = 40;
  await show("a.ts");
  expect(last()).toEqual({ path: "/r/a.ts", opened: texts["a.ts"], line: 1 });
  await show("b.ts");
  expect(last()).toEqual({ path: "/r/b.ts", opened: LONG, line: 40 });
});

it("a search result in the next file is shown in that file's text", async () => {
  await show("a.ts");
  requestReveal(key("b.ts"), { line: 70 });
  await show("b.ts");
  expect(last()).toEqual({ path: "/r/b.ts", opened: LONG, line: 70 });
});
