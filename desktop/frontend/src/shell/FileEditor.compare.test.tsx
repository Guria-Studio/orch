// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { FileContent, WriteResult } from "../models";

// Compare: the text on disk beside the unsaved one, over the editor. The fake
// Monaco is FileEditor.fresh.test.tsx's, plus where focus went; the diff is a
// stand-in that keeps the props it was given.
const fake = vi.hoisted(() => {
  const make = (uri: string, opened: string) => {
    let id = 1;
    let alt = 1;
    let past: { text: string; alt: number }[] = [];
    const listeners = new Set<() => void>();
    const tell = () => listeners.forEach((fn) => fn());
    const m = {
      uri,
      text: opened,
      line: 1,
      sets: [] as string[],
      getValue: () => m.text,
      setValue(next: string) {
        m.text = next;
        m.sets.push(next);
        m.line = 1;
        past = [];
        alt = ++id;
        tell();
      },
      type(next: string) {
        past.push({ text: m.text, alt });
        m.text = next;
        alt = ++id;
        tell();
      },
      undo() {
        const was = past.pop()!;
        id++;
        m.text = was.text;
        alt = was.alt;
        tell();
      },
      getLineCount: () => m.text.split("\n").length,
      getLineLength: () => 10,
      getAlternativeVersionId: () => alt,
      onDidChangeContent: (fn: () => void) => (listeners.add(fn), { dispose: () => void listeners.delete(fn) }),
      dispose() {},
    };
    return m;
  };
  // focused: one entry per editor.focus(), true when the editor could not have taken it.
  return { make, models: [] as ReturnType<typeof make>[], save: () => {}, focused: [] as boolean[] };
});
vi.mock("./monacoSetup", () => ({
  THEME: "t",
  monaco: {
    Uri: { file: (p: string) => p },
    KeyMod: { CtrlCmd: 1 },
    KeyCode: { KeyS: 2 },
    languages: { getLanguages: () => [] },
    editor: {
      getModel: () => null,
      createModel: (text: string, _lang: string, uri: string) => {
        const m = fake.make(uri, text);
        fake.models.push(m);
        return m;
      },
      create: (host: HTMLElement, { model }: { model: ReturnType<typeof fake.make> }) => ({
        addCommand: (_key: number, fn: () => void) => void (fake.save = fn),
        updateOptions() {},
        setSelection() {},
        revealLineInCenter() {},
        saveViewState: () => ({ line: model.line }),
        restoreViewState: (v: { line: number }) => void (model.line = v.line),
        setModel: () => void (model.line = 1),
        hasTextFocus: () => false,
        focus: () => void fake.focused.push(host.closest("[inert]") !== null),
        dispose() {},
      }),
    },
  },
}));
const diff = vi.hoisted(() => ({ props: [] as { path: string; scope?: string; labels?: string[]; sides: import("../models").TaskDiffSides }[], mounted: 0 }));
vi.mock("./TaskDiffEditor", async () => {
  const { useEffect } = await import("react");
  return {
    default: (props: (typeof diff.props)[number]) => {
      diff.props.push(props);
      useEffect(() => (diff.mounted++, () => void diff.mounted--), []);
      return (
        <div data-testid="diff">
          <pre data-testid="left">{props.sides.Base.text}</pre>
          <pre data-testid="right">{props.sides.Head.text}</pre>
        </div>
      );
    },
  };
});
const api = vi.hoisted(() => ({ Read: vi.fn(), Write: vi.fn(), Fresh: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));

import { dirtyKeys, dropDraft, keepViewState } from "../editor";
import { requestReveal } from "../reveal";
import { toasts } from "../toasts";
import FileEditor from "./FileEditor";

const ROOT = "/r";
const PATH = "a.ts";
const KEY = `file:${ROOT}:${PATH}`;
const CHANGED = "This file changed on disk. Your unsaved changes are still here.";
const GONE = "This file was deleted or moved on disk. Your unsaved changes are still here.";
const CONFLICT = "This file changed on disk since you opened it. Saving was stopped.";
const RELOAD = "Reload (drop my changes)";
const content = (text: string, version = `v:${text}`): FileContent => ({ text, version, size: text.length, binary: false, truncated: false });
const model = () => fake.models[fake.models.length - 1];
const type = (text: string) => act(() => model().type(text));
const undo = () => act(() => model().undo());
const pressSave = () => act(async () => fake.save());
const press = (name: string) => act(async () => void fireEvent.click(screen.getByRole("button", { name })));
const banners = () => screen.queryAllByRole("alert").map((b) => b.querySelector("span")!.textContent);
const buttons = () => screen.queryAllByRole("button").map((b) => b.textContent);
const dot = () => screen.queryByLabelText("Unsaved changes") !== null;
const shown = () => screen.queryByTestId("diff") !== null;
const side = (id: "left" | "right") => screen.getByTestId(id).textContent;
const toastTexts = () => toasts.snapshot().visible.map((t) => t.text);
const host = () => document.querySelector("[data-editor-host]") as HTMLElement;

// A call that answers when it is told to.
function deferred<T>() {
  let ok = (_: T) => {};
  let no = (_: unknown) => {};
  const promise = new Promise<T>((resolve, reject) => ((ok = resolve), (no = reject)));
  return { promise, answer: (v: T) => act(async () => ok(v)), fail: (e: unknown) => act(async () => no(e)) };
}

beforeEach(async () => {
  await import("./FileEditor");
});
afterEach(() => {
  cleanup();
  for (const k of dirtyKeys()) dropDraft(k);
  keepViewState(KEY, { line: 1 });
  fake.models.length = 0;
  fake.focused.length = 0;
  diff.props.length = 0;
  vi.resetAllMocks();
  toasts.clear();
});

describe("Compare my text with the file on disk", () => {
  type Disk = { file: FileContent; gone: boolean };
  let put: (d: Disk) => void;
  function Host({ start }: { start: Disk }) {
    const [d, set] = useState(start);
    put = set;
    return <FileEditor root={ROOT} path={PATH} file={d.file} gone={d.gone} onDisk={(text, version) => set({ file: { ...d.file, text, version }, gone: false })} />;
  }
  const mount = () => render(<Host start={{ file: content("one", "v1"), gone: false }} />);
  const disk = (file: FileContent, gone = false) => act(async () => put({ file, gone }));
  // Unsaved text under the "changed on disk" banner.
  const changed = async () => {
    const view = mount();
    type("mine");
    await disk(content("two", "v2"));
    return view;
  };
  const compare = async (answer: FileContent) => {
    api.Read.mockResolvedValueOnce(answer);
    await press("Compare");
    await screen.findByTestId("diff");
  };
  const escape = (on: Element) => act(async () => void fireEvent.keyDown(on, { key: "Escape" }));

  it("shows the disk on the left and the unsaved text on the right, read when pressed", async () => {
    await changed();
    await compare(content("three", "v3"));

    expect(api.Read.mock.calls).toEqual([[ROOT, PATH]]);
    expect(side("left")).toBe("three");
    expect(side("right")).toBe("mine");
    const last = diff.props[diff.props.length - 1];
    expect(last).toMatchObject({ path: PATH, scope: KEY, labels: ["On disk", "Your text"] });
    expect(last.sides.Base).toEqual({ text: "three", missing: false, binary: false, tooLarge: false });
    expect(last.sides.Head).toEqual({ text: "mine", missing: false, binary: false, tooLarge: false });
    expect(banners()).toEqual([CHANGED]);
    expect(buttons()).toEqual([RELOAD, "Keep mine", "Close"]);
  });

  it("names both sides and its buttons", async () => {
    await changed();
    expect(screen.getByRole("button", { name: "Compare" })).toBeTruthy();
    await compare(content("two", "v2"));

    expect(screen.getByRole("group", { name: "Compare" }).textContent).toContain("On disk");
    expect(screen.getByText("Your text")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
  });

  it("keeps the text of the moment it was pressed", async () => {
    await changed();
    const read = deferred<FileContent>();
    api.Read.mockReturnValueOnce(read.promise);
    await press("Compare");
    type("mine and more");
    await read.answer(content("two", "v2"));
    await screen.findByTestId("diff");

    expect(side("right")).toBe("mine");
    expect(model().text).toBe("mine and more");
  });

  it("takes focus and keys away from the editor under it, and gives them back on Close", async () => {
    await changed();
    expect(host().closest("[inert]")).toBeNull();
    fake.focused.length = 0;
    await compare(content("two", "v2"));

    expect(host().closest("[inert]")).not.toBeNull();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Close" }));
    await press("Close");
    expect(shown()).toBe(false);
    expect(host().closest("[inert]")).toBeNull();
    expect(fake.focused).toEqual([false]);
    expect(fake.models).toHaveLength(1);
    expect(model().sets).toEqual([]);
    expect(model().text).toBe("mine");
  });

  it("closes on Escape, from the diff or from the banner", async () => {
    await changed();
    await compare(content("two", "v2"));
    await escape(screen.getByTestId("left"));
    expect(shown()).toBe(false);

    await compare(content("two", "v2"));
    await escape(screen.getByRole("button", { name: "Keep mine" }));
    expect(shown()).toBe(false);
    expect(model().sets).toEqual([]);
    expect(fake.models).toHaveLength(1);
  });

  it.each([RELOAD, "Keep mine"])("gives the focus to the text, and not under the diff, after %s", async (name) => {
    await changed();
    await compare(content("two", "v2"));
    api.Read.mockResolvedValueOnce(content("two", "v2"));
    fake.focused.length = 0;
    screen.getByRole("button", { name }).focus();
    await press(name);
    expect(fake.focused.length).toBeGreaterThan(0);
    expect(fake.focused).not.toContain(true);
  });

  // The banner stays over a text that was undone back to clean.
  it("does not replace the text under the diff, though it was undone to clean", async () => {
    await changed();
    undo();
    expect(dot()).toBe(false);
    await compare(content("three", "v3"));
    expect(side("right")).toBe("one");
    expect(model().text).toBe("one");
    expect(model().sets).toEqual([]);
    expect(banners()).toEqual([CHANGED]);
    expect(buttons()).toEqual([RELOAD, "Keep mine", "Close"]);

    await disk(content("four", "v4"));
    expect(model().sets).toEqual([]);
    await press("Close");
    expect(model().text).toBe("one");
    expect(banners()).toEqual([CHANGED]);
    api.Read.mockResolvedValueOnce(content("four", "v4"));
    await press(RELOAD);
    expect(model().text).toBe("four");
  });

  it("closes for a search result that asks to show a line", async () => {
    await changed();
    await compare(content("two", "v2"));
    await act(async () => requestReveal(KEY, { line: 1 }));
    expect(shown()).toBe(false);
  });

  it("saves with the version that was compared after Keep mine", async () => {
    await changed();
    await compare(content("three", "v3"));

    await press("Keep mine");
    expect(shown()).toBe(false);
    expect(banners()).toEqual([]);
    api.Write.mockResolvedValue({ conflict: false, version: "v4" });
    await pressSave();
    expect(api.Write.mock.calls).toEqual([[ROOT, PATH, "mine", "v3"]]);
  });

  it("does not accept with Keep mine a version that arrived under the diff", async () => {
    await changed();
    await compare(content("two", "v2"));
    await disk(content("three", "v3"));

    await press("Keep mine");

    expect(banners()).toEqual([CHANGED]);
    api.Write.mockResolvedValue({ conflict: true, version: "v3" });
    await pressSave();
    expect(api.Write.mock.calls).toEqual([[ROOT, PATH, "mine", "v2"]]);
  });

  // Keep mine goes by what the diff showed, also once it is closed.
  const keepsShown = async (version: string) => {
    await press("Keep mine");
    expect(banners()).toEqual([CHANGED]);
    api.Write.mockResolvedValueOnce({ conflict: true, version: "v9" });
    await pressSave();
    expect(api.Write.mock.calls).toEqual([[ROOT, PATH, "mine", version]]);
  };

  it.each([
    ["Close", () => press("Close")],
    ["Escape", () => escape(screen.getByTestId("left"))],
  ])("accepts with Keep mine the version shown when a newer one arrived under the diff, after %s", async (_how, close) => {
    await changed();
    await compare(content("three", "v3"));
    await disk(content("four", "v4"));
    await close();
    await keepsShown("v3");
  });

  it("accepts with Keep mine the version shown when a newer one arrives after Close", async () => {
    await changed();
    await compare(content("three", "v3"));
    await press("Close");
    await disk(content("four", "v4"));
    await keepsShown("v3");
  });

  it("accepts the version of the last Compare", async () => {
    await changed();
    await compare(content("three", "v3"));
    await press("Close");
    await disk(content("four", "v4"));
    await compare(content("four", "v4"));
    await press("Close");
    await press("Keep mine");
    expect(banners()).toEqual([]);
    api.Write.mockResolvedValue({ conflict: false, version: "v5" });
    await pressSave();
    expect(api.Write.mock.calls).toEqual([[ROOT, PATH, "mine", "v4"]]);
  });

  // What was shown stops counting once the text is on another version.
  const keepsLatest = async () => {
    type("more");
    await disk(content("five", "v5"));
    await press("Keep mine");
    expect(banners()).toEqual([]);
  };

  it("forgets the version shown after a save", async () => {
    await conflict();
    await compare(content("three", "v3"));
    api.Write.mockResolvedValue({ conflict: false, version: "v4" });
    await press("Overwrite");
    await keepsLatest();
  });

  it("forgets the version shown after a reload", async () => {
    await changed();
    await compare(content("three", "v3"));
    api.Read.mockResolvedValueOnce(content("three", "v3"));
    await press(RELOAD);
    await keepsLatest();
  });

  it("keeps the editor's find box under the diff", async () => {
    mount();
    expect(host().classList).toContain("isolate");
  });

  it("leaves the focus where the person went while the file was read", async () => {
    const other = document.body.appendChild(document.createElement("input"));
    await changed();
    const read = deferred<FileContent>();
    api.Read.mockReturnValueOnce(read.promise);
    await press("Compare");
    other.focus();
    await read.answer(content("two", "v2"));
    await screen.findByTestId("diff");
    expect(document.activeElement).toBe(other);

    fake.focused.length = 0;
    await press("Close");
    expect(fake.focused).toEqual([]);
    expect(document.activeElement).toBe(other);
    other.remove();
  });

  const conflict = async () => {
    mount();
    type("mine");
    api.Write.mockResolvedValueOnce({ conflict: true, version: "v2" });
    await pressSave();
    expect(banners()).toEqual([CONFLICT]);
  };

  it("overwrites with the version that was compared after a conflict", async () => {
    await conflict();
    await compare(content("three", "v3"));
    expect(banners()).toEqual([CONFLICT]);
    expect(buttons()).toEqual([RELOAD, "Overwrite", "Close"]);

    api.Write.mockResolvedValue({ conflict: false, version: "v4" });
    await press("Overwrite");
    expect(shown()).toBe(false);
    expect(api.Write.mock.calls[1]).toEqual([ROOT, PATH, "mine", "v3"]);
  });

  it("closes when Reload is pressed", async () => {
    await changed();
    await compare(content("two", "v2"));
    api.Read.mockResolvedValueOnce(content("two", "v2"));
    await press(RELOAD);
    expect(shown()).toBe(false);
    expect(model().text).toBe("two");
  });

  it("closes when the file is saved again after it was deleted under the diff", async () => {
    await changed();
    await compare(content("two", "v2"));
    await disk(content("two", "v2"), true);
    expect(banners()).toEqual([GONE]);
    api.Write.mockResolvedValue({ conflict: false, version: "v3" });
    await press("Save it again");
    expect(shown()).toBe(false);
  });

  // The three things the read can find besides a newer version.
  it("when the disk has my text by now, leaves the tab clean and shows two equal sides", async () => {
    await changed();
    await compare(content("mine", "v3"));

    expect(side("left")).toBe("mine");
    expect(side("right")).toBe("mine");
    expect(banners()).toEqual([]);
    expect(dot()).toBe(false);
    await press("Close");
    expect(model().text).toBe("mine");
  });

  it("when the disk has my text by now and there was a conflict, keeps it with the new version", async () => {
    await conflict();
    await compare(content("mine", "v3"));
    expect(banners()).toEqual([CONFLICT]);
    api.Write.mockResolvedValue({ conflict: false, version: "v3" });
    await press("Overwrite");
    expect(api.Write.mock.calls[1]).toEqual([ROOT, PATH, "mine", "v3"]);
    expect(banners()).toEqual([]);
  });

  it("when the file was deleted, says so in a toast and changes nothing", async () => {
    await conflict();
    api.Read.mockRejectedValueOnce(new Error("open a.ts: no such file"));
    await press("Compare");

    expect(shown()).toBe(false);
    expect(toastTexts()).toHaveLength(1);
    expect(banners()).toEqual([CONFLICT]);
    api.Write.mockResolvedValue({ conflict: true, version: "" });
    await press("Overwrite");
    expect(api.Write.mock.calls[1]).toEqual([ROOT, PATH, "mine", "v2"]);
  });

  it("when the disk is still at the banner's version, shows it and keeps the banner", async () => {
    await changed();
    await compare(content("two", "v2"));
    expect(banners()).toEqual([CHANGED]);
    expect(dot()).toBe(true);
    expect(model().sets).toEqual([]);
  });

  it("shows a toast and no diff for a file that is binary by now", async () => {
    await changed();
    api.Read.mockResolvedValueOnce({ ...content("", "v3"), binary: true });
    await press("Compare");

    expect(shown()).toBe(false);
    expect(toastTexts()).toEqual(["The file on disk can no longer be edited here (binary or larger than 1 MB)."]);
    expect(banners()).toEqual([CHANGED]);
    await press("Keep mine");
    api.Write.mockResolvedValue({ conflict: false, version: "v4" });
    await pressSave();
    expect(api.Write.mock.calls[0][3]).toBe("v2");
  });

  it("offers no Compare when there is no file to compare with", async () => {
    mount();
    type("mine");
    await disk(content("one", "v1"), true);
    expect(banners()).toEqual([GONE]);
    expect(buttons()).toEqual(["Save it again"]);

    await disk(content("one", "v1"));
    api.Write.mockResolvedValueOnce({ conflict: true, version: "" });
    await pressSave();
    expect(screen.queryByRole("button", { name: "Compare" })).toBeNull();
  });

  // Answers that are no longer wanted: each leaves no diff and the version as it was.
  const late = async () => {
    await changed();
    const read = deferred<FileContent>();
    api.Read.mockReturnValueOnce(read.promise);
    await press("Compare");
    return read;
  };

  it("drops an answer that arrives after the tab changed", async () => {
    const onDisk = vi.fn();
    const view = render(<FileEditor root={ROOT} path={PATH} file={content("one", "v1")} onDisk={onDisk} />);
    type("mine");
    view.rerender(<FileEditor root={ROOT} path={PATH} file={content("two", "v2")} onDisk={onDisk} />);
    const read = deferred<FileContent>();
    api.Read.mockReturnValueOnce(read.promise);
    await press("Compare");
    cleanup();
    await read.answer(content("three", "v3"));
    expect(shown()).toBe(false);
    expect(diff.props).toEqual([]);
    expect(onDisk).not.toHaveBeenCalled();
    expect(toastTexts()).toEqual([]);
  });

  it("drops an answer that arrives after a save", async () => {
    const read = await late();
    api.Write.mockResolvedValue({ conflict: false, version: "v3" });
    await press("Keep mine");
    await pressSave();
    await read.answer(content("two", "v2"));
    expect(shown()).toBe(false);
    expect(banners()).toEqual([]);
    type("more");
    await pressSave();
    expect(api.Write.mock.calls[1][3]).toBe("v3");
  });

  it("drops an answer that arrives while a save runs", async () => {
    const read = await late();
    const write = deferred<WriteResult>();
    api.Write.mockReturnValue(write.promise);
    await pressSave();
    await read.answer(content("three", "v3"));
    expect(shown()).toBe(false);
    await write.answer({ conflict: true, version: "v2" });
    expect(shown()).toBe(false);
  });

  it("drops an answer that arrives after Close", async () => {
    await changed();
    const [first, second] = [deferred<FileContent>(), deferred<FileContent>()];
    api.Read.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    await press("Compare");
    await press("Compare");
    await second.answer(content("two", "v2"));
    await screen.findByTestId("diff");
    await press("Close");
    await first.answer(content("three", "v3"));

    expect(shown()).toBe(false);
    await press("Keep mine");
    api.Write.mockResolvedValue({ conflict: false, version: "v4" });
    await pressSave();
    expect(api.Write.mock.calls[0][3]).toBe("v2");
  });
});
