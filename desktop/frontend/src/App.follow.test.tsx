// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// An open file follows what the tree moved: its tab is retitled and keyed by
// the new path, keeps its unsaved text, stays active, saves to the new path and
// comes back where its cursor was. A copy changes no tab.

const h = vi.hoisted(() => {
  const service = (own: Record<string, unknown>) =>
    new Proxy(own, { get: (o, k: string) => (k in o ? o[k] : (o[k] = vi.fn(() => Promise.resolve(null)))) });
  const files = { List: vi.fn(), Read: vi.fn(), Write: vi.fn(), Capabilities: vi.fn() };
  const servers = { List: vi.fn(), Folders: vi.fn(), Tabs: vi.fn() };
  const search = { Paths: vi.fn(), Start: vi.fn() };
  const projects = { Prefs: vi.fn() };
  const bindings = new Proxy({ Files: service(files), Servers: service(servers), Search: service(search), Projects: service(projects) } as Record<string, unknown>, {
    get: (o, k: string) => (k in o ? o[k] : (o[k] = service({}))),
    has: () => true,
  });

  // A fake Monaco: models that hold text and tell their listeners, and editors that keep a cursor line,
  // hand it out as their view state and take it back.
  type Model = { value: string; alt: number; listeners: (() => void)[] };
  type Editor = { line: number; commands: Map<number, () => void>; model: Model };
  const models: Model[] = [];
  const editors: Editor[] = [];
  const monaco = {
    Uri: { file: (p: string) => p, parse: (p: string) => p },
    KeyMod: { CtrlCmd: 1 },
    KeyCode: { KeyS: 2 },
    languages: { getLanguages: () => [] },
    editor: {
      getModel: () => null,
      createModel: (value: string): unknown => {
        const m: Model = { value, alt: 1, listeners: [] };
        models.push(m);
        return Object.assign(m, {
          getValue: () => m.value,
          setValue: (v: string) => void (m.value = v),
          getAlternativeVersionId: () => m.alt,
          getLineCount: () => 100,
          getLineLength: () => 10,
          onDidChangeContent: (fn: () => void) => {
            m.listeners.push(fn);
            return { dispose: () => void (m.listeners = m.listeners.filter((x) => x !== fn)) };
          },
          dispose() {},
        });
      },
      create: (_host: unknown, opts: { model: Model }): unknown => {
        const e: Editor = { line: 1, commands: new Map(), model: opts.model };
        editors.push(e);
        return {
          addCommand: (keys: number, fn: () => void) => void e.commands.set(keys, fn),
          updateOptions() {},
          focus() {},
          setSelection() {},
          revealLineInCenter() {},
          saveViewState: () => ({ line: e.line }),
          restoreViewState: (s: { line: number }) => void (e.line = s.line),
          dispose() {},
        };
      },
    },
  };
  const edit = (m: Model, text: string) => {
    m.value = text;
    m.alt += 1;
    m.listeners.forEach((fn) => fn());
  };
  return { files, servers, search, projects, bindings, service, monaco, models, editors, edit };
});
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.bindings);
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {}, Types: { Mac: {} } }, Create: { Events: {} }, Call: h.service({}), Clipboard: h.service({}), Browser: h.service({}), System: h.service({}), Window: h.service({}) }));
vi.mock("./shell/monacoSetup", () => ({ monaco: h.monaco, THEME: "t" }));
// The tree is its own tests' (Files.dnd.test.tsx): here it is buttons that open a file and report what moved.
vi.mock("./shell/RightSidebar", () => ({
  RightSidebar: (p: { root: string; onOpenFile: (path: string) => void; onMoved?: (root: string, moves: { from: string; to: string }[]) => void }) => (
    <div>
      <button onClick={() => p.onOpenFile("src/a.go")}>open a</button>
      <button onClick={() => p.onOpenFile("b.go")}>open b</button>
      <button onClick={() => p.onMoved?.(p.root, [{ from: "src", to: "pkg/src" }])}>move src</button>
      <button onClick={() => p.onMoved?.(p.root, [])}>copy src</button>
    </div>
  ),
}));

import App from "./App";
import { dropDraft } from "./editor";
import { toasts } from "./toasts";

