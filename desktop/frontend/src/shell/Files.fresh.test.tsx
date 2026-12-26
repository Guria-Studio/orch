// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { FileContent, FreshRequest } from "../models";
import { qualify } from "../hosts";
import type { ServersState } from "../servers";

// Expanded folders and the shown file follow the disk: the window asks
// Files.Fresh every two seconds and lists or reads again only what changed,
// without moving what the person has open, selected or half typed.
const api = vi.hoisted(() => ({
  List: vi.fn(),
  Capabilities: vi.fn(),
  Find: vi.fn(),
  Fresh: vi.fn(),
  Read: vi.fn(),
  Image: vi.fn(),
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
// The editor as a textarea of the text it opened with (FileEditor.fresh.test.tsx
// has the real one). It shows the file it is given; save is what a save does.
const editor = vi.hoisted(() => ({ mounts: 0, save: (_text: string, _version: string) => {} }));
vi.mock("./FileEditor", async () => {
  const { openingText } = await import("../editor");
  const { useEffect } = await import("react");
  return {
    default: ({ root, path, file, gone, onDisk }: { root: string; path: string; file: FileContent; gone?: boolean; onDisk: (text: string, version: string) => void }) => {
      useEffect(() => void editor.mounts++, []);
      editor.save = onDisk;
      return <textarea aria-label="editor" defaultValue={openingText(`file:${root}:${path}`, file.text)} data-text={file.text} data-version={file.version} data-gone={String(!!gone)} />;
    },
  };
});

import { dirtyKeys, dropDraft, draftOf, keepDraft } from "../editor";
import { toasts } from "../toasts";
import { FileTree, FileView } from "./Files";

const entry = (path: string, dir = false) => ({ name: path.split("/").pop()!, path, dir });
let listings: Record<string, ReturnType<typeof entry>[]>;
let files: Record<string, { stamp: string; version: string }>; // one that is not here is gone

beforeEach(async () => {
  await import("./FileEditor");
  editor.mounts = 0;
  files = {};
  vi.useFakeTimers();
  listings = {
    "": [entry("lib", true), entry("a.go"), entry("b.go")],
    lib: [entry("lib/x.go")],
  };
  api.List.mockImplementation(async (_root: string, rel: string) => [...(listings[rel] ?? [])]);
  api.Capabilities.mockResolvedValue({ reveal: false, trash: false, apps: [] });
  // As Go does: only the files and folders that are not what the stamp says.
  api.Fresh.mockImplementation(async (_root: string, req: FreshRequest) => ({
    files: (req.files ?? []).flatMap((f) => {
      const now = files[f.path];
      if (!now) return [{ path: f.path, stamp: "", version: "", gone: true }];
      return now.stamp === f.stamp ? [] : [{ path: f.path, ...now, gone: false }];
    }),
    truncated: false,
    filesSeen: 0,
    dirsSeen: req.dirs?.length ?? 0,
    dirs: (req.dirs ?? []).flatMap((d) => {
      const stamp = JSON.stringify(listings[d.path]);
      return stamp === d.stamp ? [] : [{ path: d.path, stamp, gone: false }];
    }),
  }));
});

afterEach(() => {
  cleanup();
  for (const k of dirtyKeys()) dropDraft(k);
  toasts.clear();
  vi.useRealTimers();
  vi.resetAllMocks();
});

const pass = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms).then(() => {}));
const row = (name: string) => screen.getByRole("treeitem", { name });
const toggle = async (name: string) => {
  fireEvent.click(within(row(name)).getByRole("button"));
  await pass();
};
const calls = (rel: string) => api.List.mock.calls.filter(([, r]) => r === rel).length;
const asked = () => (api.Fresh.mock.calls[api.Fresh.mock.calls.length - 1][1] as FreshRequest).dirs!.map((d) => d.path);
const busy = () => screen.getByRole("button", { name: "Refresh files" }).getAttribute("aria-busy");

const servers = (state: string) => ({ servers: [{ id: "s1", name: "alpha", target: "me@alpha", state, step: "", progress: 0, lastContact: "10:42", os: "", arch: "", home: "" }] }) as unknown as ServersState;

// The tree of a root of its own (the window's watch outlives a test), with lib open and its first answers in.
async function open(root: string) {
  const view = render(<FileTree root={root} selected="" onOpen={() => {}} />);
  await pass();
  await toggle("lib");
  await pass(4_000);
  return view;
}

describe("the file tree follows the disk", () => {
  it("shows a file made in an expanded folder, listing only that folder", async () => {
    await open("/work/made");
    const [root, lib] = [calls(""), calls("lib")];

    listings.lib = [entry("lib/x.go"), entry("lib/y.go")];
    await pass(2_000);

    expect(row("y.go")).toBeTruthy();
    expect(calls("lib")).toBe(lib + 1);
    expect(calls("")).toBe(root);
    await pass(4_000);
    expect(calls("lib")).toBe(lib + 1); // nothing more changed
  });

  it("does not ask about a folded folder", async () => {
    await open("/work/folded");
    expect(asked().sort()).toEqual(["", "lib"]);

    await toggle("lib");
    await pass(2_000);

    expect(asked()).toEqual([""]);
  });

  it("does not wait for its own listings before the Refresh button stops", async () => {
    await open("/work/spin");
    api.List.mockImplementationOnce(() => new Promise(() => {})); // lib's, asked by the poll, never answers
    listings.lib = [entry("lib/x.go"), entry("lib/y.go")];
    await pass(2_000);

    fireEvent.click(screen.getByRole("button", { name: "Refresh files" }));
    await pass();

    expect(busy()).toBe("false");
  });

  it("keeps the selection and a name being typed", async () => {
    await open("/work/typing");
    fireEvent.click(within(row("a.go")).getByRole("button"), { metaKey: true });
    fireEvent.contextMenu(within(row("b.go")).getByRole("button"));
    fireEvent.click(screen.getByRole("menuitem", { name: "Rename" }));
    const field = screen.getByDisplayValue("b.go") as HTMLInputElement;
    fireEvent.change(field, { target: { value: "half-ty" } });

    listings[""] = [entry("lib", true), entry("0.go"), entry("a.go"), entry("b.go")];
    await pass(2_000);

    expect(row("0.go")).toBeTruthy();
    expect(screen.getByDisplayValue("half-ty")).toBe(field);
    expect(row("a.go").getAttribute("aria-selected")).toBe("true");
    expect(row("lib").getAttribute("aria-expanded")).toBe("true");
  });

  it("keeps the rows when listing a changed folder fails", async () => {
    await open("/work/fails");
    api.List.mockRejectedValue(new Error("boom"));
    listings.lib = [];
    await pass(2_000);

    expect(row("x.go")).toBeTruthy();
    expect(screen.queryByTitle(/boom/)).toBeNull();
  });

  it.each([
    { gone: "a file", path: "a.go", rows: [entry("lib", true), entry("b.go")] },
    { gone: "the folder around it", path: "x.go", rows: [entry("a.go"), entry("b.go")] },
  ])("keeps the tree in the Tab order when $gone with the focus is deleted", async ({ path, rows }) => {
    await open(`/work/focus/${path}`);
    act(() => row(path).focus());

    listings[""] = rows;
    await pass(2_000);

    expect(screen.queryByRole("treeitem", { name: path })).toBeNull();
    expect(screen.getAllByRole("treeitem").filter((r) => r.tabIndex === 0)).toHaveLength(1);
  });

  it("does not let a slow listing undo a newer one", async () => {
    await open("/work/slow");
    let release = () => {};
    api.List.mockImplementationOnce(() => new Promise((ok) => (release = () => ok([entry("lib/old.go")]))));
    listings.lib = [entry("lib/old.go")];
    await pass(2_000);
    listings.lib = [entry("lib/new.go")];
    await pass(2_000);

    release();
    await pass();

    expect(row("new.go")).toBeTruthy();
    expect(screen.queryByRole("treeitem", { name: "old.go" })).toBeNull();
  });

  it("does not ask about an offline server's folder", async () => {
    const root = qualify("s1", "/srv/app");
    const tree = (state: string) => <FileTree root={root} selected="" onOpen={() => {}} servers={servers(state)} />;
    const view = render(tree("offline"));
    await pass(4_000);
    expect(api.Fresh).not.toHaveBeenCalled();

    view.rerender(tree("connected"));
    await pass(2_000);
    expect(api.Fresh).toHaveBeenCalled();
    view.rerender(tree("offline"));
    api.Fresh.mockClear();
    await pass(4_000);
    expect(api.Fresh).not.toHaveBeenCalled();
  });
});

describe("the shown file follows the disk", () => {
  const GONE = "This file was deleted or moved on disk. Its text stays here only until you leave this tab.";
  const GONE_UNSAVED = "This file was deleted or moved on disk. Your unsaved changes are still here.";
  const DRAFT_ONLY = "The file on disk cannot be shown here. These are your unsaved changes";
  const REMOTE = qualify("s1", "/srv/app");
  const text = (t: string, version = `v:${t}`, more: Partial<FileContent> = {}): FileContent => ({ text: t, version, size: t.length, binary: false, truncated: false, ...more });
  const big = (t: string) => text(t, "", { truncated: true, size: 3_000_000 });
  let stamps = 0;
  // Puts a file on the disk, as Read and Fresh both see it.
  const put = (path: string, f: FileContent) => {
    files[path] = { stamp: `s${++stamps}`, version: f.version };
    api.Read.mockImplementation(async () => f);
  };
  // The next call of fn works at once and answers when released.
  const slow = (fn: ReturnType<typeof vi.fn>) => {
    const answer = (fn.getMockImplementation() as () => Promise<unknown>)();
    let release = () => {};
    fn.mockImplementationOnce(() => new Promise<void>((ok) => (release = ok)).then(() => answer));
    return () => act(async () => release());
  };
  const view = (path: string, state = "", root = state ? REMOTE : "/work/file") => <FileView root={root} path={path} onOpenFile={() => {}} servers={state ? servers(state) : undefined} />;
  const show = async (path: string, state = "") => {
    const v = render(view(path, state));
    await pass();
    await pass(2_000);
    return v;
  };
  const box = () => screen.queryByRole<HTMLTextAreaElement>("textbox", { name: "editor" });
  const alerts = () => screen.queryAllByRole("alert").map((a) => a.textContent);
  const spins = () => document.querySelector(".animate-spin") !== null;
  const watched = () => api.Fresh.mock.calls.flatMap(([, req]) => (req as FreshRequest).files ?? []).map((f) => f.path);

  it("reads a changed text file again, with no spinner and the same editor", async () => {
    put("a.ts", text("one"));
    await show("a.ts");
    const was = box();
    put("a.ts", text("two"));
    const release = slow(api.Read);
    await pass(2_000);
    expect(spins()).toBe(false);
    expect(box()!.dataset.text).toBe("one");
    await release();

    expect(box()).toBe(was);
    expect(box()!.dataset).toMatchObject({ text: "two", version: "v:two", gone: "false" });
    expect(editor.mounts).toBe(1);
    expect(api.Read).toHaveBeenCalledTimes(2);
    await pass(6_000);
    expect(api.Read).toHaveBeenCalledTimes(2); // nothing more changed
  });

  it("reads one at a time, and once more when it was told again meanwhile", async () => {
    put("a.ts", text("one"));
    await show("a.ts");
    put("a.ts", text("two"));
    const release = slow(api.Read);
    await pass(2_000);
    put("a.ts", text("three"));
    await pass(6_000); // told at each tick
    expect(api.Read).toHaveBeenCalledTimes(2);
    await release();
    await pass();
    expect(api.Read).toHaveBeenCalledTimes(3);
    expect(box()!.dataset.text).toBe("three");
  });

  it("drops an answer that arrives after a save", async () => {
    put("a.ts", text("one"));
    await show("a.ts");
    put("a.ts", text("two"));
    const release = slow(api.Read);
    await pass(2_000);
    put("a.ts", text("saved"));
    await act(async () => editor.save("saved", "v:saved"));
    await release();
    await pass(4_000);
    expect(box()!.dataset).toMatchObject({ text: "saved", version: "v:saved" });
  });

  it("drops an answer that arrives with the save, before the save is drawn", async () => {
    put("a.ts", text("one"));
    await show("a.ts");
    let answer = (_: FileContent) => {};
    put("a.ts", text("two"));
    api.Read.mockImplementationOnce(() => new Promise((ok) => (answer = ok)));
    await pass(2_000);
    put("a.ts", text("saved"));
    await act(async () => {
      editor.save("saved", "v:saved");
      answer(text("two"));
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });
    expect(box()!.dataset).toMatchObject({ text: "saved", version: "v:saved" });
    await pass(4_000);
    expect(api.Read).toHaveBeenCalledTimes(2); // not shown, so no third read had to put it right
  });

  it("knows a save's version at once, before it is drawn", async () => {
    put("a.ts", text("one"));
    await show("a.ts");
    let answer = (_: unknown) => {};
    api.Fresh.mockImplementationOnce(() => new Promise((ok) => (answer = ok)));
    await pass(2_000);
    put("a.ts", text("saved"));
    await act(async () => {
      editor.save("saved", "v:saved");
      answer({ files: [{ path: "a.ts", stamp: "s", version: "v:saved", gone: false }], dirs: [], truncated: false });
      for (let i = 0; i < 10; i++) await Promise.resolve();
    });
    expect(api.Read).toHaveBeenCalledTimes(1);
  });

  it("keeps the text when reading fails, and reads again", async () => {
    put("a.ts", text("one"));
    await show("a.ts");
    put("a.ts", text("two"));
    api.Read.mockRejectedValueOnce(new Error("boom"));
    await pass(2_000);
    expect(box()!.dataset.text).toBe("one");
    expect(alerts()).toEqual([]);
    expect(toasts.snapshot().visible).toEqual([]);
    await pass(2_000);
    expect(box()!.dataset.text).toBe("two");
  });

  it("shows the new text in the markdown reader, where it was scrolled", async () => {
    put("a.md", text("# One"));
    await show("a.md");
    const scroller = screen.getByRole("heading", { name: "One" }).closest<HTMLElement>(".overflow-auto")!;
    scroller.scrollTop = 120;
    put("a.md", text("# Two"));
    await pass(2_000);
    expect(screen.getByRole("heading", { name: "Two" }).closest(".overflow-auto")).toBe(scroller);
    delete files["a.md"];
    await pass(4_000);
    expect(alerts()).toEqual([GONE]);
    expect(screen.getByRole("heading", { name: "Two" }).closest(".overflow-auto")).toBe(scroller);
    expect(scroller.scrollTop).toBe(120);
    // Unsaved text, which the reader shows too, outlives the tab.
    cleanup();
    keepDraft("file:/work/file:a.md", { root: "/work/file", path: "a.md", text: "# Mine", base: "v:# Two" });
    put("a.md", text("# Two"));
    await show("a.md");
    delete files["a.md"];
    await pass(4_000);
    expect(screen.getByRole("heading", { name: "Mine" })).toBeTruthy();
    expect(alerts()).toEqual([GONE_UNSAVED]);
    dropDraft("file:/work/file:a.md");
  });

  it("shows the new text of a file too large to edit, and says when it is gone", async () => {
    put("a.log", big("first"));
    await show("a.log");
    const scroller = screen.getByText("first").closest<HTMLElement>(".overflow-auto")!;
    put("a.log", big("second"));
    await pass(2_000);
    expect(screen.getByText("second").closest(".overflow-auto")).toBe(scroller);
    delete files["a.log"];
    await pass(4_000);
    expect(alerts()).toEqual([GONE]);
    expect(screen.getByText("second")).toBeTruthy();
  });

  it("keeps the text of a deleted file and says so, until it is back", async () => {
    put("a.ts", text("one"));
    await show("a.ts");
    delete files["a.ts"];
    await pass(4_000);
    expect(box()!.dataset).toMatchObject({ text: "one", gone: "true" });

    put("a.ts", text("one"));
    api.Read.mockRejectedValueOnce(new Error("boom")); // nothing asks again: it is the version shown
    await pass(4_000);
    expect(box()!.dataset).toMatchObject({ text: "one", gone: "false" });
    expect(editor.mounts).toBe(1);
  });

  it("does not follow a file that did not read, whose unsaved text is shown", async () => {
    keepDraft("file:/work/file:a.ts", { root: "/work/file", path: "a.ts", text: "mine", base: "v:one" });
    api.Read.mockRejectedValue(new Error("open a.ts: no such file"));
    await show("a.ts");
    await pass(6_000);
    expect(alerts()).toEqual(["open a.ts: no such file"]);
    expect(api.Read).toHaveBeenCalledTimes(1);
    expect(api.Fresh).not.toHaveBeenCalled();
    // Once it is saved there is a file to follow.
    dropDraft("file:/work/file:a.ts");
    put("a.ts", text("mine"));
    await act(async () => editor.save("mine", "v:mine"));
    put("a.ts", text("two"));
    await pass(4_000);
    expect(alerts()).toEqual([]);
    expect(box()!.dataset.text).toBe("two");
  });

  it("does not go on saying gone once the file is saved again", async () => {
    put("a.ts", text("one"));
    await show("a.ts");
    delete files["a.ts"];
    await pass(4_000);
    put("a.ts", text("one"));
    await act(async () => editor.save("one", "v:one"));
    expect(box()!.dataset.gone).toBe("false");
  });

  const unshowable: [string, FileContent, RegExp][] = [
    ["binary", text("", "v:bin", { binary: true, size: 2048 }), /Binary file/],
    ["too large", big("first megabyte"), /Only the first megabyte/],
  ];
  describe.each(unshowable)("a file that is %s by now", (_, now, notice) => {
    it("is shown as such without unsaved text", async () => {
      put("a.ts", text("one"));
      await show("a.ts");
      put("a.ts", now);
      await pass(2_000);
      expect(box()).toBeNull();
      expect(screen.getByText(notice)).toBeTruthy();
      put("a.ts", text("two"));
      await pass(2_000);
      expect(box()!.dataset.text).toBe("two");
    });

    it("leaves unsaved text in the same editor, with the reason above it", async () => {
      put("a.ts", text("one"));
      await show("a.ts");
      const was = box();
      keepDraft("file:/work/file:a.ts", { root: "/work/file", path: "a.ts", text: "mine", base: "v:one" });
      put("a.ts", now);
      await pass(4_000);
      expect(box()).toBe(was);
      expect(alerts()).toEqual([DRAFT_ONLY]);
      const reads = api.Read.mock.calls.length;
      await pass(6_000);
      expect(api.Read).toHaveBeenCalledTimes(reads); // not at each tick
      put("a.ts", text("two"));
      await pass(2_000);
      expect(box()).toBe(was);
      expect(box()!.dataset).toMatchObject({ text: "two", version: "v:two" });
      expect(alerts()).toEqual([]);
      expect(draftOf("file:/work/file:a.ts")?.text).toBe("mine");
    });

    it("does not hide a text typed as the answer arrived", async () => {
      put("a.ts", text("one"));
      await show("a.ts");
      const was = box();
      put("a.ts", now);
      const release = slow(api.Read);
      await pass(2_000);
      await act(async () => {
        void release();
        for (let i = 0; i < 10; i++) await Promise.resolve();
        keepDraft("file:/work/file:a.ts", { root: "/work/file", path: "a.ts", text: "mine", base: "v:one" });
      });
      expect(box()).toBe(was);
      expect(alerts()).toEqual([DRAFT_ONLY]);
    });
  });

  it("drops the answer of a file whose tab shows another one by now", async () => {
    put("a.ts", text("one"));
    const v = await show("a.ts");
    put("a.ts", text("two"));
    const release = slow(api.Read);
    await pass(2_000);
    put("b.ts", text("of b"));
    v.rerender(view("b.ts"));
    await pass();
    await release();
    expect(box()!.dataset.text).toBe("of b");
    api.Fresh.mockClear();
    await pass(2_000);
    expect(new Set(watched())).toEqual(new Set(["b.ts"]));
  });

  it("stops asking when it is unmounted, and does not read for an answer on its way", async () => {
    put("a.ts", text("one"));
    const v = await show("a.ts");
    let answer = (_: unknown) => {};
    api.Fresh.mockImplementationOnce(() => new Promise((ok) => (answer = ok)));
    await pass(2_000);
    v.unmount();
    await act(async () => answer({ files: [{ path: "a.ts", stamp: "s", version: "v:two", gone: false }], dirs: [], truncated: false }));
    api.Fresh.mockClear();
    await pass(6_000);
    expect(api.Fresh).not.toHaveBeenCalled();
    expect(api.Read).toHaveBeenCalledTimes(1);
  });

  it("does not ask about a PDF", async () => {
    api.Image.mockReturnValue(new Promise(() => {}));
    await show("a.pdf");
    await pass(4_000);
    expect(api.Fresh).not.toHaveBeenCalled();
  });

  describe("an image", () => {
    const img = () => screen.getByRole<HTMLImageElement>("img", { name: "a.png" });
    const paint = (src: string) => {
      files["a.png"] = { stamp: `s${++stamps}`, version: `v:${src}` };
      api.Image.mockImplementation(async () => src);
    };

    it("keeps the old picture until the new one is in, and its zoom", async () => {
      paint("data:one");
      await show("a.png");
      fireEvent.click(screen.getByRole("button", { name: "Actual size" }));
      const was = img();
      paint("data:two");
      const release = slow(api.Image);
      await pass(2_000);
      expect(img().getAttribute("src")).toBe("data:one");
      expect(spins()).toBe(false);
      await release();
      expect(img()).toBe(was);
      expect(img().getAttribute("src")).toBe("data:two");
      expect(screen.getByRole("button", { name: "Fit" })).toBeTruthy();
    });

    it("keeps the old picture when the new one does not load", async () => {
      paint("data:one");
      await show("a.png");
      paint("data:two");
      api.Image.mockRejectedValueOnce(new Error("boom"));
      await pass(4_000);
      expect(img().getAttribute("src")).toBe("data:one");
      expect(toasts.snapshot().visible).toEqual([]);
    });

    it("is not replaced by the one shown before it, which answers late", async () => {
      let late = (_: string) => {};
      api.Image.mockImplementation((_root: string, path: string) => (path === "a.png" ? Promise.resolve("data:a") : new Promise((ok) => (late = ok))));
      const v = render(view("slow.png"));
      await pass();
      v.rerender(view("a.png"));
      await pass();
      await act(async () => late("data:slow"));
      expect(img().getAttribute("src")).toBe("data:a");
    });

    it("of a server is loaded again when the server is back", async () => {
      paint("data:one");
      const v = await show("a.png", "connected");
      v.rerender(view("a.png", "offline"));
      paint("data:two");
      await pass(4_000);
      expect(api.Image).toHaveBeenCalledTimes(1);
      v.rerender(view("a.png", "connected"));
      await pass();
      expect(img().getAttribute("src")).toBe("data:two");
      expect(api.Image).toHaveBeenCalledTimes(2);
    });
  });

  describe("on a server", () => {
    it("is not asked about while the server is offline", async () => {
      put("a.ts", text("one"));
      const v = await show("a.ts", "offline");
      await pass(4_000);
      expect(box()!.dataset.text).toBe("one"); // the page may hear late of a connection
      expect(api.Fresh).not.toHaveBeenCalled();

      v.rerender(view("a.ts", "connected"));
      put("a.ts", text("two"));
      await pass(2_000);
      expect(box()!.dataset.text).toBe("two");
      v.rerender(view("a.ts", "offline"));
      api.Fresh.mockClear();
      await pass(4_000);
      expect(api.Fresh).not.toHaveBeenCalled();
    });

    it("drops what a read answers after the server went offline, and reads again when it is back", async () => {
      put("a.ts", text("one"));
      const v = await show("a.ts", "connected");
      put("a.ts", text("two"));
      const release = slow(api.Read);
      await pass(2_000);
      v.rerender(view("a.ts", "offline"));
      await release();
      expect(box()!.dataset.text).toBe("one");
      v.rerender(view("a.ts", "connected"));
      await pass(2_000);
      expect(box()!.dataset.text).toBe("two");
    });

    it("no longer says gone of a file that came back while the server was away", async () => {
      put("a.ts", text("one"));
      const v = await show("a.ts", "connected");
      delete files["a.ts"];
      await pass(4_000);
      expect(box()!.dataset.gone).toBe("true");
      v.rerender(view("a.ts", "offline"));
      put("a.ts", text("one"));
      v.rerender(view("a.ts", "connected"));
      await pass(4_000);
      expect(box()!.dataset.gone).toBe("false");
    });

    it("reads a file too large to compare again when the server is back, and one with a version only if it changed", async () => {
      put("a.log", big("first"));
      const v = await show("a.log", "connected");
      v.rerender(view("a.log", "offline"));
      put("a.log", big("second"));
      v.rerender(view("a.log", "connected"));
      await pass();
      expect(screen.getByText("second")).toBeTruthy();
      put("a.log", big("third"));
      await pass(2_000);
      expect(screen.getByText("third")).toBeTruthy();
      cleanup();

      put("a.ts", text("one"));
      const w = await show("a.ts", "connected");
      api.Read.mockClear();
      w.rerender(view("a.ts", "offline"));
      w.rerender(view("a.ts", "connected"));
      await pass(4_000);
      expect(api.Read).not.toHaveBeenCalled();
    });

    const KEY = `file:${REMOTE}:a.ts`;
    const OFFLINE = "alpha is offline";
    const mine = () => keepDraft(KEY, { root: REMOTE, path: "a.ts", text: "mine", base: "v:one" });

    it("reads the file of a saved draft once the server connects, keeps the text and loses the reason", async () => {
      mine();
      api.Read.mockRejectedValue(new Error(OFFLINE));
      const v = await show("a.ts", "offline");
      expect(alerts()).toEqual([OFFLINE]);
      await pass(4_000);
      expect(api.Read).toHaveBeenCalledTimes(1);

      put("a.ts", text("two"));
      const release = slow(api.Read);
      v.rerender(view("a.ts", "connected"));
      await pass(4_000);
      expect(alerts()).toEqual([OFFLINE]); // until the read answers
      expect(box()!.value).toBe("mine");
      expect(api.Fresh).not.toHaveBeenCalled();
      await release();
      expect(alerts()).toEqual([]);
      expect(box()!.value).toBe("mine");
      expect(box()!.dataset).toMatchObject({ text: "two", version: "v:two" });
      expect(draftOf(KEY)).toMatchObject({ text: "mine", base: "v:one" });
      expect(editor.mounts).toBe(1);

      put("a.ts", text("three"));
      await pass(4_000);
      expect(box()!.dataset.text).toBe("three");
    });

    it("reads it too when the server connected while the first read was failing", async () => {
      mine();
      let fail = (_: Error) => {};
      api.Read.mockImplementationOnce(() => new Promise((_, no) => (fail = no)));
      const v = await show("a.ts", "offline");
      put("a.ts", text("two"));
      v.rerender(view("a.ts", "connected"));
      await act(async () => fail(new Error(OFFLINE)));
      await pass();
      expect(alerts()).toEqual([]);
      expect(box()!.dataset.text).toBe("two");
    });

    it("says why when that read fails as well, and tries once per connection", async () => {
      mine();
      api.Read.mockRejectedValue(new Error(OFFLINE));
      const v = await show("a.ts", "offline");
      api.Read.mockRejectedValue(new Error("open a.ts: no such file"));
      v.rerender(view("a.ts", "connected"));
      await pass(4_000);
      expect(alerts()).toEqual(["open a.ts: no such file"]);
      expect(api.Read).toHaveBeenCalledTimes(2);
      expect(box()!.value).toBe("mine");
      v.rerender(view("a.ts", "offline"));
      put("a.ts", text("two"));
      v.rerender(view("a.ts", "connected"));
      await pass();
      expect(alerts()).toEqual([]);
    });

    it("drops that read's answer when a save landed first", async () => {
      mine();
      api.Read.mockRejectedValue(new Error(OFFLINE));
      const v = await show("a.ts", "offline");
      put("a.ts", text("two"));
      const release = slow(api.Read);
      v.rerender(view("a.ts", "connected"));
      await pass();
      dropDraft(KEY);
      put("a.ts", text("mine"));
      await act(async () => editor.save("mine", "v:mine"));
      await release();
      await pass(4_000);
      expect(box()!.dataset).toMatchObject({ text: "mine", version: "v:mine" });
      expect(alerts()).toEqual([]);
    });
  });
});
