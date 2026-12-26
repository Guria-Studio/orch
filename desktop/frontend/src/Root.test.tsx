// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The window's last boundary (F25.3.T2): App throws, the window says so
// instead of going blank, and Reload the window mounts it again in the same
// page. The bound services are stubs; Drafts records what it was asked.

const h = vi.hoisted(() => {
  const calls: string[] = [];
  const answers: Record<string, (...args: unknown[]) => unknown> = {};
  const service = (name: string) =>
    new Proxy(
      {},
      {
        get: (_, method) => {
          if (typeof method !== "string" || method === "then") return undefined;
          return async (...args: unknown[]) => {
            calls.push(`${name}.${method} ${JSON.stringify(args)}`);
            return answers[`${name}.${method}`]?.(...args) ?? null;
          };
        },
      },
    );
  const module = (prefix: string) =>
    new Proxy({}, { has: () => true, get: (_, k) => (typeof k === "string" && k !== "then" ? service(prefix + k) : undefined) });
  const app = { broken: true, mounts: 0 };
  const dialog = { broken: false };
  const handlers: Record<string, (e: { data: unknown }) => void> = {};
  return { calls, answers, module, app, dialog, handlers };
});

vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => h.module(""));
vi.mock("@wailsio/runtime", async (original) => {
  const real = await original<typeof import("@wailsio/runtime")>();
  const On = (name: string, fn: (e: { data: unknown }) => void) => {
    h.handlers[name] = fn;
    return () => delete h.handlers[name];
  };
  return { ...real, Events: { ...real.Events, On } };
});
vi.mock("./shell/QuitDialog", async (original) => {
  const { QuitDialog } = await original<typeof import("./shell/QuitDialog")>();
  return {
    QuitDialog: () => {
      if (h.dialog.broken) throw new Error("the question blew up");
      return <QuitDialog />;
    },
  };
});
vi.mock("./App", () => ({
  default: () => {
    h.app.mounts++;
    if (h.app.broken) throw new Error("the window blew up");
    return <p>the app</p>;
  },
}));
vi.mock("./shell/AgentTrustPrompt", () => ({ AgentTrustPrompt: () => null }));
vi.mock("./shell/FindingsDialog", () => ({ FindingsDialog: () => null }));

let Root: typeof import("./Root").Root;
let editor: typeof import("./editor");
let drafts: typeof import("./draftStore");

beforeEach(async () => {
  h.app.broken = true;
  h.app.mounts = 0;
  h.dialog.broken = false;
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.resetModules();
  Root = (await import("./Root")).Root;
  editor = await import("./editor");
  drafts = await import("./draftStore");
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
  h.calls.length = 0;
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

const draft = { root: "/w/a", path: "main.go", text: "package edited\n", base: "v1" };
const reload = () => fireEvent.click(screen.getByRole("button", { name: "Reload the window" }));

describe("a render error outside every pane", () => {
  it("shows the message, and Reload the window mounts the app again with its drafts", async () => {
    editor.keepDraft("file:/w/a:main.go", draft);
    render(<Root />);
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("The window could not be shown");
    expect(alert.textContent).toContain("the window blew up");
    expect(alert.textContent).toContain("The unsaved text of your files is kept.");

    h.app.broken = false;
    await drafts.draftStore.restore();
    reload();
    expect(await screen.findByText("the app")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(editor.draftOf("file:/w/a:main.go")).toEqual(draft);
  });

  it("sends the text that was still waiting before it mounts the app again", async () => {
    await drafts.draftStore.restore();
    editor.keepDraft("file:/w/a:main.go", { ...draft, text: "one" });
    editor.keepDraft("file:/w/a:main.go", { ...draft, text: "two" }); // waits for its file's pause
    render(<Root />);
    h.app.broken = false;
    reload();
    expect(await screen.findByText("the app")).toBeTruthy();
    const keeps = h.calls.filter((c) => c.startsWith("Drafts.Keep"));
    expect(keeps[keeps.length - 1]).toContain('"text":"two"');
  });

  it("mounts the app again even when the drafts are never answered", async () => {
    vi.useFakeTimers();
    h.answers["Drafts.Keep"] = () => new Promise(() => {});
    await drafts.draftStore.restore();
    editor.keepDraft("file:/w/a:main.go", draft);
    render(<Root />);
    h.app.broken = false;
    reload();
    expect(screen.queryByText("the app")).toBeNull();
    await act(async () => void (await vi.advanceTimersByTimeAsync(2000)));
    expect(screen.getByText("the app")).toBeTruthy();
  });

  it("shows the message again when the app still throws", async () => {
    await drafts.draftStore.restore();
    render(<Root />);
    const before = h.app.mounts;
    reload();
    await waitFor(() => expect(h.app.mounts).toBeGreaterThan(before));
    expect(screen.getByRole("alert").textContent).toContain("the window blew up");
  });
});

describe("the question before quitting", () => {
  const asked = () => act(async () => h.handlers["quit-asked"]({ data: { round: 1, files: [], chats: [{ agent: "claude", folder: "/w/a" }] } }));

  it("shows while the app's boundary shows its fallback", async () => {
    render(<Root />);
    await asked();
    expect(await screen.findByRole("alertdialog", { name: "Quit orch?" })).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toContain("the window blew up");
    expect(h.calls).toContain("Quit.Ack [1]");
  });

  it("is not acked when its dialog throws, and the window stays", async () => {
    h.dialog.broken = true;
    h.app.broken = false;
    render(<Root />);
    await asked();
    await vi.waitFor(() => expect(console.warn).toHaveBeenCalledWith("orch: a view failed to render", expect.objectContaining({ message: "the question blew up" })));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(screen.getByText("the app")).toBeTruthy();
    expect(h.calls.filter((c) => c.startsWith("Quit."))).toEqual([]);
  });
});
