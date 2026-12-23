// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ServerInfo } from "../servers";

const h = vi.hoisted(() => ({ Add: vi.fn(), SavedEntry: vi.fn(), AddFolder: vi.fn(), Connect: vi.fn(), copyText: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: { Add: h.Add, SavedEntry: h.SavedEntry }, Servers: { AddFolder: h.AddFolder, Connect: h.Connect } }));
vi.mock("../clipboard", () => ({ copyText: h.copyText }));

import { setLanguage } from "../i18n";
import { folderToAdd, MissingFolder } from "./MissingFolder";

const SID = "ab12cd34";
const FAR = `remote://${SID}/srv/far`;
const server = (state: string) => ({ id: SID, name: "devbox", target: "me@devbox", state }) as ServerInfo;
const onAdded = vi.fn();
const onServers = vi.fn();
const show = (root: string, servers: ServerInfo[] = [], more: Partial<Parameters<typeof MissingFolder>[0]> = {}) =>
  act(async () => void render(<MissingFolder root={root} servers={servers} onAdded={onAdded} onServers={onServers} {...more} />));
const click = (name: string) => act(async () => fireEvent.click(screen.getByRole("button", { name })));

beforeEach(() => {
  for (const fn of [h.Add, h.AddFolder, h.Connect, h.copyText, onAdded]) fn.mockResolvedValue(undefined);
  h.SavedEntry.mockResolvedValue(""); // the folder is no longer in the list
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  setLanguage("en");
});

describe("a folder of this Mac", () => {
  it("is added again with one click, and the lists are read", async () => {
    await show("/w/a");
    await click("Add it again");
    expect(h.Add.mock.calls).toEqual([["/w/a"]]);
    expect(onAdded.mock.calls).toEqual([["/w/a"]]);
  });

  it("says why when it is refused, and can be tried again", async () => {
    h.Add.mockRejectedValue(new Error("matched no directories"));
    await show("/w/a");
    await click("Add it again");
    expect(screen.getByRole("alert").textContent).toContain("matched no directories");
    expect(onAdded).not.toHaveBeenCalled();
    expect(screen.getByRole<HTMLButtonElement>("button", { name: "Add it again" }).disabled).toBe(false);
  });

  // Projects.Add keeps a saved path as it is and answers no error.
  it("says it does not open when adding it changed nothing", async () => {
    await show("/w/a");
    await click("Add it again");
    expect(screen.getByRole("alert").textContent).toContain("could not open this folder");
  });

  it("of a task's worktree, adds its project: the worktree itself is no folder to add", async () => {
    await show("/w/a.worktrees/T1");
    await click("Add it again");
    expect(h.Add.mock.calls).toEqual([["/w/a"]]);
  });
});

