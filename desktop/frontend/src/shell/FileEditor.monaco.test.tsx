// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { FileContent } from "../models";

// The real Monaco, for what the fakes of the other files cannot say: what a
// reload in place leaves of the folds, the scroll and the focus. Node loads
// it, so its style sheets are made empty modules, and what jsdom lacks is
// stubbed. Only the editor, folding and find: the languages take seconds.
await vi.hoisted(async () => {
  type Load = (url: string, context: unknown, next: (url: string, context: unknown) => unknown) => unknown;
  const { registerHooks } = (await import("node:module" as string)) as { registerHooks(hooks: { load: Load }): void };
  registerHooks({ load: (url, context, next) => (url.endsWith(".css") ? { format: "module", source: "", shortCircuit: true } : next(url, context)) });
  const none = () => {};
  window.matchMedia = (() => ({ matches: false, addEventListener: none, removeEventListener: none, addListener: none, removeListener: none })) as unknown as typeof window.matchMedia;
  globalThis.ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
  document.queryCommandSupported = () => false;
  const pixels = (w = 1, h = 1) => ({ data: new Uint8ClampedArray(4 * w * h) });
  const canvas = new Proxy({}, { get: (_t, k) => (k === "measureText" ? () => ({ width: 7 }) : k === "createImageData" || k === "getImageData" ? pixels : none), set: () => true });
  HTMLCanvasElement.prototype.getContext = (() => canvas) as unknown as typeof HTMLCanvasElement.prototype.getContext;
});
vi.mock("./monacoSetup", async () => {
  await import("monaco-editor/editor/contrib/folding/browser/folding.js" as string);
  await import("monaco-editor/editor/contrib/find/browser/findController.js" as string);
  return { THEME: "vs-dark", monaco: await import("monaco-editor/editor/editor.api.js" as string) };
});
vi.mock("./TaskDiffEditor", () => ({ default: () => <div data-testid="diff" /> }));
const api = vi.hoisted(() => ({ Read: vi.fn(), Write: vi.fn(), Fresh: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));

import { dirtyKeys, dropDraft, onDraftChange, type DraftChange } from "../editor";
import FileEditor from "./FileEditor";
import { monaco } from "./monacoSetup";

const content = (text: string, version: string): FileContent => ({ text, version, size: text.length, binary: false, truncated: false });
let put: (f: FileContent) => void;
function Host({ start }: { start: FileContent }) {
  const [file, set] = useState(start);
  put = set;
  return <FileEditor root="/r" path="a.txt" file={file} onDisk={(text, version) => set({ ...file, text, version })} />;
}
const disk = (text: string, version: string) => act(async () => put(content(text, version)));

const text = Array.from({ length: 40 }, (_, i) => `fn${i} {\n  a${i}\n  b${i}\n}\n`).join("");
type Ed = monaco.editor.IStandaloneCodeEditor;
let ed: Ed;
// The lines not drawn: what a fold is to the eye. Monaco has no public call for it.
const hidden = () => (ed as unknown as { _getViewModel(): { getHiddenAreas(): monaco.IRange[] } })._getViewModel().getHiddenAreas().map((r) => [r.startLineNumber, r.endLineNumber]);
// Longer than Monaco waits before it looks for folds again.
const settle = () => act(() => new Promise<void>((ok) => setTimeout(ok, 500)));

const told: DraftChange[] = [];
onDraftChange((c) => told.push(c));
afterEach(() => {
  cleanup();
  for (const k of dirtyKeys()) dropDraft(k);
  vi.resetAllMocks();
});

// An editor with the second block folded, the cursor on line 59 and the view scrolled.
async function open() {
  render(<Host start={content(text, "v1")} />);
  ed = monaco.editor.getEditors()[0] as Ed;
  ed.layout({ width: 800, height: 400 });
  await settle();
  ed.setPosition({ lineNumber: 5, column: 1 });
  await act(async () => void (await ed.getAction("editor.fold")!.run()));
  expect(hidden()).toEqual([[6, 7]]);
  ed.setPosition({ lineNumber: 59, column: 3 });
  ed.setScrollTop(900);
  told.length = 0;
}

describe("a reload in place in the real Monaco", () => {
  it("keeps the folds, the cursor, the scroll and the focus, and is no edit", async () => {
    await open();
    ed.focus();
    await disk(text + "tail\n", "v2");
    expect(ed.hasTextFocus()).toBe(true);
    await settle();

    expect(ed.getValue()).toBe(text + "tail\n");
    expect(hidden()).toEqual([[6, 7]]);
    expect(ed.getPosition()).toMatchObject({ lineNumber: 59, column: 3 });
    expect(ed.getScrollTop()).toBe(900);
    expect(ed.hasTextFocus()).toBe(true);
    expect(told).toEqual([]);
    expect(screen.queryByLabelText("Unsaved changes")).toBeNull();
    act(() => ed.trigger("test", "type", { text: "x" }));
    expect(told.map((c) => c.type)).toEqual(["keep"]); // and the next key is one
  });

  it("does not take the focus from elsewhere, nor from its own find box", async () => {
    await open();
    const other = document.body.appendChild(document.createElement("input"));
    other.focus();
    await disk(text + "tail\n", "v2");
    await settle();
    expect(document.activeElement).toBe(other);
    other.remove();

    ed.focus();
    await act(async () => void (await ed.getAction("actions.find")!.run()));
    await settle();
    const box = document.activeElement!;
    expect(box.closest(".find-widget")).not.toBeNull();
    await disk(text + "tail\nmore\n", "v3");
    await settle();
    expect(document.activeElement).toBe(box);
  });

  it("keeps the folds under an open diff, and the focus on the diff", async () => {
    await open();
    act(() => ed.trigger("test", "type", { text: "x" }));
    const mine = ed.getValue();
    await disk(text + "tail\n", "v2");
    api.Read.mockResolvedValueOnce(content(mine, "v3")); // the disk has this text by now
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Compare" })));
    await screen.findByTestId("diff");
    await settle();
    expect(screen.queryByLabelText("Unsaved changes")).toBeNull();
    expect(hidden()).toEqual([[6, 7]]);
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Close" }));
  });
});
