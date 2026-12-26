// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useEffect, useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { FileContent, FreshRequest, WriteResult } from "../models";

// An open file that changes on disk under the editor. The fake Monaco's model
// has what decides here: a text, a version id that an undo brings back, and
// setValue, which tells its listeners at once, forgets the undos and sends the
// cursor to the top, as the real one's does. FileEditor.monaco.test.tsx has the
// real one, for the folds and the focus of a reload.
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
  // focused: how many times an editor was given the focus.
  return { make, models: [] as ReturnType<typeof make>[], save: () => {}, focused: 0 };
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
      create: (_host: unknown, { model }: { model: ReturnType<typeof fake.make> }) => ({
        addCommand: (_key: number, fn: () => void) => void (fake.save = fn),
        updateOptions() {},
        setSelection() {},
        revealLineInCenter() {},
        saveViewState: () => ({ line: model.line }),
        restoreViewState: (v: { line: number }) => void (model.line = v.line),
        setModel: () => void (model.line = 1),
        hasTextFocus: () => false,
        focus: () => void fake.focused++,
        dispose() {},
      }),
    },
  },
}));
const api = vi.hoisted(() => ({ Read: vi.fn(), Write: vi.fn(), Fresh: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));

import { dirtyKeys, draftOf, dropDraft, keepDraft, keepViewState, onDraftChange, type DraftChange } from "../editor";
import { toasts } from "../toasts";
import FileEditor from "./FileEditor";
import { FileView } from "./Files";

const ROOT = "/r";
const PATH = "a.ts";
const KEY = `file:${ROOT}:${PATH}`;
const CHANGED = "This file changed on disk. Your unsaved changes are still here.";
const GONE = "This file was deleted or moved on disk. Its text stays here only until you leave this tab.";
const GONE_UNSAVED = "This file was deleted or moved on disk. Your unsaved changes are still here.";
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
const saving = () => screen.queryByText("Saving…") !== null;

// A call that answers when it is told to.
function deferred<T>() {
  let ok = (_: T) => {};
  let no = (_: unknown) => {};
  const promise = new Promise<T>((resolve, reject) => ((ok = resolve), (no = reject)));
  return { promise, answer: (v: T) => act(async () => ok(v)), fail: (e: unknown) => act(async () => no(e)) };
}

let told: DraftChange[] = [];
let offTold = () => {};
beforeEach(async () => {
  told = [];
  offTold = onDraftChange((c) => told.push(c));
  await import("./FileEditor");
});
afterEach(() => {
  cleanup();
  offTold();
  for (const k of dirtyKeys()) dropDraft(k);
  keepViewState(KEY, { line: 1 });
  fake.models.length = 0;
  vi.resetAllMocks();
  vi.useRealTimers();
  toasts.clear();
});

describe("FileEditor over a file that changes", () => {
  // What TextView does: it holds the file, and takes what a save says at once.
  type Disk = { file: FileContent; gone: boolean };
  let put: (d: Disk) => void;
  function Host({ start, path }: { start: Disk; path: string }) {
    const [d, set] = useState(start);
    put = set;
    return <FileEditor root={ROOT} path={path} file={d.file} gone={d.gone} onDisk={(text, version) => set({ file: { ...d.file, text, version }, gone: false })} />;
  }
  const mount = (file = content("one", "v1"), path = PATH) => render(<Host start={{ file, gone: false }} path={path} />);
  const disk = (file: FileContent, gone = false) => act(async () => put({ file, gone }));

  it("puts the new text in a clean tab once, where the view was, with no draft and no dot", async () => {
    mount();
    model().line = 40;
    const dots = new MutationObserver(() => {});
    dots.observe(document.body, { childList: true, subtree: true });

    await disk(content("two", "v2"));

    const drawn = dots.takeRecords().flatMap((r) => [...r.addedNodes]);
    dots.disconnect();
    expect(drawn).toEqual([]);
    expect(model().sets).toEqual(["two"]);
    expect(model().line).toBe(40);
    expect(told).toEqual([]);
    expect(dot()).toBe(false);
    expect(banners()).toEqual([]);
    type("two!");
    expect(draftOf(KEY)?.base).toBe("v2");
    undo();
    expect(draftOf(KEY)).toBeUndefined(); // back to the disk's text
  });

  it("leaves unsaved text alone and says so", async () => {
    mount();
    type("mine");

    await disk(content("two", "v2"));

    expect(model().text).toBe("mine");
    expect(model().sets).toEqual([]);
    expect(banners()).toEqual([CHANGED]);
    expect(buttons()).toEqual(["Compare", RELOAD, "Keep mine"]);
    expect(draftOf(KEY)).toMatchObject({ text: "mine", base: "v1" });
  });

  it("takes a key typed before the editor heard of the change as unsaved text", async () => {
    mount();
    await act(async () => {
      put({ file: content("two", "v2"), gone: false });
      model().type("mine"); // the change is known and not yet drawn
    });
    expect(model().text).toBe("mine");
    expect(banners()).toEqual([CHANGED]);
  });

  it("saves over the version that Keep mine accepted, and brings the banner back for the next one", async () => {
    mount();
    type("mine");
    await disk(content("two", "v2"));

    await press("Keep mine");
    expect(banners()).toEqual([]);
    expect(dot()).toBe(true);
    expect(draftOf(KEY)).toMatchObject({ text: "mine", base: "v2" });

    await disk(content("three", "v3"));
    expect(banners()).toEqual([CHANGED]);
    expect(model().text).toBe("mine");
    await press("Keep mine");
    api.Write.mockResolvedValue({ conflict: false, version: "v4" });
    await pressSave();
    expect(api.Write.mock.calls).toEqual([[ROOT, PATH, "mine", "v3"]]);
    expect(dot()).toBe(false);
  });

  it("still holds unsaved text after Keep mine and an undo back to the text it opened with", async () => {
    mount();
    type("mine");
    await disk(content("two", "v2"));
    await press("Keep mine");

    undo();

    expect(model().text).toBe("one"); // not what the disk has
    expect(dot()).toBe(true);
    expect(draftOf(KEY)).toMatchObject({ text: "one", base: "v2" });
  });

  it("keeps the banner when an undo leaves the tab clean on the old text", async () => {
    mount();
    type("mine");
    await disk(content("two", "v2"));
    undo();
    expect(model().text).toBe("one");
    expect(banners()).toEqual([CHANGED]);
  });

  it("takes the banner away when the file is again the version the text is based on", async () => {
    mount();
    type("mine");
    await disk(content("two", "v2"));
    await disk(content("one", "v1"));
    expect(banners()).toEqual([]);
    expect(model().text).toBe("mine");
  });

  it("takes the disk's text with Reload and drops the draft", async () => {
    mount();
    type("mine");
    model().line = 7;
    await disk(content("two", "v2"));
    api.Read.mockResolvedValue(content("two", "v2"));

    await press(RELOAD);

    expect(model().text).toBe("two");
    expect(model().line).toBe(7);
    expect(draftOf(KEY)).toBeUndefined();
    expect(told[told.length - 1].type).toBe("drop");
    expect(dot()).toBe(false);
    expect(banners()).toEqual([]);
  });

  it("keeps what is typed while Reload reads, also when it was pressed twice", async () => {
    mount();
    type("mine");
    await disk(content("two", "v2"));
    const [first, second, third] = [deferred<FileContent>(), deferred<FileContent>(), deferred<FileContent>()];
    api.Read.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise).mockReturnValueOnce(third.promise);
    await press(RELOAD);
    await press(RELOAD);
    await first.answer(content("two", "v2"));
    expect(model().text).toBe("two");
    type("two and more");
    await second.answer(content("two", "v2"));
    expect(model().text).toBe("two and more");
    expect(draftOf(KEY)).toMatchObject({ text: "two and more", base: "v2" });

    await disk(content("three", "v3"));
    await press(RELOAD);
    type("typed since");
    await third.answer(content("three", "v3"));
    expect(model().text).toBe("typed since");
    expect(banners()).toEqual([CHANGED]);
  });

  it("does not put an older read over a save that landed while Reload read", async () => {
    mount();
    type("mine");
    await disk(content("two", "v2"));
    const read = deferred<FileContent>();
    api.Read.mockReturnValueOnce(read.promise);
    api.Write.mockResolvedValue({ conflict: false, version: "v3" });
    await press(RELOAD);
    await press("Keep mine");
    await pressSave();
    await read.answer(content("two", "v2"));
    expect(model().text).toBe("mine");
    expect(dot()).toBe(false);
    expect(banners()).toEqual([]);
  });

  it("goes on saving when a Reload asked before the save fails", async () => {
    mount();
    type("mine");
    await disk(content("two", "v2"));
    const read = deferred<FileContent>();
    api.Read.mockReturnValueOnce(read.promise);
    api.Write.mockReturnValue(deferred<WriteResult>().promise);
    await press(RELOAD);
    await pressSave();
    await read.fail(new Error("connection reset"));
    await pressSave();
    expect(api.Write).toHaveBeenCalledTimes(1);
  });

  it("says a file is gone, and Save it again writes it as a new one", async () => {
    mount();
    await disk(content("one", "v1"), true);
    expect(banners()).toEqual([GONE]);
    expect(buttons()).toEqual(["Save it again"]);
    expect(model().text).toBe("one");

    api.Write.mockResolvedValue({ conflict: false, version: "v2" });
    await press("Save it again");
    expect(api.Write.mock.calls).toEqual([[ROOT, PATH, "one", ""]]);
    expect(banners()).toEqual([]);
  });

  it("takes the gone banner away when the file is back as it was, and says when it is not", async () => {
    mount();
    type("mine");
    await disk(content("one", "v1"), true);
    await disk(content("one", "v1"));
    expect(banners()).toEqual([]);
    await disk(content("one", "v1"), true);
    await disk(content("two", "v2"));
    expect(banners()).toEqual([CHANGED]);
    expect(model().text).toBe("mine");
  });

  it("says of a gone file that unsaved text stays, and that saved text does not", async () => {
    mount();
    type("mine");
    await disk(content("one", "v1"), true);
    expect(banners()).toEqual([GONE_UNSAVED]);
    undo();
    expect(banners()).toEqual([GONE]);
  });

  // The button goes with its banner, and the focus with the button: without
  // this the next key, and the next ⌘S, go nowhere.
  describe("after a button of the banner", () => {
    const click = async (name: string) => {
      fake.focused = 0;
      screen.getByRole("button", { name }).focus();
      await press(name);
    };
    const changed = async (path = PATH) => {
      mount(content("one", "v1"), path);
      type("mine");
      await disk(content("two", "v2"));
    };

    it("gives the text the focus after Keep mine", async () => {
      await changed();
      await click("Keep mine");
      expect(fake.focused).toBe(1);
    });

    it("gives the text the focus once Reload has it, unless the person is elsewhere by then", async () => {
      await changed();
      const [first, second] = [deferred<FileContent>(), deferred<FileContent>()];
      api.Read.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
      await click(RELOAD);
      expect(fake.focused).toBe(0);
      await first.answer(content("two", "v2"));
      expect(fake.focused).toBe(1);

      type("more");
      await disk(content("three", "v3"));
      await click(RELOAD);
      const other = document.body.appendChild(document.createElement("input"));
      other.focus();
      await second.answer(content("three", "v3"));
      expect(model().text).toBe("three");
      expect(fake.focused).toBe(0);
      expect(document.activeElement).toBe(other);
      other.remove();
    });

    it("gives the text the focus after Save it again, while it saves", async () => {
      mount();
      await disk(content("one", "v1"), true);
      api.Write.mockReturnValue(deferred<WriteResult>().promise);
      await click("Save it again");
      expect(saving()).toBe(true);
      expect(fake.focused).toBe(1);
    });

    it("gives the text the focus after Overwrite", async () => {
      await changed();
      api.Write.mockResolvedValue({ conflict: true, version: "v2" });
      await pressSave();
      await click("Overwrite");
      expect(fake.focused).toBe(1);
    });

    it.each(["Save anyway", "Cancel"])("gives the text the focus after %s in a task's worktree", async (name) => {
      await changed("orch.worktrees/t1/a.ts");
      api.Write.mockReturnValue(deferred<WriteResult>().promise);
      await pressSave();
      await click(name);
      expect(fake.focused).toBe(1);
    });

    it("leaves the focus alone when the disk's text comes by itself", async () => {
      mount();
      fake.focused = 0;
      await disk(content("two", "v2"));
      expect(model().text).toBe("two");
      expect(fake.focused).toBe(0);
    });
  });

  it("asks first in a task's worktree, and then still saves a gone file as a new one", async () => {
    mount(content("one", "v1"), "orch.worktrees/t1/a.ts");
    await disk(content("one", "v1"), true);
    await press("Save it again");
    expect(api.Write).not.toHaveBeenCalled();
    expect(banners()).toHaveLength(1); // the question alone
    api.Write.mockResolvedValue({ conflict: false, version: "v2" });
    await press("Save anyway");
    expect(api.Write.mock.calls).toEqual([[ROOT, "orch.worktrees/t1/a.ts", "one", ""]]);
  });

  it("shows the banner at once for a draft of an older version", () => {
    keepDraft(KEY, { root: ROOT, path: PATH, text: "mine", base: "v0" });
    mount();
    expect(banners()).toEqual([CHANGED]);
    expect(model().text).toBe("mine");
    expect(draftOf(KEY)).toMatchObject({ text: "mine", base: "v0" });
  });

  it("does not call unsaved a text that the disk has by now", async () => {
    mount();
    type("two");
    await disk(content("two", "v2"));
    expect(banners()).toEqual([]);
    expect(dot()).toBe(false);
    expect(draftOf(KEY)).toBeUndefined();
  });

  it("says nothing of a change while it saves, until the save ends", async () => {
    mount();
    type("mine");
    const write = deferred<WriteResult>();
    api.Write.mockReturnValue(write.promise);
    await pressSave();
    await disk(content("two", "v2"));
    expect(banners()).toEqual([]);
    expect(model().text).toBe("mine");

    await write.fail(new Error("connection reset"));
    expect(banners()).toEqual([CHANGED]);
    expect(model().text).toBe("mine");
  });

  it("does not replace the text while it saves, though the tab is clean", async () => {
    mount();
    const write = deferred<WriteResult>();
    api.Write.mockReturnValue(write.promise);
    await pressSave();
    await disk(content("two", "v2"));
    expect(model().sets).toEqual([]);
    await write.answer({ conflict: true, version: "v2" });
    expect(banners()).toEqual([CONFLICT]);
    expect(model().sets).toEqual([]);
  });

  it("does not take its own save for a change, also with keys typed while it saved", async () => {
    mount();
    type("mine");
    const write = deferred<WriteResult>();
    api.Write.mockReturnValue(write.promise);
    await pressSave();
    type("mine and more");
    await write.answer({ conflict: false, version: "v2" });
    expect(banners()).toEqual([]);
    expect(model().sets).toEqual([]);
    expect(draftOf(KEY)).toMatchObject({ text: "mine and more", base: "v2" });
  });

  it("writes once for two saves asked in the same moment", async () => {
    mount();
    type("mine");
    const write = deferred<WriteResult>();
    api.Write.mockReturnValue(write.promise);
    await act(async () => {
      fake.save();
      fake.save();
    });
    expect(api.Write).toHaveBeenCalledTimes(1);
    await write.answer({ conflict: false, version: "v2" });
    expect(banners()).toEqual([]);
  });

  it("shows only the save's conflict while there is one", async () => {
    mount();
    type("mine");
    await disk(content("two", "v2"));
    api.Write.mockResolvedValueOnce({ conflict: true, version: "v2" });
    await pressSave();
    expect(banners()).toEqual([CONFLICT]);
    await disk(content("three", "v3"));
    expect(banners()).toEqual([CONFLICT]);
    await disk(content("three", "v3"), true);
    expect(banners()).toEqual([CONFLICT]);

    // Overwrite goes by the version the conflict showed: v3, which nobody saw, is refused.
    api.Write.mockResolvedValueOnce({ conflict: true, version: "v3" });
    await press("Overwrite");
    expect(api.Write.mock.calls[1]).toEqual([ROOT, PATH, "mine", "v2"]);
    expect(banners()).toEqual([CONFLICT]);
    expect(model().text).toBe("mine");
  });

  it("goes by a save that lands after the tab was left", async () => {
    mount();
    type("mine");
    const [first, second] = [deferred<WriteResult>(), deferred<WriteResult>()];
    api.Write.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    await pressSave();
    cleanup();
    await first.answer({ conflict: false, version: "v2" });
    expect(draftOf(KEY)).toBeUndefined();

    mount(content("mine", "v2"));
    type("more");
    await pressSave();
    type("more, typed on");
    cleanup();
    await second.answer({ conflict: false, version: "v3" });
    expect(draftOf(KEY)).toMatchObject({ text: "more, typed on", base: "v3" });
  });

  // The tab is left while it saves and shown again before the answer.
  describe("shown again while it saves", () => {
    const again = async (file: FileContent) => {
      mount();
      type("mine");
      const write = deferred<WriteResult>();
      api.Write.mockReturnValueOnce(write.promise);
      await pressSave();
      cleanup();
      mount(file);
      expect(model().text).toBe("mine");
      return write;
    };

    it("goes on saving: no banner over its own text on disk, and no second write", async () => {
      const write = await again(content("mine, read", "v2"));
      expect(saving()).toBe(true);
      expect(banners()).toEqual([]);
      await pressSave();
      expect(api.Write).toHaveBeenCalledTimes(1);

      await write.answer({ conflict: false, version: "v2" });
      expect(saving()).toBe(false);
      expect(banners()).toEqual([]);
      expect(dot()).toBe(false);
      expect(draftOf(KEY)).toBeUndefined();
    });

    it("is clean once the save lands, when the file was read before it", async () => {
      const write = await again(content("one", "v1"));
      await write.answer({ conflict: false, version: "v2" });
      expect(model().text).toBe("mine");
      expect(model().sets).toEqual([]);
      expect(dot()).toBe(false);
      expect(banners()).toEqual([]);
      type("more");
      expect(draftOf(KEY)).toMatchObject({ text: "more", base: "v2" });
    });

    it("keeps what is typed there, on top of the version saved", async () => {
      const write = await again(content("one", "v1"));
      type("mine and more");
      await write.answer({ conflict: false, version: "v2" });
      expect(dot()).toBe(true);
      expect(banners()).toEqual([]);
      expect(draftOf(KEY)).toMatchObject({ text: "mine and more", base: "v2" });
    });

    it("keeps the text as unsaved when the file has changed again by the answer", async () => {
      const write = await again(content("theirs", "v3"));
      await write.answer({ conflict: false, version: "v2" });
      expect(model().text).toBe("mine");
      expect(model().sets).toEqual([]);
      expect(dot()).toBe(true);
      expect(banners()).toEqual([CHANGED]);
      expect(draftOf(KEY)).toMatchObject({ text: "mine", base: "v2" });
    });

    it("shows the save's conflict", async () => {
      const write = await again(content("theirs", "v3"));
      await write.answer({ conflict: true, version: "v3" });
      expect(banners()).toEqual([CONFLICT]);
      expect(draftOf(KEY)).toMatchObject({ text: "mine", base: "v1" });
    });

    it("says that the save failed, and can save again", async () => {
      const write = await again(content("one", "v1"));
      await write.fail(new Error("connection reset"));
      expect(toasts.snapshot().visible).toHaveLength(1);
      expect(saving()).toBe(false);
      expect(dot()).toBe(true);
      api.Write.mockResolvedValue({ conflict: false, version: "v2" });
      await pressSave();
      expect(api.Write.mock.calls[1]).toEqual([ROOT, PATH, "mine", "v1"]);
      expect(dot()).toBe(false);
    });

    it("finds the save's answer also the third time it is shown", async () => {
      const write = await again(content("one", "v1"));
      cleanup();
      mount(content("one", "v1"));
      expect(saving()).toBe(true);
      await write.answer({ conflict: false, version: "v2" });
      expect(saving()).toBe(false);
      expect(dot()).toBe(false);
    });

    it("lets the draft go when it was left again by the answer", async () => {
      const write = await again(content("one", "v1"));
      cleanup();
      await write.answer({ conflict: false, version: "v2" });
      expect(draftOf(KEY)).toBeUndefined();
    });

    it("goes by the draft as it is once mounted, when the save ended after the first render", () => {
      keepDraft(KEY, { root: ROOT, path: PATH, text: "mine and more", base: "v1" });
      const Answer = () => {
        useEffect(() => keepDraft(KEY, { root: ROOT, path: PATH, text: "mine and more", base: "v2" }), []);
        return null;
      };
      render(<><Answer /><Host start={{ file: content("mine", "v2"), gone: false }} path={PATH} /></>);
      expect(banners()).toEqual([]);
      type("mine and more still");
      expect(draftOf(KEY)).toMatchObject({ base: "v2" });
    });

    it("is not told of the save of a text that was discarded", async () => {
      mount();
      type("mine");
      const write = deferred<WriteResult>();
      api.Write.mockReturnValueOnce(write.promise);
      await pressSave();
      cleanup();
      dropDraft(KEY); // closed, and its changes let go
      mount();
      expect(saving()).toBe(false);
      type("other");
      await write.answer({ conflict: false, version: "v2" });
      expect(draftOf(KEY)).toMatchObject({ text: "other", base: "v1" }); // so the next save asks
      cleanup();
      expect(draftOf(KEY)).toMatchObject({ text: "other", base: "v1" });
    });
  });
});

