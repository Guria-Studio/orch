// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Cmd } from "../composer";

// The composer's "/" and "@" menus, for the token at the caret.
const { Files } = vi.hoisted(() => ({ Files: { FindMentions: vi.fn(), Find: vi.fn(), List: vi.fn(), Image: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ ChatService: {}, Files }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} }, Create: { Events: {} }, Call: { ByName: vi.fn() } }));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn(), attach: vi.fn(), detach: vi.fn() }));

import { Composer } from "./Thread";

const commands: Cmd[] = [
  { name: "compact", description: "Compact" },
  { name: "web", description: "Search the web" },
];
const onSend = vi.fn(async () => {});

beforeEach(() => {
  vi.useFakeTimers();
  Element.prototype.scrollIntoView = () => {};
  localStorage.clear();
  onSend.mockClear();
  for (const f of Object.values(Files)) f.mockReset().mockResolvedValue([]);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

function view(over: Partial<Parameters<typeof Composer>[0]> = {}) {
  render(<Composer busy={false} onSend={onSend} root="/r" commands={commands} {...over} />);
  return screen.getByRole("textbox") as HTMLTextAreaElement;
}
const type = (box: HTMLTextAreaElement, value: string, caret = value.length) => fireEvent.change(box, { target: { value, selectionStart: caret, selectionEnd: caret } });
const key = (box: HTMLTextAreaElement, k: string) => fireEvent.keyDown(box, { key: k });
const search = () => act(() => vi.advanceTimersByTimeAsync(300));
const options = () => screen.queryAllByRole("option").map((o) => o.textContent);

describe("/ in the composer", () => {
  it("opens in the middle of a text and replaces only that token", () => {
    const box = view();
    type(box, "first /we then more", 9);
    expect(options()).toEqual(["/webSearch the web"]);
    key(box, "Enter");
    expect(box.value).toBe("first /web then more");
    expect(box.selectionStart).toBe(11);
    expect(screen.queryByRole("listbox")).toBeNull();
    expect(onSend).not.toHaveBeenCalled();
    expect(screen.getByRole("status").textContent).toContain("/web is not at the start");
  });

  it("says nothing of the kind for a command that starts the message", () => {
    const box = view();
    type(box, "/web cats");
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("leaves a typed path alone: no menu, and Enter sends it", () => {
    const box = view();
    for (const text of ["read /Users/me/file", "read /tmp"]) {
      type(box, text);
      expect(screen.queryByRole("listbox")).toBeNull();
      key(box, "Enter");
      expect(onSend).toHaveBeenLastCalledWith(text, undefined);
    }
  });

  it("stays closed after Escape until the token changes", () => {
    const box = view();
    type(box, "go /");
    key(box, "Escape");
    expect(screen.queryByRole("listbox")).toBeNull();
    type(box, "go /w");
    expect(options()).toHaveLength(1);
    key(box, "Escape");
    type(box, "go ");
    type(box, "go /w"); // typed again: a new token
    expect(options()).toHaveLength(1);
  });

  it("tells commands not received from an agent with none", () => {
    type(view({ commands: null }), "hi /");
    expect(screen.getByRole("listbox").textContent).toContain("has not sent its commands yet");
    cleanup();
    type(view({ commands: [] }), "/");
    expect(screen.getByRole("listbox").textContent).toContain("exposes no commands");
  });
});

describe("@ in the composer", () => {
  const hit = { path: "src/main.go", name: "main.go", dir: false };

  it("opens after a bracket in the middle of a text", async () => {
    Files.FindMentions.mockResolvedValue([hit]);
    const box = view();
    type(box, "see (@ma) now", 8);
    await search();
    key(box, "Enter");
    expect(box.value).toBe("see (@src/main.go ) now");
    expect(Files.FindMentions).toHaveBeenCalledWith("/r", "ma");
  });

  it("searches a server's folder with what the server offers, and says it is partial", async () => {
    Files.Find.mockResolvedValue([hit]);
    const box = view({ root: "remote://ab12cd34/srv/app" });
    type(box, "read @ma");
    await search();
    expect(Files.Find).toHaveBeenCalledWith("remote://ab12cd34/srv/app", "ma");
    expect(Files.FindMentions).not.toHaveBeenCalled();
    expect(options()).toEqual(["main.gosrc"]);
    expect(screen.getByRole("listbox").textContent).toContain("files by name, not folders");
    Files.List.mockResolvedValue([hit]);
    type(box, "read @src/ma");
    await search();
    expect(Files.List).toHaveBeenLastCalledWith("remote://ab12cd34/srv/app", "src");
    expect(options()).toEqual(["main.gosrc"]);
  });

  it("reads a server folder that is not there as no match", async () => {
    Files.List.mockRejectedValue(new Error("openat nope: no such file or directory"));
    type(view({ root: "remote://ab12cd34/srv/app" }), "@nope/");
    await search();
    expect(screen.getByRole("listbox").textContent).toContain("No file or folder matches");
  });

  it("does not report a search that did not run as no match", async () => {
    Files.FindMentions.mockRejectedValue(new Error("offline"));
    type(view(), "@ma");
    await search();
    expect(screen.getByRole("listbox").textContent).toContain("could not be searched");
    expect(screen.getByRole("listbox").textContent).not.toContain("No file or folder matches");
  });
});
