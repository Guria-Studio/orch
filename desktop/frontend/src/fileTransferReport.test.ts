import { beforeEach, describe, expect, it, vi } from "vitest";

const toasts = vi.hoisted(() => ({ toast: vi.fn() }));
vi.mock("./toasts", () => ({ toast: toasts.toast }));

import { t } from "./i18n";
import type { Entry } from "./models";
import type { TransferResult } from "./fileTransfer";
import { reconcile, reportTransfer, summary } from "./fileTransferReport";

const text = (s: ReturnType<typeof summary>) => t(s.key, s.params);
const entries = (...names: string[]) => names.map((name) => ({ name }) as Entry);

beforeEach(() => toasts.toast.mockReset());

describe("summary", () => {
  it("says a three-item move in one line", () => {
    const r: TransferResult = {
      items: ["a", "b", "c"].map((n) => ({ from: `${n}.txt`, to: `pkg/${n}.txt`, status: "moved" })),
    };
    const s = summary(r, false);
    expect(s.level).toBe("success");
    expect(text(s)).toBe("Moved 3 items to pkg");
  });

  it("names the item and the folder for one, and says copied for a copy", () => {
    expect(text(summary({ items: [{ from: "notes.md", to: "docs/notes.md", status: "moved" }] }, false))).toBe("Moved notes.md to docs");
    expect(text(summary({ items: [{ from: "a", to: "backup/a", status: "copied" }, { from: "b", to: "backup/b", status: "copied" }, { from: "c", to: "backup/c", status: "copied" }] }, true))).toBe("Copied 3 items to backup");
  });

  it("calls the root the project folder", () => {
    expect(text(summary({ items: [{ from: "docs/a.md", to: "a.md", status: "moved" }] }, false))).toBe("Moved a.md to the project folder");
  });

  it("is a warning naming a failed item and its reason", () => {
    const r: TransferResult = {
      items: [
        { from: "a.txt", to: "d/a.txt", status: "moved" },
        { from: "b.txt", to: "d/b.txt", status: "moved" },
        { from: "c.txt", status: "failed", error: "permission denied" },
      ],
    };
    const s = summary(r, false);
    expect(s.level).toBe("warning");
    expect(text(s)).toBe("2 of 3 done, 1 failed: permission denied (c.txt)");
  });

  it("uses the translated text of a coded reason", () => {
    const r: TransferResult = { items: [{ from: "x/gone.txt", status: "failed", code: "files.vanished", params: { path: "x/gone.txt" }, error: "x/gone.txt disappeared" }] };
    expect(text(summary(r, false))).toContain("“x/gone.txt” disappeared before it could be moved. (gone.txt)");
  });

  it("mentions a replaced item and the skipped symlinks", () => {
    const r: TransferResult = {
      items: [{ from: "a", to: "d/a", status: "copied", replaced: true, skipped: ["a/l1", "a/l2"] }],
    };
    const s = summary(r, true);
    expect(s.notes.map((n) => t(n.key, n.params))).toEqual(["1 replaced, the old one is in the Trash", "2 symbolic links were not copied"]);
  });

  it("says there was nothing to do when everything was skipped", () => {
    expect(text(summary({ items: [{ from: "a", status: "skipped" }] }, false))).toBe("Nothing to do");
  });
});

describe("reconcile", () => {
  const req = { items: ["a.txt", "src/b.txt", "src/c.txt"], dir: "dst", copy: false };

  it("says new for an item gone from its source and in the destination, old for one still there", () => {
    const where = reconcile(req, { "": ["dst", "src"], src: ["b.txt"], dst: ["a.txt", "c.txt"] });
    expect(where).toEqual([
      { at: "new", item: "a.txt" },
      { at: "old", item: "src/b.txt" },
      { at: "new", item: "src/c.txt" },
    ]);
  });

  it("recognises the copy variant of a kept-both name, and says unknown when it is nowhere", () => {
    const where = reconcile({ items: ["a.txt", "z.txt"], dir: "dst", copy: false }, { "": [], dst: ["a copy.txt"] });
    expect(where).toEqual([
      { at: "new", item: "a.txt" },
      { at: "unknown", item: "z.txt" },
    ]);
  });

  it("does not take an unrelated name for the item", () => {
    expect(reconcile({ items: ["a.txt"], dir: "dst", copy: false }, { "": [], dst: ["a.txt.bak", "abc.txt"] })).toEqual([{ at: "unknown", item: "a.txt" }]);
  });
});

describe("reportTransfer", () => {
  it("toasts the summary of a result and returns no resume", () => {
    const deps = { list: vi.fn(), refresh: vi.fn() };
    const out = reportTransfer("r", { result: { items: [{ from: "n.md", to: "docs/n.md", status: "moved" }] } }, false, deps);
    expect(out).toBeUndefined();
    expect(toasts.toast).toHaveBeenCalledWith("success", "Moved n.md to docs");
  });

  it("toasts the lost-connection warning at once and returns a resume", () => {
    const deps = { list: vi.fn(), refresh: vi.fn(), server: "build-box" };
    const resume = reportTransfer("r", { pending: { items: ["a.txt"], dir: "docs", copy: false } }, false, deps);
    expect(toasts.toast).toHaveBeenCalledWith("warning", "Connection lost during the move; the tree will show where each item is when build-box is back");
    expect(typeof resume).toBe("function");
    expect(deps.list).not.toHaveBeenCalled();
  });

  it("on resume lists each folder once, toasts the report and refreshes once", async () => {
    const lists: Record<string, Entry[]> = { "": entries("docs", "src"), src: entries("b.txt"), docs: entries("a.txt") };
    const deps = { list: vi.fn((_root: string, rel: string) => Promise.resolve(lists[rel])), refresh: vi.fn() };
    const resume = reportTransfer("r", { pending: { items: ["a.txt", "src/b.txt"], dir: "docs", copy: false } }, false, deps);
    toasts.toast.mockClear();
    await resume!();
    expect(deps.list.mock.calls.map((c) => c[1]).sort()).toEqual(["", "docs", "src"]);
    expect(toasts.toast).toHaveBeenCalledTimes(1);
    expect(toasts.toast).toHaveBeenCalledWith("warning", "Reconnected: “a.txt” was moved\nReconnected: “b.txt” was not moved");
    expect(deps.refresh).toHaveBeenCalledTimes(1);
  });

  it("still refreshes when a folder cannot be listed", async () => {
    const deps = { list: vi.fn(() => Promise.reject(new Error("offline"))), refresh: vi.fn() };
    const resume = reportTransfer("r", { pending: { items: ["a.txt"], dir: "docs", copy: false } }, false, deps);
    await resume!();
    expect(toasts.toast).toHaveBeenLastCalledWith("warning", "Reconnected: could not tell whether “a.txt” was moved");
    expect(deps.refresh).toHaveBeenCalledTimes(1);
  });
});
