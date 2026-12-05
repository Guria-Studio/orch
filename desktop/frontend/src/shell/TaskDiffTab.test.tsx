// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const git = vi.hoisted(() => ({ TaskDiff: vi.fn(), TaskDiffFile: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Git: git }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
// Monaco never loads in jsdom: the editor is a stand-in that shows what it was given.
vi.mock("./TaskDiffEditor", () => ({
  default: ({ path, sides }: { path: string; sides: { Head: { text: string } } }) => <div>{`editor ${path}: ${sides.Head.text}`}</div>,
}));

import { TaskDiffTab } from "./TaskDiffTab";

const side = (text: string, extra: object = {}) => ({ text, binary: false, tooLarge: false, ...extra });
// A *Coded error as Wails throws it: the Go side's English text, the code and params as its cause.
const coded = (code: string, params: Record<string, string>) => Object.assign(new Error("the Go side's own text"), { cause: { code, params } });
const list = (files: object[]) => ({ source: { kind: "branch" }, baseRef: "main", mergeBase: "mb", head: "hd", files, truncated: false });

afterEach(() => {
  cleanup();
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

  it("shows the coded reason when the list cannot be built", async () => {
    git.TaskDiff.mockResolvedValue({ ...list([]), errorCode: "git.task_no_source", error: "x", params: { task: "T1" } });

    render(<TaskDiffTab root="/r" task="T1" />);

    await screen.findByText("task T1 has no worktree or branch to compare");
  });

  it("shows a coded rejection of the list in the current language", async () => {
    git.TaskDiff.mockRejectedValue(coded("git.no_base", { base: "main" }));

    render(<TaskDiffTab root="/r" task="T1" />);

    await screen.findByText("the base branch main was not found, on origin or locally");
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
});
