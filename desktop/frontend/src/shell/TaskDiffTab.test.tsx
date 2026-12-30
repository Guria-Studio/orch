// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const git = vi.hoisted(() => ({ TaskDiff: vi.fn(), TaskDiffFile: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Git: git }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
// Monaco never loads in jsdom: the editor is a stand-in that shows what it was given.
vi.mock("./TaskDiffEditor", () => ({
  default: ({ path, sides }: { path: string; sides: { Head: { text: string } } }) => <div>{`editor ${path}: ${sides.Head.text}`}</div>,
}));

import { setLanguage } from "../i18n";
import { TaskDiffTab } from "./TaskDiffTab";

const side = (text: string, extra: object = {}) => ({ text, binary: false, tooLarge: false, ...extra });
// A *Coded error as Wails throws it: the Go side's English text, the code and params as its cause.
const coded = (code: string, params: Record<string, string>) => Object.assign(new Error("the Go side's own text"), { cause: { code, params } });
const list = (files: object[]) => ({ source: { kind: "branch" }, baseRef: "main", mergeBase: "mb", head: "hd", files, truncated: false });

afterEach(() => {
  cleanup();
  setLanguage("en");
  git.TaskDiff.mockReset();
  git.TaskDiffFile.mockReset();
});

describe("TaskDiffTab", () => {
  it("lists the changed files and shows the comparison of the one chosen", async () => {
    git.TaskDiff.mockResolvedValue(list([{ status: "M", path: "a.txt" }, { status: "R", path: "e.txt", oldPath: "d.txt" }]));
    git.TaskDiffFile.mockResolvedValue({ Base: side("old"), Head: side("new") });

    render(<TaskDiffTab root="/r" task="T1" />);

    await screen.findByText("a.txt");
    expect(screen.getByText("d.txt → e.txt")).toBeTruthy();
    expect(screen.getByText("Choose a file to compare")).toBeTruthy();

    fireEvent.click(screen.getByText("d.txt → e.txt"));

    await screen.findByText("editor e.txt: new");
    expect(git.TaskDiffFile).toHaveBeenCalledWith("/r", "T1", { status: "R", path: "e.txt", oldPath: "d.txt" }, "mb", "hd");
  });

  it("shows a notice instead of the editor for a binary file", async () => {
    git.TaskDiff.mockResolvedValue(list([{ status: "A", path: "img.png" }]));
    git.TaskDiffFile.mockResolvedValue({ Base: side(""), Head: side("", { binary: true }) });

    render(<TaskDiffTab root="/r" task="T1" />);
    fireEvent.click(await screen.findByText("img.png"));

    await screen.findByText("This file is binary; there is no text to compare");
  });

  it("says why a sandboxed task's folder shows no live changes", async () => {
    git.TaskDiff.mockResolvedValue({ ...list([]), source: { kind: "branch", liveOff: true } });

    render(<TaskDiffTab root="/r" task="T1" />);

    await screen.findByText("With the sandbox on, the live changes in the task's folder are not shown.");
  });

  it("shows the coded reason when the list cannot be built", async () => {
    git.TaskDiff.mockResolvedValue({ ...list([]), errorCode: "git.task_no_source", error: "x", params: { task: "T1" } });

    render(<TaskDiffTab root="/r" task="T1" />);

    await screen.findByText("task T1 has no worktree or branch to compare");
  });

  it("shows a coded rejection of the list in the current language", async () => {
    git.TaskDiff.mockRejectedValue(coded("git.no_base", { base: "main" }));

    render(<TaskDiffTab root="/r" task="T1" />);

    await screen.findByText("the base branch main was not found, on origin or locally: check the base branch in the project configuration");
    expect(screen.queryByText("the Go side's own text")).toBeNull();
  });

  it("shows a translated fallback, not the raw exception, when the list call fails without a code", async () => {
    git.TaskDiff.mockRejectedValue(new Error("boom"));

    render(<TaskDiffTab root="/r" task="T1" />);

    await screen.findByText("The changes could not be loaded");
    expect(screen.queryByText("boom")).toBeNull();
  });

  it("shows a coded rejection of one file in the current language", async () => {
    git.TaskDiff.mockResolvedValue(list([{ status: "M", path: "a.txt" }]));
    git.TaskDiffFile.mockRejectedValue(coded("git.bad_ref", { ref: "zz" }));

    render(<TaskDiffTab root="/r" task="T1" />);
    fireEvent.click(await screen.findByText("a.txt"));

    await screen.findByText("zz is not a valid branch name or commit");
    expect(screen.queryByText("the Go side's own text")).toBeNull();
  });

  it("shows a translated fallback, not the raw exception, when one file's call fails without a code", async () => {
    git.TaskDiff.mockResolvedValue(list([{ status: "M", path: "a.txt" }]));
    git.TaskDiffFile.mockRejectedValue(new Error("boom"));

    render(<TaskDiffTab root="/r" task="T1" />);
    fireEvent.click(await screen.findByText("a.txt"));

    await screen.findByText("This file's comparison could not be loaded");
    expect(screen.queryByText("boom")).toBeNull();
  });

  it("asks Git.TaskDiff again when Refresh is pressed", async () => {
    git.TaskDiff.mockResolvedValueOnce(list([{ status: "M", path: "a.txt" }])).mockResolvedValueOnce(list([{ status: "M", path: "b.txt" }]));

    render(<TaskDiffTab root="/r" task="T1" />);
    await screen.findByText("a.txt");
    fireEvent.click(screen.getByText("Refresh"));

    await screen.findByText("b.txt");
    expect(git.TaskDiff).toHaveBeenCalledTimes(2);
  });

  // The list is a listbox: focus stays on it and aria-activedescendant names
  // the marked option, so a screen reader announces the file Enter will open.
  const listbox = () => screen.getByRole("listbox", { name: "Changed files" });
  const marked = () => screen.getByRole("option", { selected: true });

  it("is a listbox whose arrows mark an option, announce it and stop at the ends, and whose Enter opens it", async () => {
    git.TaskDiff.mockResolvedValue(list([{ status: "M", path: "a.txt" }, { status: "D", path: "b.txt" }]));
    git.TaskDiffFile.mockResolvedValue({ Base: side("old"), Head: side("new") });

    render(<TaskDiffTab root="/r" task="T1" />);
    await screen.findByText("a.txt");
    const box = listbox();
    expect(box.tabIndex).toBe(0);
    expect(screen.queryByRole("option", { selected: true })).toBeNull();

    // Focus marks the first file (nothing was marked), the arrows go on from it.
    act(() => box.focus());
    expect(marked().textContent).toContain("a.txt");
    expect(box.getAttribute("aria-activedescendant")).toBe(marked().id);
    // The option's accessible name says the status in words, not only its letter.
    expect(screen.getByRole("option", { name: "Modified a.txt" })).toBe(marked());

    fireEvent.keyDown(box, { key: "ArrowDown" });
    expect(screen.getByRole("option", { name: "Deleted b.txt", selected: true })).toBeTruthy();
    expect(box.getAttribute("aria-activedescendant")).toBe(marked().id);
    fireEvent.keyDown(box, { key: "ArrowDown" });
    expect(marked().textContent).toContain("b.txt");
    fireEvent.keyDown(box, { key: "ArrowUp" });
    expect(marked().textContent).toContain("a.txt");
    expect(screen.getAllByRole("option", { selected: true })).toHaveLength(1);
    expect(document.activeElement).toBe(box);

    fireEvent.keyDown(box, { key: "Enter" });

    await screen.findByText("editor a.txt: new");
    expect(git.TaskDiffFile).toHaveBeenCalledWith("/r", "T1", { status: "M", path: "a.txt" }, "mb", "hd");
    expect(document.activeElement).toBe(box);
  });

  it("marks the first file when the list gets focus with nothing marked", async () => {
    git.TaskDiff.mockResolvedValue(list([{ status: "M", path: "a.txt" }, { status: "M", path: "b.txt" }]));

    render(<TaskDiffTab root="/r" task="T1" />);
    await screen.findByText("a.txt");
    fireEvent.focus(listbox());

    expect(marked().textContent).toContain("a.txt");
    expect(listbox().getAttribute("aria-activedescendant")).toBe(marked().id);
  });

  it("marks a clicked file and keeps the keyboard on the list, so the arrows go on from it", async () => {
    git.TaskDiff.mockResolvedValue(list([{ status: "M", path: "a.txt" }, { status: "M", path: "b.txt" }, { status: "M", path: "c.txt" }]));
    git.TaskDiffFile.mockResolvedValue({ Base: side("old"), Head: side("new") });

    render(<TaskDiffTab root="/r" task="T1" />);
    fireEvent.click(await screen.findByText("b.txt"));
    await screen.findByText("editor b.txt: new");

    expect(document.activeElement).toBe(listbox());
    expect(marked().textContent).toContain("b.txt");
    fireEvent.keyDown(listbox(), { key: "ArrowDown" });
    expect(marked().textContent).toContain("c.txt");
  });

  it("scrolls the marked option into view as the arrows move it", async () => {
    git.TaskDiff.mockResolvedValue(list([{ status: "M", path: "a.txt" }, { status: "M", path: "b.txt" }]));
    const scrolled: Element[] = [];
    Element.prototype.scrollIntoView = function (this: Element) {
      scrolled.push(this);
    };
    try {
      render(<TaskDiffTab root="/r" task="T1" />);
      await screen.findByText("a.txt");
      fireEvent.keyDown(listbox(), { key: "ArrowDown" });
      fireEvent.keyDown(listbox(), { key: "ArrowDown" });

      const last = scrolled[scrolled.length - 1];
      expect(last).toBe(marked());
      expect(last?.textContent).toContain("b.txt");
    } finally {
      delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView;
    }
  });

  it("opens the chosen file in the editor from the live worktree's root, and offers it for no other source", async () => {
    const onOpenFile = vi.fn();
    git.TaskDiff.mockResolvedValue({ ...list([{ status: "M", path: "src/a.txt" }]), source: { kind: "worktree", root: "/wt" } });
    git.TaskDiffFile.mockResolvedValue({ Base: side("old"), Head: side("new") });

    render(<TaskDiffTab root="/r" task="T1" onOpenFile={onOpenFile} />);
    fireEvent.click(await screen.findByText("src/a.txt"));
    fireEvent.click(await screen.findByText("Open in editor"));

    expect(onOpenFile).toHaveBeenCalledWith("/wt", "src/a.txt");
  });

  it("shows the live header with the base ref and the 7-character merge-base, each its own wrapping item", async () => {
    git.TaskDiff.mockResolvedValue({ ...list([{ status: "M", path: "a.txt" }]), source: { kind: "worktree", root: "/wt" }, baseRef: "origin/main", mergeBase: "abcdef1234567" });

    render(<TaskDiffTab root="/r" task="T1" />);
    await screen.findByText("a.txt");

    const header = screen.getByTestId("taskdiff-header");
    // Source, base ref and merge-base are separate items in a wrapping row, so
    // a narrow pane or a long base ref moves the merge-base to a new line
    // instead of clipping it; the full sha is there to read on the short one.
    expect(header.className).toContain("flex-wrap");
    expect(screen.getByText("Live worktree").parentElement).toBe(header);
    expect(screen.getByText("against origin/main").parentElement).toBe(header);
    const sha = screen.getByText("merge-base abcdef1");
    expect(sha.parentElement).toBe(header);
    expect(sha.getAttribute("title")).toBe("abcdef1234567");
    expect(header.textContent).not.toContain("abcdef12");
    for (const el of [header, ...header.querySelectorAll("*")]) expect(el.className).not.toMatch(/\b(truncate|whitespace-nowrap|overflow-hidden)\b/);
  });

  it("says the worktree is gone for a committed branch", async () => {
    git.TaskDiff.mockResolvedValue({ ...list([{ status: "M", path: "a.txt" }]), source: { kind: "branch", worktreeGone: true } });

    render(<TaskDiffTab root="/r" task="T1" />);
    await screen.findByText("a.txt");

    expect(screen.getByTestId("taskdiff-header").textContent).toContain("because the worktree is gone");
  });

  it("says a merged task is merged into the base, never a branch", async () => {
    const commit = "0123456789abcdef0123456789abcdef01234567";
    git.TaskDiff.mockResolvedValue({ ...list([{ status: "M", path: "a.txt" }]), baseRef: "main", source: { kind: "branch", ref: "", worktreeGone: true, commit } });

    render(<TaskDiffTab root="/r" task="T1" />);
    await screen.findByText("a.txt");

    const header = screen.getByTestId("taskdiff-header");
    expect(header.textContent).toBe("Merged into main, commit 0123456");
    expect(header.firstElementChild!.getAttribute("title")).toBe(commit);
  });

  it("says the worktree is gone for a branch read from origin", async () => {
    git.TaskDiff.mockResolvedValue({ ...list([{ status: "M", path: "a.txt" }]), source: { kind: "remote", ref: "origin/orch/T1", worktreeGone: true } });

    render(<TaskDiffTab root="/r" task="T1" />);
    await screen.findByText("a.txt");

    expect(screen.getByTestId("taskdiff-header").textContent).toContain("Committed branch on origin, because the worktree is gone");
  });

  it("shows the notice when the list is truncated", async () => {
    git.TaskDiff.mockResolvedValue({ ...list([{ status: "M", path: "a.txt" }]), truncated: true });

    render(<TaskDiffTab root="/r" task="T1" />);

    await screen.findByText("The list is cut short: more files changed than are shown");
  });

  it("does not offer Open in editor for a committed branch", async () => {
    git.TaskDiff.mockResolvedValue({ ...list([{ status: "M", path: "a.txt" }]), source: { kind: "branch", worktreeGone: true } });
    git.TaskDiffFile.mockResolvedValue({ Base: side("old"), Head: side("new") });

    render(<TaskDiffTab root="/r" task="T1" onOpenFile={vi.fn()} />);
    fireEvent.click(await screen.findByText("a.txt"));

    await screen.findByText("editor a.txt: new");
    expect(screen.queryByText("Open in editor")).toBeNull();
  });

  it("does not offer Open in editor for a deleted file of a live worktree", async () => {
    git.TaskDiff.mockResolvedValue({ ...list([{ status: "D", path: "gone.txt" }]), source: { kind: "worktree", root: "/wt" } });
    git.TaskDiffFile.mockResolvedValue({ Base: side("old"), Head: side("", { missing: true }) });

    render(<TaskDiffTab root="/r" task="T1" onOpenFile={vi.fn()} />);
    fireEvent.click(await screen.findByText("gone.txt"));

    await screen.findByText("editor gone.txt:");
    expect(screen.queryByText("Open in editor")).toBeNull();
  });

  it("shows the too-large and truncated notices in the current language", async () => {
    setLanguage("es");
    git.TaskDiff.mockResolvedValue({ ...list([{ status: "M", path: "big.txt" }]), truncated: true });
    git.TaskDiffFile.mockResolvedValue({ Base: side("", { tooLarge: true }), Head: side("") });

    render(<TaskDiffTab root="/r" task="T1" />);
    await screen.findByText("La lista está recortada: cambiaron más archivos de los que se muestran");
    fireEvent.click(screen.getByText("big.txt"));

    await screen.findByText("Este archivo es demasiado grande para compararlo aquí");
  });
});
