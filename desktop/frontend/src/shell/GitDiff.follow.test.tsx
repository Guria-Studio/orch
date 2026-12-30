// @vitest-environment jsdom
import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  Diff: vi.fn(),
  watchFile: vi.fn(),
  stop: vi.fn(),
  changed: null as null | (() => void),
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Git: { Diff: h.Diff }, Files: {} }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("../gitHighlight", () => ({ tokenLines: () => Promise.resolve(null) }));
vi.mock("../fileWatch", () => ({ fileWatch: { watchFile: h.watchFile } }));
vi.mock("./WorktreeWriteGuard", () => ({ useWorktreeGuard: () => ({ guard: (f: () => void) => f(), banner: null }) }));

import { GIT_STATUS_EVENT } from "../scm";
import { setLanguage } from "../i18n";
import { GitDiffView } from "./GitDiff";

const line = (kind: string, text: string, n: number) => ({ kind, text, oldNo: kind === "add" ? 0 : n, newNo: kind === "del" ? 0 : n });
const diff = (lines: ReturnType<typeof line>[], extra: object = {}) => ({
  path: "a.txt",
  status: "modified",
  staged: false,
  binary: false,
  tooLarge: false,
  truncated: false,
  patchHeader: "",
  diffHash: JSON.stringify(lines),
  context: 10,
  added: 1,
  deleted: 0,
  hunks: [{ header: "@@ -1 +1 @@", lines }],
  ...extra,
});
const first = diff([line("context", "keep me", 1), line("add", "one", 2)]);
const second = diff([line("add", "above", 1), line("context", "keep me", 2), line("add", "two", 3)]);

beforeEach(() => {
  h.watchFile.mockImplementation((_root: string, _path: string, _held: unknown, on: () => void) => {
    h.changed = on;
    return h.stop;
  });
});
afterEach(() => {
  cleanup();
  setLanguage("en");
  vi.resetAllMocks();
  h.changed = null;
});

const mount = (staged = false) => render(<GitDiffView root="/r" path="a.txt" staged={staged} onOpenFile={() => {}} onOpenDiff={() => {}} />);
const settle = () => act(async () => new Promise((r) => setTimeout(r, 0)));
const status = (over: object) => ({ head: "abc", staged: [], changes: [], untracked: [], conflicted: [], ...over });
const tell = (s: object, root = "/r") => act(async () => void window.dispatchEvent(new CustomEvent(GIT_STATUS_EVENT, { detail: { root, status: s } })));

describe("the open diff follows its file", () => {
  it("reads again when the file changes on disk, keeping the rows that did not change and showing no loading", async () => {
    h.Diff.mockResolvedValueOnce(first);
    mount();
    const row = (await screen.findByText("keep me")).closest("tr")!;
    expect(h.watchFile).toHaveBeenCalledWith("/r", "a.txt", expect.any(Function), expect.any(Function));
    let answer!: (d: unknown) => void;
    h.Diff.mockReturnValueOnce(new Promise((r) => (answer = r)));
    act(() => h.changed!());
    expect(screen.queryByText("Loading the diff…")).toBeNull();
    expect(screen.getByText("one")).toBeTruthy();
    await act(async () => answer(second));
    await settle();
    expect(screen.getByText("two")).toBeTruthy();
    expect(screen.getByText("keep me").closest("tr")).toBe(row);
  });

  it("keeps what is shown when the read the watcher asked for fails", async () => {
    h.Diff.mockResolvedValueOnce(first).mockRejectedValueOnce(new Error("busy"));
    mount();
    await screen.findByText("one");
    await act(async () => h.changed!());
    expect(screen.getByText("one")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });

  it("stops watching when the diff is no longer shown", async () => {
    h.Diff.mockResolvedValue(first);
    const view = mount();
    await screen.findByText("one");
    view.unmount();
    expect(h.stop).toHaveBeenCalled();
  });

  it("does not watch the working file for a staged diff", async () => {
    h.Diff.mockResolvedValue(first);
    mount(true);
    await screen.findByText("one");
    expect(h.watchFile).not.toHaveBeenCalled();
  });

  it("reads again when a status read moves the file between the lists, and not otherwise", async () => {
    h.Diff.mockResolvedValue(first);
    mount(true);
    await screen.findByText("one");
    const entry = { path: "a.txt", status: "modified" };
    await tell(status({ staged: [entry], changes: [entry] }));
    await tell(status({ staged: [entry], changes: [entry] }));
    await tell(status({ staged: [entry] }), "/other");
    expect(h.Diff).toHaveBeenCalledTimes(1);
    await tell(status({ staged: [entry] })); // staged again from a terminal
    expect(h.Diff).toHaveBeenCalledTimes(2);
    await tell(status({ head: "def" })); // committed
    expect(h.Diff).toHaveBeenCalledTimes(3);
  });
});

describe("the diff's toolbar in a narrow pane", () => {
  it("wraps to more lines, so that no action is cut off", async () => {
    h.Diff.mockResolvedValue(first);
    mount();
    await settle();
    const stage = screen.getByRole("button", { name: "Stage file" });
    const actions = stage.parentElement!;
    for (const name of ["Previous change", "Next change", "Open file", "Refresh"]) expect(actions.contains(screen.getByRole("button", { name }))).toBe(true);
    for (const box of [actions, actions.parentElement!]) {
      expect(box.className).toContain("flex-wrap");
      expect(box.className).not.toMatch(/(^|\s)h-9(\s|$)/);
    }
    expect(stage.className).toContain("whitespace-nowrap");
  });
});