// The view, the editor and the window's poller over one file in memory.
describe("a file tab over a disk that moves", () => {
  let text: string | null; // null: deleted
  let stamp = 0;
  const write = (next: string | null) => {
    text = next;
    stamp++;
  };
  const pass = (ms = 2_000) => act(() => vi.advanceTimersByTimeAsync(ms).then(() => {}));
  // The next call works at once and answers when released.
  const slow = (fn: ReturnType<typeof vi.fn>) => {
    const real = fn.getMockImplementation() as (...args: unknown[]) => Promise<unknown>;
    const gate = deferred<void>();
    fn.mockImplementationOnce(async (...args: unknown[]) => {
      const res = await real(...args);
      await gate.promise;
      return res;
    });
    return () => gate.answer();
  };
  // The next call does nothing until it is released: it works and answers then.
  const late = (fn: ReturnType<typeof vi.fn>) => {
    const real = fn.getMockImplementation() as (...args: unknown[]) => Promise<unknown>;
    let release = () => {};
    const gate = new Promise<void>((ok) => (release = ok));
    fn.mockImplementationOnce(async (...args: unknown[]) => {
      await gate;
      return real(...args);
    });
    return release;
  };

  beforeEach(() => {
    vi.useFakeTimers();
    write("one");
    api.Read.mockImplementation(async () => {
      if (text === null) throw new Error("open a.ts: no such file");
      return content(text);
    });
    api.Write.mockImplementation(async (_root: string, _path: string, next: string, expected: string) => {
      const now = text === null ? "" : `v:${text}`;
      if (now !== expected) return { conflict: true, version: now };
      write(next);
      return { conflict: false, version: `v:${next}` };
    });
    api.Fresh.mockImplementation(async (_root: string, req: FreshRequest) => ({
      dirs: [],
      truncated: false,
      files: (req.files ?? []).flatMap((f) => {
        if (text === null) return [{ path: f.path, stamp: "", version: "", gone: true }];
        return f.stamp === `${stamp}` ? [] : [{ path: f.path, stamp: `${stamp}`, version: `v:${text}`, gone: false }];
      }),
    }));
  });
  const open = async (path = PATH) => {
    const view = render(<FileView root={ROOT} path={path} onOpenFile={() => {}} />);
    await pass(0);
    await pass();
    return view;
  };

  it("follows an agent's edits, and stops at the first key", async () => {
    await open();
    write("two");
    await pass();
    expect(model().text).toBe("two");
    type("mine");
    write("three");
    await pass();
    expect(model().text).toBe("mine");
    expect(banners()).toEqual([CHANGED]);
    expect(fake.models).toHaveLength(1);
  });

  it("does not take its own text on disk for a change before the save has answered", async () => {
    await open();
    type("mine");
    const release = slow(api.Write);
    await pressSave();
    await pass(4_000); // the poller sees the new file, and it is read
    expect(api.Read).toHaveBeenCalledTimes(2);
    expect(banners()).toEqual([]);
    await release();
    await pass(4_000);
    expect(banners()).toEqual([]);
    expect(model().text).toBe("mine");
    expect(model().sets).toEqual([]);
    expect(dot()).toBe(false);
  });

  it("shows a change made after the save landed, though the save's answer comes after it was read", async () => {
    await open();
    type("mine");
    const release = slow(api.Write);
    await pressSave();
    write("theirs");
    await pass(6_000); // read, and its stamp kept
    await release();
    await pass(4_000);
    expect(model().text).toBe("theirs");
    expect(dot()).toBe(false);
  });

  it("does not report its own save, when the tab is left and shown again before the answer", async () => {
    const view = await open();
    type("mine");
    const release = slow(api.Write);
    await pressSave();
    type("mine and more");
    view.unmount();
    await open();
    expect(banners()).toEqual([]);
    await release();
    await pass(6_000);
    expect(banners()).toEqual([]);
    type("mine and more still");
    expect(draftOf(KEY)).toMatchObject({ base: "v:mine" });
    await pressSave();
    expect(banners()).toEqual([]);
    expect(text).toBe("mine and more still");
  });

  it("does not lose a saved text that an agent replaced, when the answer finds the tab shown again", async () => {
    const view = await open();
    type("mine");
    const release = slow(api.Write);
    await pressSave();
    write("theirs");
    view.unmount();
    await open();
    await release();
    await pass(6_000);
    expect(model().text).toBe("mine");
    expect(dot()).toBe(true);
    expect(banners()).toEqual([CHANGED]);
    cleanup();
    await open();
    expect(model().text).toBe("mine");
    expect(banners()).toEqual([CHANGED]);
  });

  // These two write over a version that is not the one the text was typed on.
  const overwrite = async () => {
    type("mine");
    write("theirs");
    await pressSave();
    const release = late(api.Write);
    await press("Overwrite");
    return release;
  };
  const saveAgain = async () => {
    type("mine");
    write(null);
    await pass(6_000);
    const release = late(api.Write);
    await press("Save it again");
    return release;
  };

  it.each([
    ["Overwrite", overwrite],
    ["Save it again", saveAgain],
  ])("knows its text as saved after %s, when the tab is left and shown again before it lands", async (_name, start) => {
    const view = await open();
    const release = await start();
    view.unmount();
    await open();
    expect(model().text).toBe("mine");
    expect(saving()).toBe(true);
    await act(async () => release());
    await pass(4_000);
    expect(text).toBe("mine");
    expect(dot()).toBe(false);
    expect(draftOf(KEY)).toBeUndefined();
    expect(screen.queryAllByRole("alert")).toEqual([]);
    write("theirs, later");
    await pass(4_000);
    expect(model().text).toBe("theirs, later"); // it follows the disk
  });

  it("keeps the text as unsaved after Overwrite, when the file has changed again by the answer", async () => {
    const view = await open();
    type("mine");
    write("theirs");
    await pressSave();
    const release = slow(api.Write);
    await press("Overwrite");
    write("theirs, later");
    view.unmount();
    await open();
    await release();
    await pass(4_000);
    expect(model().text).toBe("mine");
    expect(dot()).toBe(true);
    expect(banners()).toEqual([CHANGED]);
  });

  it("reads the file again when its save lands between a failed read and the editor", async () => {
    const view = await open();
    const landed = await saveAgain();
    view.unmount();
    const read = late(api.Read);
    render(<FileView root={ROOT} path={PATH} onOpenFile={() => {}} />);
    await pass(0);
    await act(async () => {
      read(); // not there yet
      for (let i = 0; i < 4; i++) await Promise.resolve();
      expect(draftOf(KEY)?.text).toBe("mine");
      landed();
      for (let i = 0; i < 10; i++) await Promise.resolve();
      expect(draftOf(KEY)).toBeUndefined(); // before anything is drawn
    });
    await pass(0);
    expect(model().text).toBe("mine");
    expect(dot()).toBe(false);
    expect(screen.queryAllByRole("alert")).toEqual([]);
    write("theirs");
    await pass(4_000);
    expect(model().text).toBe("theirs");
  });

  it("knows a save that ends while the markdown reader is shown", async () => {
    await open("a.md");
    await press("Source");
    type("mine");
    const release = slow(api.Write);
    await pressSave();
    await press("Preview");
    await release();
    expect(dirtyKeys().size).toBe(0);
    await press("Source");
    expect(model().text).toBe("mine"); // at once, not when the poller tells
    expect(dot()).toBe(false);
  });

  it("says that a file is gone though a read from before answers after", async () => {
    await open();
    const release = slow(api.Read);
    write("two");
    await pass(); // told, and reading
    write(null);
    await pass(4_000);
    expect(banners()).toEqual([GONE]);
    await release();
    expect(banners()).toEqual([GONE]);
    write("two");
    await pass(4_000);
    expect(banners()).toEqual([]);
    expect(model().text).toBe("two");
  });

  it("writes a deleted file again and goes on following it", async () => {
    await open();
    type("mine");
    write(null);
    await pass(4_000);
    const seen: string[] = [];
    const drawn = new MutationObserver((all) => seen.push(...all.flatMap((r) => [...r.addedNodes]).map((n) => n.textContent ?? "")));
    drawn.observe(document.body, { childList: true, subtree: true });
    await press("Save it again");
    drawn.disconnect();
    expect(seen.filter((x) => x.includes(GONE))).toEqual([]); // no banner flashes by
    expect(text).toBe("mine");
    await pass(4_000);
    expect(banners()).toEqual([]);
    expect(dot()).toBe(false);
    write("theirs");
    await pass(4_000);
    expect(model().text).toBe("theirs");
  });

  it("does not write over a file that came back before Save it again", async () => {
    await open();
    write(null);
    await pass(4_000);
    write("theirs");
    await press("Save it again");
    expect(text).toBe("theirs");
    expect(banners()).toEqual([CONFLICT]);
    expect(model().text).toBe("one");
  });

  it("keeps the unsaved text and its base when the tab is left while a read runs", async () => {
    const view = await open();
    type("mine");
    const release = slow(api.Read);
    write("two");
    await pass();
    view.unmount();
    await release();
    expect(draftOf(KEY)).toMatchObject({ text: "mine", base: "v:one" });
    await open();
    expect(model().text).toBe("mine");
    expect(banners()).toEqual([CHANGED]);
  });
});
