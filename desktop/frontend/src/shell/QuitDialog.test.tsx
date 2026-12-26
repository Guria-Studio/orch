// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Drafts: {}, Quit: {} }));

import { dropDraft, seedDraft } from "../editor";
import { setLanguage } from "../i18n";
import type { QuitAsk, UnsavedFile } from "../models";
import { createQuitStore } from "../quit";
import { tabKey } from "../tabs";
import { QuitDialog } from "./QuitDialog";

const seeded: string[] = [];
function file(path: string, kept = true, root = "/w/a"): UnsavedFile {
  const key = tabKey({ kind: "file", root, path });
  seeded.push(key);
  seedDraft(key, { root, path, text: "x", base: "v1" });
  return { root, path, kept };
}
const chat = { agent: "claude", folder: "/w/b" };

function open(q: Partial<QuitAsk> = {}) {
  const api = { Ack: vi.fn(async (_: number) => {}), Answer: vi.fn(async (_: number, __: boolean) => {}) };
  const store = createQuitStore({ api, flush: async () => {}, scheduler: { after: () => () => {} }, fail: () => {} });
  const view = render(<QuitDialog store={store} />);
  const ask = (next: Partial<QuitAsk>) => act(() => store.onQuitAsked({ round: 1, files: [], chats: [], ...next }));
  return { api, store, view, ask, show: () => ask(q) };
}

afterEach(() => {
  cleanup();
  setLanguage("en");
  seeded.splice(0).forEach(dropDraft);
});

describe("the quit question", () => {
  it("acks once it is on screen, and again for a new round", () => {
    const h = open({ chats: [chat] });
    expect(h.api.Ack).not.toHaveBeenCalled();
    h.show();
    expect(screen.getByRole("alertdialog", { name: "Quit orch?" })).toBeTruthy();
    expect(h.api.Ack.mock.calls).toEqual([[1]]);
    h.ask({ round: 2, chats: [chat] });
    expect(h.api.Ack.mock.calls).toEqual([[1], [2]]);
  });

  it("gives Cancel the focus, and Escape and a click outside answer no", () => {
    const h = open();
    h.show();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Cancel" }));
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(h.api.Answer.mock.calls).toEqual([[1, false]]);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    h.ask({ round: 2 });
    fireEvent.mouseDown(screen.getByRole("alertdialog").parentElement!);
    expect(h.api.Answer.mock.calls).toEqual([
      [1, false],
      [2, false],
    ]);
  });

  it("Quit answers yes", async () => {
    const h = open();
    h.show();
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Quit" })));
    expect(h.api.Answer.mock.calls).toEqual([[1, true]]);
  });

  it("shows five of seven files by name, with their folder, and how many more", () => {
    const files = [1, 2, 3, 4, 5, 6, 7].map((n) => file(`src/f${n}.go`));
    open({ files }).show();
    expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(["f1.go", "f2.go", "f3.go", "f4.go", "f5.go"]);
    expect(screen.getByText("f1.go").getAttribute("title")).toBe("/w/a/src");
    expect(screen.getByText("and 2 more")).toBeTruthy();
  });

  it("shows a file that was not kept under the warning, not among the kept ones", () => {
    open({ files: [file("kept.go"), file(".env", false)] }).show();
    const kept = screen.getByRole("group", { name: "Unsaved changes, kept for next time:" });
    const lost = screen.getByRole("group", { name: "These changes could not be kept. Save them first or they will be lost:" });
    expect(within(kept).getAllByRole("listitem").map((li) => li.textContent)).toEqual(["kept.go"]);
    expect(within(lost).getAllByRole("listitem").map((li) => li.textContent)).toEqual([".env"]);
  });

  it("leaves out a file the page has no draft for any more", () => {
    open({ files: [file("new.go"), { root: "/w/a", path: "old.go", kept: true }] }).show();
    expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(["new.go"]);
  });

  it("shows no file text with only a conversation at work", () => {
    open({ chats: [chat] }).show();
    const text = screen.getByRole("alertdialog").textContent!;
    expect(text).toContain("Working right now, quitting stops them:");
    expect(text).toContain("claude");
    expect(text).toContain("/w/b");
    expect(text).not.toContain("Unsaved");
    expect(text).not.toContain("could not be kept");
    expect(screen.getAllByRole("group")).toHaveLength(1);
  });

  it.each([
    ["es", "¿Salir de orch?", "Salir", "y 2 más"],
    ["pt", "Sair do orch?", "Sair", "e mais 2"],
  ] as const)("speaks %s", (lang, title, quit, more) => {
    setLanguage(lang);
    open({ files: [1, 2, 3, 4, 5, 6, 7].map((n) => file(`f${n}`)) }).show();
    expect(screen.getByRole("alertdialog", { name: title })).toBeTruthy();
    expect(screen.getByRole("button", { name: quit })).toBeTruthy();
    expect(screen.getByText(more)).toBeTruthy();
  });
});