const SERVER = { id: "ab12cd34", name: "Homelab", target: "me@homelab", state: "connected", step: "", progress: 0, lastContact: "", os: "linux", arch: "amd64", home: "/home/me" };
const ROOT = "remote://ab12cd34/srv/app";

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => new Response(JSON.stringify(String(url).endsWith("/portfolio") ? { projects: [], unavailable: [] } : { tasks: [] }), { status: 200 })));
  h.projects.Prefs.mockResolvedValue({});
  h.servers.List.mockResolvedValue([SERVER]);
  h.servers.Folders.mockResolvedValue([{ server: SERVER.id, path: "/srv/app" }]);
  h.servers.Tabs.mockResolvedValue([]);
  h.files.Capabilities.mockResolvedValue({ reveal: false, trash: false, apps: [] });
  h.files.List.mockResolvedValue([]);
  h.files.Read.mockImplementation(async (_root: string, path: string) => ({ text: `// ${path}\n`, version: "v1", size: 10, binary: false, truncated: false }));
  h.files.Write.mockResolvedValue({ conflict: false, version: "v2" });
  h.search.Paths.mockResolvedValue({ paths: [], truncated: false });
});
afterEach(() => {
  cleanup();
  for (const k of ["src/a.go", "pkg/src/a.go", "b.go"]) dropDraft(`file:${ROOT}:${k}`);
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  h.models.length = 0;
  h.editors.length = 0;
  toasts.clear();
});

async function pickServerFolder() {
  render(<App />);
  await screen.findByTitle("/srv/app");
  fireEvent.click(document.querySelector<HTMLElement>(`[data-row="checkout:${ROOT}"] button:not([data-row-toggle])`)!);
  await screen.findByRole("button", { name: "open a" });
}

const last = () => h.editors[h.editors.length - 1];

// a.go open in the editor and edited, not saved.
async function openAndEditA() {
  await pickServerFolder();
  fireEvent.click(screen.getByRole("button", { name: "open a" }));
  await screen.findByRole("tab", { name: /a\.go/ });
  await waitFor(() => expect(h.editors).toHaveLength(1));
  act(() => h.edit(h.models[0], "edited\n"));
  await waitFor(() => expect(within(screen.getByRole("tab", { name: /a\.go/ })).queryByRole("img")).not.toBeNull());
}

describe("an open file when the tree moves its folder", () => {
  it("retitles the tab with the new path, keeps it dirty and active, and saves to the new path", async () => {
    await openAndEditA();

    fireEvent.click(screen.getByRole("button", { name: "move src" }));

    await waitFor(() => expect(h.files.Read).toHaveBeenCalledWith(ROOT, "pkg/src/a.go"));
    await waitFor(() => expect(last().model.value).toBe("edited\n")); // remounted under the new key, with the unsaved text
    const tabs = screen.getAllByRole("tab");
    expect(tabs).toHaveLength(1);
    const tab = tabs[0];
    expect(tab.textContent).toContain("a.go");
    expect(tab.getAttribute("aria-selected")).toBe("true");
    expect(within(tab).queryByRole("img")).not.toBeNull(); // still dirty

    act(() => last().commands.get(1 | 2)!()); // ⌘S
    await waitFor(() => expect(h.files.Write).toHaveBeenCalledWith(ROOT, "pkg/src/a.go", "edited\n", "v1"));
  }, 20_000); // the file's first mount of App can pass 5 s on a busy machine

  it("changes no tab for a copy", async () => {
    await openAndEditA();

    fireEvent.click(screen.getByRole("button", { name: "copy src" }));

    expect(h.editors).toHaveLength(1);
    expect(h.files.Read).not.toHaveBeenCalledWith(ROOT, "pkg/src/a.go");
    expect(screen.getAllByRole("tab")).toHaveLength(1);
    expect(within(screen.getByRole("tab", { name: /a\.go/ })).queryByRole("img")).not.toBeNull();
  });
});

describe("an open file's editor", () => {
  it("comes back on the cursor line it was left on when another tab is shown and this one again", async () => {
    await pickServerFolder();
    fireEvent.click(screen.getByRole("button", { name: "open a" }));
    await waitFor(() => expect(h.editors).toHaveLength(1));
    h.editors[0].line = 7;

    fireEvent.click(screen.getByRole("button", { name: "open b" }));
    await waitFor(() => expect(last().model.value).toContain("b.go"));
    fireEvent.click(await screen.findByRole("tab", { name: /a\.go/ }));

    await waitFor(() => expect(last().model.value).toContain("src/a.go"));
    expect(last().line).toBe(7);
  });
});
