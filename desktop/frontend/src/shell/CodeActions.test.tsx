// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// A chat code block's buttons: Copy on every block; Send to terminal and Run on
// a shell's, Run asking first for several lines or control characters.
const h = vi.hoisted(() => ({ setText: vi.fn() }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: { SetText: h.setText }, Browser: { OpenURL: vi.fn() } }));
vi.mock("../highlight", () => ({ highlight: () => new Promise(() => {}), MAX_HIGHLIGHT: 1e6, resolveLink: () => ({ kind: "none" }) }));

import { ChatCodeBlock } from "./CodeActions";
import { Markdown } from "./Code";

beforeEach(() => {
  h.setText.mockReset();
  h.setText.mockResolvedValue(undefined);
});
afterEach(cleanup);

const block = (code: string, lang: string | null, onTerminal = vi.fn()) => {
  render(<ChatCodeBlock code={code} lang={lang} onTerminal={onTerminal} />);
  return onTerminal;
};
const button = (name: string) => screen.queryByRole("button", { name });

describe("ChatCodeBlock", () => {
  it("offers Copy, Send to terminal and Run on a shell block", () => {
    block("ls", "bash");
    expect(button("Copy")).not.toBeNull();
    expect(button("Send to terminal")).not.toBeNull();
    expect(button("Run in terminal")).not.toBeNull();
  });

  it("offers them on a block with no language too", () => {
    block("ls", null);
    expect(button("Run in terminal")).not.toBeNull();
  });

  it("offers only Copy on any other language", () => {
    block("const a = 1", "ts");
    expect(button("Copy")).not.toBeNull();
    expect(button("Send to terminal")).toBeNull();
    expect(button("Run in terminal")).toBeNull();
  });

  it("Copy puts the block on the clipboard and says Copied", async () => {
    block("$ ls\nout", "console");
    await act(async () => fireEvent.click(button("Copy")!));
    expect(h.setText).toHaveBeenCalledWith("$ ls\nout");
    expect(button("Copied")).not.toBeNull();
  });

  it("Send passes the command, not to be run", () => {
    const on = block("ls -la", "sh");
    fireEvent.click(button("Send to terminal")!);
    expect(on).toHaveBeenCalledWith("ls -la", false);
  });

  it("Send and Run take a console block's commands, without the prompt", () => {
    const on = block("$ npm i\nadded 1\n$ npm test", "console");
    fireEvent.click(button("Send to terminal")!);
    expect(on).toHaveBeenCalledWith("npm i\nnpm test", false);
  });

  it("Run of one command runs it at once", () => {
    const on = block("make test", "bash");
    fireEvent.click(button("Run in terminal")!);
    expect(on).toHaveBeenCalledWith("make test", true);
  });

  it("Run of several lines asks first, showing the whole command, and sends nothing until confirmed", () => {
    const on = block("cd build\nrm -rf *", "bash");
    fireEvent.click(button("Run in terminal")!);
    expect(on).not.toHaveBeenCalled();
    const dialog = screen.getByRole("alertdialog");
    expect(dialog.textContent).toContain("cd build\nrm -rf *");
    fireEvent.click(screen.getByRole("button", { name: "Run" }));
    expect(on).toHaveBeenCalledWith("cd build\nrm -rf *", true);
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("Run with control characters asks first and says they are removed", () => {
    const on = block("echo \x1b[2Jhi", "bash");
    fireEvent.click(button("Run in terminal")!);
    expect(on).not.toHaveBeenCalled();
    const dialog = screen.getByRole("alertdialog");
    expect(dialog.textContent).toContain("echo [2Jhi");
    expect(dialog.textContent).toContain("Control characters");
  });

  it("Cancel closes the question without sending", () => {
    const on = block("a\nb", "bash");
    fireEvent.click(button("Run in terminal")!);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(on).not.toHaveBeenCalled();
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });
});

describe("Markdown", () => {
  it("draws code blocks with no buttons unless asked (the Files viewer, task pages)", () => {
    render(<Markdown text={"```bash\nls\n```"} />);
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("draws a chat's code blocks with their buttons", () => {
    render(<Markdown text={"```bash\nls\n```"} codeBlock={(code, lang) => <ChatCodeBlock code={code} lang={lang} onTerminal={() => {}} />} />);
    expect(button("Run in terminal")).not.toBeNull();
  });
});
