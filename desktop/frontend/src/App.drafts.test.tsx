// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { DraftList, SavedDraft } from "./models";

// The files left unsaved when the app ended (F25.2.T2), in the assembled
// window: each opens its tab again with its text, marked unsaved. Every bound
// service is a stub that records its calls, as in App.missingFolder.test.tsx.

const SID = "ab12cd34";
const FAR = `remote://${SID}/srv/far`;

const h = vi.hoisted(() => {
  const calls: { service: string; method: string; args: unknown[] }[] = [];
  const answers: Record<string, (...args: unknown[]) => unknown> = {};
  const service = (name: string) =>
    new Proxy(
      {},
      {
        get: (_, method) => {
          if (typeof method !== "string" || method === "then") return undefined;
          return async (...args: unknown[]) => {
            calls.push({ service: name, method, args });
            return answers[`${name}.${method}`]?.(...args) ?? null;
          };
        },
      },
    );
  const module = (prefix: string) =>
    new Proxy({}, { has: () => true, get: (_, k) => (typeof k === "string" && k !== "then" ? service(prefix + k) : undefined) });
  return { calls, answers, module };
});

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.module(""));
vi.mock("@wailsio/runtime", async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => {}, Off: () => {}, Emit: () => Promise.resolve() },
  Call: { ByName: () => Promise.resolve(null) },
  Browser: { OpenURL: () => Promise.resolve() },
  Clipboard: { SetText: () => Promise.resolve(), Text: () => Promise.resolve("") },
}));
// Monaco's editor as a textarea that keeps its draft as FileEditor does, in
// the drafts of the page loaded last (a mock outlives vi.resetModules).
let page: typeof import("./editor");
vi.mock("./shell/FileEditor", () => ({
  default: ({ root, path, file }: { root: string; path: string; file: { text: string; version: string } }) => {
    const key = `file:${root}:${path}`;
    return <textarea aria-label="editor" defaultValue={page.openingText(key, file.text)} onChange={(e) => page.keepDraft(key, { root, path, text: e.target.value, base: file.version })} />;
  },
}));

const saved = (root: string, path: string, text: string): SavedDraft => ({ root, path, text, base: "v0", savedAt: "2026-12-25T10:00:00Z" });
const server = (state: string) => ({ id: SID, name: "devbox", target: "me@devbox", state, step: "", progress: 0, lastContact: "10:42", os: "linux", arch: "amd64", home: "/home/me" });
const offline = () => Object.assign(new Error("devbox is offline"), { cause: { code: "remote.offline", params: { server: "devbox", since: "10:42" } } });

let drafts: SavedDraft[] = [];

// The window's drafts are asked for once per page load: each test loads the page again.
let App: typeof import("./App").default;
beforeEach(async () => {
  drafts = [];
  localStorage.clear();
  Object.assign(h.answers, {
    "Drafts.List": (): DraftList => ({ drafts, movedTo: "" }),
    "Servers.List": () => [server("offline")],
    "Servers.Folders": () => [{ server: SID, path: "/srv/far" }],
    "Servers.Tabs": () => [],
    "Projects.Prefs": () => ({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] }),
    "Projects.Status": () => ({ paths: ["/w/a"] }),
    "Projects.SavedEntry": (path: unknown) => (path === "/w/a" ? path : ""),
    "Files.Capabilities": () => ({ reveal: false, trash: false, apps: [] }),
    "Files.List": () => [{ name: "main.go", path: "main.go", dir: false }],
    "Files.Read": (root: unknown) => {
      if (root === FAR) throw offline();
      if (root !== "/w/a") throw new Error(`${String(root)} is not one of the folders added to orch`);
      return { text: "package main\n", version: "v1", size: 13, binary: false, truncated: false };
    },
    "Files.Worktrees": () => ({ worktrees: [], truncated: false }),
    "Git.TaskSource": () => ({ kind: "none", errorCode: "git.task_no_source" }),
    "ChatService.Saved": () => [],
    "ChatService.ConnectedAgents": () => [],
  });
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) =>
      url === "/api/portfolio"
        ? new Response(JSON.stringify({ projects: [], unavailable: [{ root: "/w/a", reason: "no tasks.json" }] }))
        : new Response("{}", { status: 503 }),
    ),
  );
  vi.resetModules();
  App = (await import("./App")).default;
  page = await import("./editor");
  await import("./shell/FileEditor");
  await import("./shell/MissingFolder");
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  h.calls.length = 0;
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

