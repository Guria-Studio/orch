// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { FileContent } from "../models";

// A file tab with unsaved text whose file on disk cannot be shown (F25.2.T2):
// the text is never hidden behind the reason.
const read = vi.hoisted(() => vi.fn());
const mounts = vi.hoisted(() => ({ count: 0 }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: { Read: read } }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
// Monaco's editor as a textarea that starts from the draft, with a button for
// what FileEditor does once a save went through.
vi.mock("./FileEditor", async () => {
  const { dropDraft, openingText } = await import("../editor");
  const { useEffect } = await import("react");
  return {
    default: ({ root, path, file, onDisk }: { root: string; path: string; file: FileContent; onDisk: (text: string, version: string) => void }) => {
      const key = `file:${root}:${path}`;
      useEffect(() => void mounts.count++, []);
      return (
        <>
          <textarea aria-label="editor" defaultValue={openingText(key, file.text)} data-file={JSON.stringify(file)} />
          <button type="button" onClick={() => { dropDraft(key); onDisk("saved", "v9"); }}>save</button>
        </>
      );
    },
  };
});

import { draftOf, dirtyKeys, dropDraft, keepDraft } from "../editor";
import { toasts } from "../toasts";
import { FileView } from "./Files";

const ROOT = "/r";
const NOT_SHOWN = "The file on disk cannot be shown here. These are your unsaved changes";
const EMPTY: FileContent = { text: "", binary: false, truncated: false, size: 0, version: "" };
const content = (more: Partial<FileContent> = {}): FileContent => ({ text: "on disk\n", binary: false, truncated: false, size: 8, version: "v1", ...more });
const type = (path: string, text = "typed\n") => keepDraft(`file:${ROOT}:${path}`, { root: ROOT, path, text, base: "v0" });
const editor = () => screen.queryByRole<HTMLTextAreaElement>("textbox", { name: "editor" });

async function show(path = "a.ts") {
  const view = render(<FileView root={ROOT} path={path} onOpenFile={() => {}} />);
  await act(async () => {});
  return view;
}

beforeEach(async () => {
  mounts.count = 0;
  await import("./FileEditor");
});
afterEach(() => {
  cleanup();
  for (const k of dirtyKeys()) dropDraft(k);
  read.mockReset();
  toasts.clear();
});

const cases: [string, () => void, string, RegExp][] = [
  ["cannot be read", () => read.mockRejectedValue(new Error("open a.ts: no such file")), "open a.ts: no such file", /open a\.ts: no such file/],
  ["is binary now", () => read.mockResolvedValue(content({ text: "", binary: true, size: 2048 })), NOT_SHOWN, /Binary file \(2,048 bytes\)/],
  ["is over the limit now", () => read.mockResolvedValue(content({ truncated: true, size: 3_000_000, version: "" })), NOT_SHOWN, /Only the first megabyte of 3,000,000 bytes is shown/],
];

describe.each(cases)("a file that %s", (_, answer, reason, today) => {
  it("shows the unsaved text in the editor, under the reason", async () => {
    answer();
    type("a.ts");
    await show();
    expect(editor()?.value).toBe("typed\n");
    expect(JSON.parse(editor()!.dataset.file!)).toEqual(EMPTY);
    expect(screen.getByRole("alert").textContent).toBe(reason);
    expect(draftOf(`file:${ROOT}:a.ts`)?.base).toBe("v0"); // what the save's conflict check goes by
    expect(toasts.snapshot().visible).toEqual([]); // said once
  });

  it("shows what it always did without unsaved text", async () => {
    answer();
    await show();
    expect(editor()).toBeNull();
    expect(screen.getByText(today)).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("no longer gives the reason once the text is saved, in the same editor", async () => {
    answer();
    type("a.ts");
    await show();
    fireEvent.click(screen.getByRole("button", { name: "save" }));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(JSON.parse(editor()!.dataset.file!)).toEqual({ ...EMPTY, text: "saved", version: "v9", size: 5 });
    expect(mounts.count).toBe(1);
  });

  it("opens markdown on the editor too, not on its reader", async () => {
    answer();
    type("a.md");
    await show("a.md");
    expect(editor()?.value).toBe("typed\n");
    expect(screen.getByRole("alert").textContent).toBe(reason);
  });
});

it("a failed read without unsaved text is still a toast as well", async () => {
  read.mockRejectedValue(new Error("connection reset"));
  await show();
  expect(toasts.snapshot().visible.map((x) => x.text)).toEqual(["connection reset"]);
});

describe("a file that reads well", () => {
  it("drops its draft when they are the same: it was saved just before the app ended", async () => {
    read.mockResolvedValue(content());
    type("a.ts", "on disk\n");
    await show();
    expect(draftOf(`file:${ROOT}:a.ts`)).toBeUndefined();
    expect(editor()?.value).toBe("on disk\n");
    expect(JSON.parse(editor()!.dataset.file!)).toEqual(content());
  });

  it("keeps a draft that differs, with the version it started from", async () => {
    read.mockResolvedValue(content());
    type("a.ts");
    await show();
    expect(draftOf(`file:${ROOT}:a.ts`)).toEqual({ root: ROOT, path: "a.ts", text: "typed\n", base: "v0" });
    expect(editor()?.value).toBe("typed\n");
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

it("an answer that arrives after another file is shown is not that file's", async () => {
  let late = (_: FileContent) => {};
  read.mockImplementation((_root: string, path: string) => (path === "a.ts" ? new Promise((r) => (late = r)) : Promise.resolve(content({ text: "b\n" }))));
  const view = await show("a.ts");
  view.rerender(<FileView root={ROOT} path="b.ts" onOpenFile={() => {}} />);
  await act(async () => {});
  await act(async () => late(content({ text: "a\n" })));
  expect(JSON.parse(editor()!.dataset.file!).text).toBe("b\n");
});
