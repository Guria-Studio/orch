// @vitest-environment jsdom
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { peekReveal, requestReveal, takeReveal } from "../reveal";
import { tabKey } from "../tabs";

// The instant-open preview is what a person sees while Monaco's chunk loads:
// a pending reveal must already have it on the line.
const read = vi.hoisted(() => vi.fn());
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: { Read: read }, Vault: { Status: () => Promise.resolve(null) } }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
// Monaco's chunk never arrives, so the preview stays on screen.
vi.mock("./FileEditor", () => new Promise(() => {}));

import { FileView } from "./Files";

const ROOT = "/r";
const lines = Array.from({ length: 400 }, (_, i) => `line ${i + 1}`);
const file = (path: string) => ({ path, text: lines.join("\n"), version: "v1", size: 10, binary: false, truncated: false });

beforeEach(() => {
  // jsdom has no layout: give every element a 600px viewport.
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(600);
  read.mockImplementation((_root: string, path: string) => Promise.resolve(file(path)));
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  read.mockReset();
  takeReveal(tabKey({ kind: "file", root: ROOT, path: "a.ts" }));
  takeReveal(tabKey({ kind: "file", root: ROOT, path: "notes.md" }));
});

const scroller = (container: HTMLElement) => container.querySelector<HTMLElement>(".overflow-auto")!;

describe("instant-open preview with a pending reveal", () => {
  it("scrolls to the requested line, highlights it, and leaves the reveal for the editor", async () => {
    const key = tabKey({ kind: "file", root: ROOT, path: "a.ts" });
    requestReveal(key, { line: 400, column: 1 });

    const { container } = render(<FileView root={ROOT} path="a.ts" onOpenFile={() => {}} />);

    await screen.findByText("line 400");
    // 8px padding + 399 lines of 20px + half a line, minus half of the 600px viewport.
    await waitFor(() => expect(scroller(container).scrollTop).toBe(8 + 399 * 20 + 10 - 300));
    const marked = container.querySelectorAll("[data-revealed]");
    expect(marked).toHaveLength(1);
    expect(marked[0].textContent).toContain("line 400");
    expect(peekReveal(key)).toEqual({ line: 400, column: 1 });
  });

  it("sends a line past the end of the file to the last line", async () => {
    const key = tabKey({ kind: "file", root: ROOT, path: "a.ts" });
    requestReveal(key, { line: 5000 });

    const { container } = render(<FileView root={ROOT} path="a.ts" onOpenFile={() => {}} />);

    await screen.findByText("line 400");
    await waitFor(() => expect(container.querySelector("[data-revealed]")?.textContent).toContain("line 400"));
  });

  it("does not scroll or highlight anything when no reveal is pending", async () => {
    const { container } = render(<FileView root={ROOT} path="a.ts" onOpenFile={() => {}} />);

    await screen.findByText("line 400");
    expect(scroller(container).scrollTop).toBe(0);
    expect(container.querySelector("[data-revealed]")).toBeNull();
  });

  it("opens markdown on its source, not the reader, when a reveal is pending", async () => {
    requestReveal(tabKey({ kind: "file", root: ROOT, path: "notes.md" }), { line: 3 });

    const { container } = render(<FileView root={ROOT} path="notes.md" onOpenFile={() => {}} />);

    await waitFor(() => expect(container.querySelector(".numbered")).not.toBeNull());
    expect(container.querySelector("[data-revealed]")?.textContent).toContain("line 3");
  });

  it("opens markdown on its reader when nothing is pending", async () => {
    render(<FileView root={ROOT} path="notes.md" onOpenFile={() => {}} />);

    // The reader renders the text as paragraphs, with no numbered code lines.
    await waitFor(() => expect(screen.getAllByRole("button").length).toBeGreaterThan(0));
    expect(document.querySelector(".numbered")).toBeNull();
  });
});