// It was not there when the app started (its drive was not connected).
describe("a folder of this Mac still in the saved list", () => {
  const NOT_FOUND = "This folder was not found";
  it.each([
    ["/w/a", "/w/a", "/w/a"],
    ["~/code/*", "/Users/me/code/a", "/Users/me/code/a"],
    ["/w/a", "/w/a.worktrees/T1", "/w/a"],
  ])("says it was not found and tries the entry %s again", async (entry, root, asked) => {
    h.SavedEntry.mockResolvedValue(entry);
    await show(root);
    expect(h.SavedEntry.mock.calls).toEqual([[asked]]);
    expect(screen.getByRole("region", { name: NOT_FOUND })).toBeTruthy();
    expect(screen.queryByText(/no longer added/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Add it again" })).toBeNull();
    await click("Try again");
    expect(h.Add.mock.calls).toEqual([[entry]]);
    expect(onAdded.mock.calls).toEqual([[asked]]);
  });

  it("says so, translated, when it is still not there", async () => {
    h.SavedEntry.mockResolvedValue("/w/a");
    h.Add.mockRejectedValue(Object.assign(new Error("no folder matches /w/a"), { cause: { code: "files.folder_not_found", params: { path: "/w/a" } } }));
    setLanguage("es");
    await show("/w/a");
    await click("Reintentar");
    expect(screen.getByRole("alert").textContent).toBe("Ninguna carpeta coincide con “/w/a”.");
  });

  it("says nothing until the list answers", async () => {
    let answer = (_: string) => {};
    h.SavedEntry.mockReturnValue(new Promise<string>((r) => (answer = r)));
    await show("/w/a");
    expect(screen.queryByRole("region")).toBeNull();
    await act(async () => answer("/w/a"));
    expect(screen.getByRole("region", { name: NOT_FOUND })).toBeTruthy();
  });

  it("follows the list: removed from it meanwhile, it is no longer added", async () => {
    h.SavedEntry.mockResolvedValue("/w/a");
    const props = { root: "/w/a", servers: [], onAdded, onServers };
    const { rerender } = await act(async () => render(<MissingFolder {...props} lists={[]} />));
    expect(screen.getByRole("region", { name: NOT_FOUND })).toBeTruthy();
    h.SavedEntry.mockResolvedValue("");
    await act(async () => rerender(<MissingFolder {...props} lists={[]} />));
    expect(screen.getByRole("button", { name: "Add it again" })).toBeTruthy();
  });
});

describe("a folder on a server", () => {
  it("is added again there while the server is connected", async () => {
    await show(FAR, [server("connected")]);
    expect(screen.getByText("devbox: /srv/far")).toBeTruthy();
    await click("Add it again");
    expect(h.AddFolder.mock.calls).toEqual([[SID, "/srv/far"]]);
    expect(onAdded.mock.calls).toEqual([[FAR]]);
  });

  it("asks to connect the server first", async () => {
    await show(FAR, [server("offline")]);
    expect(screen.queryByRole("button", { name: "Add it again" })).toBeNull();
    await click("Connect");
    expect(h.Connect.mock.calls).toEqual([[SID]]);
    expect(h.AddFolder).not.toHaveBeenCalled();
  });

  it("waits while the server connects", async () => {
    await show(FAR, [server("connecting")]);
    expect(screen.getByRole<HTMLButtonElement>("button", { name: "Connecting" }).disabled).toBe(true);
  });

  it("points to the server first when that is gone too", async () => {
    await show(FAR);
    expect(screen.getByText(/Add the server first/)).toBeTruthy();
    await click("Go to Servers");
    expect(onServers).toHaveBeenCalledOnce();
    expect(h.AddFolder).not.toHaveBeenCalled();
  });
});

it("shows a file's unsaved text, to copy", async () => {
  await show("/w/a", [], { draft: { name: "main.go", text: "package edited\n" } });
  expect(screen.getByText(/unsaved changes to main\.go/)).toBeTruthy();
  expect(screen.getByText("package edited")).toBeTruthy();
  await click("Copy");
  expect(h.copyText.mock.calls).toEqual([["package edited\n"]]);
  expect(screen.getByRole("button", { name: "Copied" })).toBeTruthy();
});

it.each([
  ["es", "Esta carpeta ya no está agregada a orch", "Agregarla de nuevo"],
  ["pt", "Esta pasta não está mais adicionada ao orch", "Adicionar de novo"],
] as const)("speaks %s", async (lang, title, button) => {
  setLanguage(lang);
  await show("/w/a", [], { banner: true });
  expect(screen.getByRole("region", { name: title })).toBeTruthy();
  expect(screen.getByRole("button", { name: button })).toBeTruthy();
});

it.each([
  ["/w/a", "/w/a"],
  ["/w/a.worktrees/T1", "/w/a"],
  ["/w/a/.worktrees/T1", "/w/a"],
  [`${FAR}.worktrees/T1`, FAR],
])("folderToAdd(%s)", (root, want) => expect(folderToAdd(root)).toBe(want));
