// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ServerInfo } from "../servers";

const h = vi.hoisted(() => ({ Add: vi.fn(), AddFolder: vi.fn(), Connect: vi.fn(), copyText: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: { Add: h.Add }, Servers: { AddFolder: h.AddFolder, Connect: h.Connect } }));
vi.mock("../clipboard", () => ({ copyText: h.copyText }));

import { setLanguage } from "../i18n";
import { folderToAdd, MissingFolder } from "./MissingFolder";

const SID = "ab12cd34";
const FAR = `remote://${SID}/srv/far`;
const server = (state: string) => ({ id: SID, name: "devbox", target: "me@devbox", state }) as ServerInfo;
const onAdded = vi.fn();
const onServers = vi.fn();
const show = (root: string, servers: ServerInfo[] = [], more: Partial<Parameters<typeof MissingFolder>[0]> = {}) =>
  render(<MissingFolder root={root} servers={servers} onAdded={onAdded} onServers={onServers} {...more} />);
const click = (name: string) => act(async () => fireEvent.click(screen.getByRole("button", { name })));

beforeEach(() => {
  for (const fn of [h.Add, h.AddFolder, h.Connect, h.copyText, onAdded]) fn.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  setLanguage("en");
});

describe("a folder of this Mac", () => {
  it("is added again with one click, and the lists are read", async () => {
    show("/w/a");
    await click("Add it again");
    expect(h.Add.mock.calls).toEqual([["/w/a"]]);
    expect(onAdded.mock.calls).toEqual([["/w/a"]]);
  });

  it("says why when it is refused, and can be tried again", async () => {
    h.Add.mockRejectedValue(new Error("matched no directories"));
    show("/w/a");
    await click("Add it again");
    expect(screen.getByRole("alert").textContent).toContain("matched no directories");
    expect(onAdded).not.toHaveBeenCalled();
    expect(screen.getByRole<HTMLButtonElement>("button", { name: "Add it again" }).disabled).toBe(false);
  });

  // Projects.Add keeps a saved path as it is and answers no error.
  it("says it does not open when adding it changed nothing", async () => {
    show("/w/a");
    await click("Add it again");
    expect(screen.getByRole("alert").textContent).toContain("could not open this folder");
  });

  it("of a task's worktree, adds its project: the worktree itself is no folder to add", async () => {
    show("/w/a.worktrees/T1");
    await click("Add it again");
    expect(h.Add.mock.calls).toEqual([["/w/a"]]);
  });
});

describe("a folder on a server", () => {
  it("is added again there while the server is connected", async () => {
    show(FAR, [server("connected")]);
    expect(screen.getByText("devbox: /srv/far")).toBeTruthy();
    await click("Add it again");
    expect(h.AddFolder.mock.calls).toEqual([[SID, "/srv/far"]]);
    expect(onAdded.mock.calls).toEqual([[FAR]]);
  });

  it("asks to connect the server first", async () => {
    show(FAR, [server("offline")]);
    expect(screen.queryByRole("button", { name: "Add it again" })).toBeNull();
    await click("Connect");
    expect(h.Connect.mock.calls).toEqual([[SID]]);
    expect(h.AddFolder).not.toHaveBeenCalled();
  });

  it("waits while the server connects", () => {
    show(FAR, [server("connecting")]);
    expect(screen.getByRole<HTMLButtonElement>("button", { name: "Connecting" }).disabled).toBe(true);
  });

  it("points to the server first when that is gone too", async () => {
    show(FAR);
    expect(screen.getByText(/Add the server first/)).toBeTruthy();
    await click("Go to Servers");
    expect(onServers).toHaveBeenCalledOnce();
    expect(h.AddFolder).not.toHaveBeenCalled();
  });
});

it("shows a file's unsaved text, to copy", async () => {
  show("/w/a", [], { draft: { name: "main.go", text: "package edited\n" } });
  expect(screen.getByText(/unsaved changes to main\.go/)).toBeTruthy();
  expect(screen.getByText("package edited")).toBeTruthy();
  await click("Copy");
  expect(h.copyText.mock.calls).toEqual([["package edited\n"]]);
  expect(screen.getByRole("button", { name: "Copied" })).toBeTruthy();
});

it.each([
  ["es", "Esta carpeta ya no está agregada a orch", "Agregarla de nuevo"],
  ["pt", "Esta pasta não está mais adicionada ao orch", "Adicionar de novo"],
] as const)("speaks %s", (lang, title, button) => {
  setLanguage(lang);
  show("/w/a", [], { banner: true });
  expect(screen.getByRole("region", { name: title })).toBeTruthy();
  expect(screen.getByRole("button", { name: button })).toBeTruthy();
});

it.each([
  ["/w/a", "/w/a"],
  ["/w/a.worktrees/T1", "/w/a"],
  ["/w/a/.worktrees/T1", "/w/a"],
  [`${FAR}.worktrees/T1`, FAR],
])("folderToAdd(%s)", (root, want) => expect(folderToAdd(root)).toBe(want));
