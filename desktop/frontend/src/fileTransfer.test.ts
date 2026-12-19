import { afterEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ Transfer: vi.fn() }));
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));

import { moves, normalize, refusal, transfer } from "./fileTransfer";

afterEach(() => vi.clearAllMocks());

describe("normalize", () => {
  it("drops descendants of a selected folder and duplicates, keeping order", () => {
    expect(normalize(["a", "a/b", "c", "c"])).toEqual(["a", "c"]);
  });

  it("does not take a sibling with the same prefix for a descendant", () => {
    expect(normalize(["docs", "docs-old/x"])).toEqual(["docs", "docs-old/x"]);
  });
});

describe("refusal", () => {
  it("refuses a folder into itself or below itself", () => {
    expect(refusal(["docs"], "docs/sub")).toBe("into_itself");
    expect(refusal(["docs"], "docs")).toBe("into_itself");
  });

  it("calls a drop into the folder the item is already in a no-op", () => {
    expect(refusal(["docs/a.txt"], "docs")).toBe("same_folder");
    expect(refusal(["a.txt"], "")).toBe("same_folder");
  });

  it("refuses the project root itself", () => {
    expect(refusal([""], "x")).toBe("root");
  });

  it("lets a real move through", () => {
    expect(refusal(["notes.md"], "docs")).toBeNull();
    expect(refusal(["docs/a.txt", "b.txt"], "docs")).toBeNull(); // one of them does move
  });
});

describe("moves", () => {
  it("lists the moved items only", () => {
    expect(
      moves({
        items: [
          { from: "a", to: "d/a", status: "moved" },
          { from: "b", to: "d/b", status: "copied" },
          { from: "c", status: "skipped" },
        ],
      }),
    ).toEqual([{ from: "a", to: "d/a" }]);
    expect(moves({})).toEqual([]);
  });
});

describe("transfer", () => {
  const req = { items: ["a.txt"], dir: "docs", copy: false };
  const lost = Object.assign(new Error("the connection to the server is closed"), { cause: { code: "remote.offline", params: {} } });

  it("returns the result of a call with no conflict, without asking", async () => {
    const result = { items: [{ from: "a.txt", to: "docs/a.txt", status: "moved" }] };
    api.Transfer.mockResolvedValueOnce(result);
    const ask = vi.fn();

    expect(await transfer("/p", req, ask, false)).toEqual({ result });
    expect(ask).not.toHaveBeenCalled();
    expect(api.Transfer).toHaveBeenCalledWith("/p", req);
  });

  it("asks when the result has conflicts and calls again with the answers", async () => {
    const conflict = { item: "a.txt", existing: "docs/a.txt", itemDir: false, existingDir: false };
    const done = { items: [{ from: "a.txt", to: "docs/a (copy).txt", status: "moved" }] };
    api.Transfer.mockResolvedValueOnce({ conflicts: [conflict] }).mockResolvedValueOnce(done);
    const ask = vi.fn().mockResolvedValue({ "a.txt": "keep_both" });

    expect(await transfer("/p", req, ask, true)).toEqual({ result: done });
    expect(ask).toHaveBeenCalledWith([conflict], true);
    expect(api.Transfer).toHaveBeenCalledTimes(2);
    expect(api.Transfer).toHaveBeenLastCalledWith("/p", { ...req, resolve: { "a.txt": "keep_both" } });
  });

  it("returns the request as pending when the server connection is lost", async () => {
    api.Transfer.mockRejectedValueOnce(lost);

    expect(await transfer("s1::/p", req, vi.fn(), true)).toEqual({ pending: req });
  });

  it("keeps the answers in the pending request when the second call is the one that is lost", async () => {
    const conflict = { item: "a.txt", existing: "docs/a.txt", itemDir: false, existingDir: false };
    api.Transfer.mockResolvedValueOnce({ conflicts: [conflict] }).mockRejectedValueOnce(lost);
    const ask = vi.fn().mockResolvedValue({ "a.txt": "skip" });

    expect(await transfer("s1::/p", req, ask, true)).toEqual({ pending: { ...req, resolve: { "a.txt": "skip" } } });
  });

  it("rethrows any other failure", async () => {
    const boom = Object.assign(new Error("not a folder"), { cause: { code: "files.not_a_folder", params: { path: "x" } } });
    api.Transfer.mockRejectedValueOnce(boom);

    await expect(transfer("/p", req, vi.fn(), false)).rejects.toBe(boom);
  });
});
