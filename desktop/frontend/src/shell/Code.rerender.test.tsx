// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

// A chat renders its messages again on every streamed event. What the person
// has there (a selection, a "Copied", the Run question) must outlive that.
vi.mock("@wailsio/runtime", () => ({ Clipboard: { SetText: vi.fn(() => Promise.resolve()) }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../highlight", () => ({ highlight: () => new Promise(() => {}), MAX_HIGHLIGHT: 1e6, resolveLink: () => ({ kind: "none" }) }));

import { ChatCodeBlock } from "./CodeActions";
import { Markdown } from "./Code";

afterEach(cleanup);

const text = "an `inline` word\n\n```sh\nnpm test\nnpm run x\n```\n";
// New callbacks each time, as Thread gives.
const message = () => <Markdown text={text} onOpenFile={() => {}} codeBlock={(code, lang) => <ChatCodeBlock code={code} lang={lang} onTerminal={() => {}} />} />;

it("keeps the selection, Copied and the Run question through a render", async () => {
  const { container, rerender } = render(message());
  const pre = container.querySelector("pre")!;
  const inline = container.querySelector("p code")!;
  await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Copy" })));
  fireEvent.click(screen.getByRole("button", { name: "Run in terminal" }));
  const range = document.createRange();
  range.selectNodeContents(pre);
  getSelection()!.removeAllRanges();
  getSelection()!.addRange(range);
  rerender(message());
  expect(pre.isConnected).toBe(true);
  expect(inline.isConnected).toBe(true);
  expect(String(getSelection())).toBe("npm test\nnpm run x\n");
  expect(screen.queryByRole("button", { name: "Copied" })).not.toBeNull();
  expect(screen.queryByRole("alertdialog")).not.toBeNull();
});

it("says when a copy did not happen", async () => {
  const { Clipboard } = await import("@wailsio/runtime");
  const { toasts } = await import("../toasts");
  vi.mocked(Clipboard.SetText).mockRejectedValue(new Error("no"));
  const pushed = vi.spyOn(toasts, "push");
  render(message());
  await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Copy" })));
  expect(pushed).toHaveBeenCalledWith({ kind: "error", text: "Could not copy to the clipboard." });
  expect(screen.queryByRole("button", { name: "Copied" })).toBeNull();
});
