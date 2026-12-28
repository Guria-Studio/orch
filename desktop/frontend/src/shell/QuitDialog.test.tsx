// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Drafts: {}, Quit: {} }));

import { dropDraft, seedDraft } from "../editor";
import { setLanguage } from "../i18n";
import type { QuitAsk, UnsavedFile } from "../models";
import { createQuitStore } from "../quit";
import { tabKey } from "../tabs";
import { showConflictDialog } from "./files/ConflictDialogView";
import { QuitDialog } from "./QuitDialog";
import { Toaster } from "./Toaster";

const seeded: string[] = [];
function file(path: string, kept = true, root = "/w/a"): UnsavedFile {
  const key = tabKey({ kind: "file", root, path });
  seeded.push(key);
  seedDraft(key, { root, path, text: "x", base: "v1" });
  return { root, path, kept };
}
const chat = { agent: "claude", folder: "/w/b" };

function open(q: Partial<QuitAsk> = {}) {
  const api = { Ack: vi.fn(async (_: number) => {}), Answer: vi.fn(async (_: number, __: boolean, ___: boolean) => {}) };
  const outcomes: Record<string, boolean> = {};
  const heard = new Set<() => void>();
  const drafts = {
    flush: async () => {},
    kept: (_: string, path: string) => outcomes[path],
    subscribe: (fn: () => void) => (heard.add(fn), () => void heard.delete(fn)),
  };
  const outcome = (path: string, ok: boolean) =>
    act(() => {
      outcomes[path] = ok;
      heard.forEach((fn) => fn());
    });
  const store = createQuitStore({ api, drafts, scheduler: { after: () => () => {} }, fail: () => {} });
  const view = render(<QuitDialog store={store} />);
  const ask = (next: Partial<QuitAsk>) => act(() => store.onQuitAsked({ round: 1, files: [], chats: [], ...next }));
  return { api, store, view, ask, outcome, show: () => ask(q) };
}

afterEach(() => {
  cleanup();
  setLanguage("en");
  seeded.splice(0).forEach(dropDraft);
});

describe("the quit question", () => {
  it("names a conversation's server folder by its server and path", () => {
    open({ chats: [{ agent: "claude", folder: "remote://s1/home/demo/api" }] }).show();
    expect(screen.getByRole("alertdialog").textContent).toContain("s1: /home/demo/api");
    expect(screen.getByRole("alertdialog").textContent).not.toContain("remote://");
  });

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
    expect(h.api.Answer.mock.calls).toEqual([[1, false, false]]);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    h.ask({ round: 2 });
    fireEvent.mouseDown(screen.getByRole("alertdialog").parentElement!);
    expect(h.api.Answer.mock.calls).toEqual([
      [1, false, false],
      [2, false, false],
    ]);
  });

  it("Quit answers yes", async () => {
    const h = open();
    h.show();
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Quit" })));
    expect(h.api.Answer.mock.calls).toEqual([[1, true, false]]);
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
    expect(text).toContain("Working right now. Quitting stops the reply; you can continue the conversation next time:");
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

describe("the quit question over the window", () => {
  const z = (el: Element) => Number(/(?:^| )z-\[?(\d+)/.exec(el.className)?.[1]);

  it("is above the dialogs, the file conflict one too, and under the toasts", async () => {
    render(<Toaster />);
    const h = open();
    await act(async () => void showConflictDialog([{ item: "a", existing: "a", itemDir: false, existingDir: false } as never], false));
    h.show();
    const overlay = screen.getByRole("alertdialog", { name: "Quit orch?" }).parentElement!;
    const conflict = document.body.lastElementChild!.firstElementChild!;
    const toasts = screen.getByRole("region", { name: "Notifications" });
    expect(z(conflict)).toBe(50);
    expect(z(overlay)).toBeGreaterThan(z(conflict));
    expect(z(overlay)).toBeLessThan(z(toasts));
    document.body.innerHTML = "";
  });

  it("describes itself with what it lists, what is lost included", () => {
    open({ files: [file(".env", false)] }).show();
    const id = screen.getByRole("alertdialog").getAttribute("aria-describedby")!;
    expect(document.getElementById(id)!.textContent).toContain("will be lost");
  });

  it("keeps Tab inside, and gives the focus back after Cancel", () => {
    const before = document.body.appendChild(document.createElement("button"));
    before.focus();
    open().show();
    const cancel = screen.getByRole("button", { name: "Cancel" });
    const quit = screen.getByRole("button", { name: "Quit" });
    fireEvent.keyDown(cancel, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(quit);
    fireEvent.keyDown(quit, { key: "Tab" });
    expect(document.activeElement).toBe(cancel);
    fireEvent.click(cancel);
    expect(document.activeElement).toBe(before);
    before.remove();
  });

  it("moves a file under the warning when its copy fails while it shows, and back", () => {
    const h = open({ files: [file("a.go")] });
    h.show();
    const lost = () => screen.queryByRole("group", { name: /could not be kept/ });
    expect(lost()).toBeNull();
    h.outcome("a.go", false);
    expect(within(lost()!).getByText("a.go")).toBeTruthy();
    h.outcome("a.go", true);
    expect(lost()).toBeNull();
  });
});

describe("the quit question with an update to install", () => {
  const update = { version: "v0.32.0", servers: [{ name: "buildbox", sessions: 2 }] };
  const click = (name: string) => act(async () => void fireEvent.click(screen.getByRole("button", { name })));

  it("names the update and the sessions it would end, even with nothing else pending", () => {
    open({ update }).show();
    const group = screen.getByRole("group", { name: "orch v0.32.0 is ready to install" });
    expect(group.textContent).toContain("Quitting installs it. Open orch again to use it.");
    expect(within(group).getByText("buildbox: 2 sessions")).toBeTruthy();
    expect(group.textContent).toMatch(/keep running until you next connect.*ends them.*asks you first/);
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Cancel" }));
  });

  it("offers to quit and install, to quit without installing, or to cancel", async () => {
    for (const [name, answer] of [
      ["Quit and install", [1, true, false]],
      ["Quit without installing", [1, true, true]],
      ["Cancel", [1, false, false]],
    ] as const) {
      const h = open({ update });
      h.show();
      expect(screen.queryByRole("button", { name: "Quit" })).toBeNull();
      await click(name);
      expect(h.api.Answer.mock.calls).toEqual([answer]);
      cleanup();
    }
  });

  it("names it with no server session too", () => {
    open({ update: { version: "v0.32.0", servers: [] }, chats: [chat] }).show();
    expect(screen.getByRole("group", { name: "orch v0.32.0 is ready to install" }).textContent).not.toContain("until you next connect");
    expect(screen.getByRole("button", { name: "Quit without installing" })).toBeTruthy();
  });
});