const argsOf = (name: string) => h.calls.filter((c) => `${c.service}.${c.method}` === name).map((c) => c.args);
// The window, with what the stubs answer at once already in.
const start = () => act(async () => void render(<App />));
const editor = () => screen.findByLabelText<HTMLTextAreaElement>("editor");
const unsaved = (tab: HTMLElement) => within(tab).queryByRole("img", { name: "Unsaved changes" });

describe("a file left unsaved", () => {
  it("opens its tab again, marked unsaved, with the text that was typed", async () => {
    drafts = [saved("/w/a", "notes.txt", "first"), saved("/w/a", "main.go", "package edited\n")];
    await start();
    expect((await editor()).value).toBe("package edited\n"); // the last one saved is in front
    const tabs = screen.getAllByRole("tab");
    expect(tabs.map((x) => x.textContent)).toEqual(["notes.txt", "main.go"]);
    expect(tabs.map((x) => !!unsaved(x))).toEqual([true, true]);
    expect(argsOf("Drafts.List")).toHaveLength(1);
    expect(argsOf("Drafts.Keep")).toEqual([]);

    fireEvent.click(tabs[0]);
    await waitFor(async () => expect((await editor()).value).toBe("first"));
  });

  it("opens too when its folder is on a server that is offline, saying so", async () => {
    drafts = [saved(FAR, "main.go", "package far\n")];
    await start();
    expect((await editor()).value).toBe("package far\n");
    expect(unsaved(screen.getByRole("tab", { name: /main\.go/ }))).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toContain("devbox is offline");
  });

  it("shows where its folder is no longer added", async () => {
    drafts = [saved("/w/gone", "main.go", "package gone\n")];
    await start();
    expect(await screen.findByRole("region", { name: "This folder is no longer added to orch" })).toBeTruthy();
    expect(screen.getByText("package gone")).toBeTruthy();
    expect(unsaved(screen.getByRole("tab", { name: /main\.go/ }))).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("is dropped from the drafts file once Discard is confirmed", async () => {
    drafts = [saved("/w/a", "main.go", "package edited\n")];
    await start();
    await editor();
    fireEvent.keyDown(window, { key: "w", metaKey: true });
    expect(await screen.findByRole("alertdialog")).toBeTruthy();
    expect(argsOf("Drafts.Drop")).toEqual([]);
    fireEvent.click(screen.getByRole("button", { name: "Discard changes" }));
    await waitFor(() => expect(argsOf("Drafts.Drop")).toEqual([["/w/a", "main.go"]]));
    expect(screen.queryByRole("tab")).toBeNull();
  });

  it("shows in a tab that was opened before the drafts were read", async () => {
    let answer = (_: DraftList) => {};
    h.answers["Drafts.List"] = () => new Promise<DraftList>((resolve) => (answer = resolve));
    await start();
    fireEvent.click(await screen.findByText("main.go"));
    expect((await editor()).value).toBe("package main\n");
    await act(async () => answer({ drafts: [saved("/w/a", "main.go", "package edited\n")], movedTo: "" }));
    await waitFor(async () => expect((await editor()).value).toBe("package edited\n"));
    expect(screen.getAllByRole("tab")).toHaveLength(1);
    expect(page.draftOf("file:/w/a:main.go")?.base).toBe("v0");
  });
});

it("what is typed goes to the drafts file, and opens no tab of its own", async () => {
  await start();
  fireEvent.click(await screen.findByText("main.go"));
  fireEvent.change(await editor(), { target: { value: "package typed\n" } });
  await waitFor(() => expect(argsOf("Drafts.Keep")).toEqual([[{ root: "/w/a", path: "main.go", text: "package typed\n", base: "v1", savedAt: "" }]]));
});
