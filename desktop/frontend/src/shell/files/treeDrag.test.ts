import { afterEach, describe, expect, it, vi } from "vitest";
import type { MenuItem } from "../fileMenu";

// fileTransfer (for refusal) imports the Wails bindings; nothing here calls them.
vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: {} }));

import { HOVER_OPEN_MS, clipItems, dropDir, effectOf, feedback, hoverOpener, isCut, withCut } from "./treeDrag";

afterEach(() => vi.useRealTimers());

describe("the drop target", () => {
  it("a folder row is its own target, a file row's is its folder, the background's is the root", () => {
    expect(dropDir({ path: "docs", dir: true })).toBe("docs");
    expect(dropDir({ path: "docs/a.md", dir: false })).toBe("docs");
    expect(dropDir({ path: "a.md", dir: false })).toBe("");
    expect(dropDir(null)).toBe("");
  });
});

describe("the effect", () => {
  it("⌥ copies, anything else moves", () => {
    expect(effectOf(true)).toBe("copy");
    expect(effectOf(false)).toBe("move");
  });

  it("is read again on each call, so ⌥ mid-drag switches it", () => {
    const over = { path: "backup", dir: true };
    expect(feedback(["src"], over, false).dropEffect).toBe("move");
    expect(feedback(["src"], over, true).dropEffect).toBe("copy");
  });
});

describe("the refusal before the highlight", () => {
  it("docs over docs/sub is refused: no highlight, no drop effect", () => {
    const fb = feedback(["docs"], { path: "docs/sub", dir: true }, false);
    expect(fb.refused).toBe("into_itself");
    expect(fb.highlight).toBe(false);
    expect(fb.dropEffect).toBe("none");
  });

  it("a row over its own folder is refused too", () => {
    expect(feedback(["docs/a.md"], { path: "docs/b.md", dir: false }, false).refused).toBe("same_folder");
  });

  it("an allowed target is highlighted with the effect", () => {
    const fb = feedback(["a.go"], { path: "pkg", dir: true }, true);
    expect(fb).toEqual({ dir: "pkg", effect: "copy", refused: null, dropEffect: "copy", highlight: true });
  });
});

describe("hovering a closed folder", () => {
  it("opens it once the wait has passed, and not before", () => {
    vi.useFakeTimers();
    const open = vi.fn();
    const h = hoverOpener(open);
    h.over("docs");
    vi.advanceTimersByTime(HOVER_OPEN_MS - 1);
    expect(open).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(open).toHaveBeenCalledExactlyOnceWith("docs");
  });

  it("hovering the same folder again does not restart the wait, another folder does", () => {
    vi.useFakeTimers();
    const open = vi.fn();
    const h = hoverOpener(open, 100);
    h.over("a");
    vi.advanceTimersByTime(60);
    h.over("a");
    vi.advanceTimersByTime(40);
    expect(open).toHaveBeenCalledExactlyOnceWith("a");
    h.over("b");
    vi.advanceTimersByTime(60);
    h.over("c");
    vi.advanceTimersByTime(60);
    expect(open).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(40);
    expect(open).toHaveBeenLastCalledWith("c");
  });

  it("leaving the folder cancels it", () => {
    vi.useFakeTimers();
    const open = vi.fn();
    const h = hoverOpener(open, 100);
    h.over("a");
    h.over(null);
    vi.advanceTimersByTime(500);
    expect(open).not.toHaveBeenCalled();
  });
});

describe("the clipboard", () => {
  it("Cut and Copy take the whole selection when the row is in it, else the row alone", () => {
    expect(clipItems(new Set(["a.go", "src/b.go"]), "a.go")).toEqual(["a.go", "src/b.go"]);
    expect(clipItems(new Set(["src", "src/b.go"]), "src")).toEqual(["src"]); // what is inside a selected folder goes with it
    expect(clipItems(new Set(["a.go"]), "pkg")).toEqual(["pkg"]);
    expect(clipItems(new Set(), "pkg")).toEqual(["pkg"]);
  });

  it("a row is cut when it, or a folder above it, was cut in this root", () => {
    const clip = { root: "/r", items: ["src"], cut: true };
    expect(isCut(clip, "/r", "src")).toBe(true);
    expect(isCut(clip, "/r", "src/main.go")).toBe(true);
    expect(isCut(clip, "/r", "srcs")).toBe(false);
    expect(isCut(clip, "/other", "src")).toBe(false);
    expect(isCut({ ...clip, cut: false }, "/r", "src")).toBe(false);
    expect(isCut(null, "/r", "src")).toBe(false);
  });

  it("the menu gains Cut right after Copy", () => {
    const menu: MenuItem[] = [
      { kind: "item", id: "new-file", label: "New file" },
      { kind: "sep" },
      { kind: "item", id: "copy", label: "Copy" },
      { kind: "item", id: "paste", label: "Paste" },
    ];
    expect(withCut(menu, "Cut").map((m) => (m.kind === "item" ? m.id : "---"))).toEqual(["new-file", "---", "copy", "cut", "paste"]);
    expect(withCut(menu.slice(0, 2), "Cut")).toHaveLength(2); // no Copy (the background): no Cut
  });
});
