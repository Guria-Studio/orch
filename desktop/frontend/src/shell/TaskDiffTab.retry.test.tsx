// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

// Its own file: the editor chunk must not have loaded yet, and a module that
// loaded once stays loaded for the rest of a file.
const git = vi.hoisted(() => ({ TaskDiff: vi.fn(), TaskDiffFile: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Git: git }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
// The diff editor's chunk fails to load the first time (a dropped request, a
// chunk renamed by a rebuild), then loads; vitest runs a factory that threw
// again on the next import.
const chunk = vi.hoisted(() => ({ failures: 1, loads: 0 }));
vi.mock("./TaskDiffEditor", () => {
  chunk.loads++;
  if (chunk.failures-- > 0) throw new Error("Failed to fetch dynamically imported module");
  return { default: ({ path, sides }: { path: string; sides: { Head: { text: string } } }) => <div>{`editor ${path}: ${sides.Head.text}`}</div> };
});

import { TaskDiffTab } from "./TaskDiffTab";

const side = (text: string) => ({ text, missing: false, binary: false, tooLarge: false });

afterEach(() => {
  cleanup();
});

describe("TaskDiffTab when the diff editor's chunk fails to load", () => {
  it("says so and loads it again on Retry", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    vi.spyOn(console, "error").mockImplementation(() => {});
    git.TaskDiff.mockResolvedValue({ source: { kind: "worktree" }, baseRef: "main", mergeBase: "mb", head: "", files: [{ status: "M", path: "a.txt" }], truncated: false });
    git.TaskDiffFile.mockResolvedValue({ Base: side("old"), Head: side("new") });

    render(<TaskDiffTab root="/r" task="T1" />);
    fireEvent.click(await screen.findByText("a.txt"));

    await screen.findByText("The comparison could not be loaded");
    fireEvent.click(screen.getByText("Retry"));

    await screen.findByText("editor a.txt: new");
    expect(chunk.loads).toBe(2);
  });
});
