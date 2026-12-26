// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Workspace } from "../api";
import type { RunOutputEvent } from "../runs";

// App keeps one Tasks view while the project beside it changes. What the run
// panel holds is one project's: its output, whether it runs, the start in
// flight and the questions about it. The panel is the real one, over mocked
// bindings.
const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn(), TrustRunCommands: vi.fn() },
  servers: { List: vi.fn() },
  output: new Set<(ev: { data: unknown }) => void>(),
}));
vi.mock("@wailsio/runtime", () => ({
  Events: {
    On: (name: string, cb: (ev: { data: unknown }) => void) => {
      if (name === "run-output") h.output.add(cb);
      return () => h.output.delete(cb);
    },
  },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers }));

import { toasts } from "../toasts";
import { Tasks } from "./Tasks";

const folder = (name: string): Workspace & { root: string } => {
  const root = `/Users/me/${name}`;
  return { root, name, project: { project_id: name, project_name: name, root, available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] } };
};
const app = folder("app");
const site = folder("site");
const page = (w: Workspace, confirmRun?: boolean) => <Tasks workspace={w} selected="" onSelect={() => {}} onInit={() => {}} confirmRun={confirmRun} />;
const show = (event: RunOutputEvent) => act(() => h.output.forEach((cb) => cb({ data: event })));
const startButton = () => screen.queryByRole("button", { name: "Start run" });
const refusal = () =>
  Object.assign(new Error("nothing was started"), {
    cause: { code: "run.untrusted_commands", params: { folder: app.root, hash: "h1", commands: JSON.stringify([{ key: "verify.commands[0]", command: "make test" }]) } },
  });

// Tasks on app, Start run pressed there, its host not having answered yet.
async function pressed() {
  const start = { resolve: (_: { running: boolean; pid: number }) => {}, reject: (_: Error) => {} };
  h.projects.StartRun.mockReturnValueOnce(new Promise((resolve, reject) => Object.assign(start, { resolve, reject })));
  const view = render(page(app));
  await act(() => vi.dynamicImportSettled()); // the lazy run panel
  fireEvent.click(startButton()!);
  // The sheet's Start is the one that asks the run of its host.
  fireEvent.click(within(await screen.findByRole("dialog", { name: "Before the run" })).getByRole("button", { name: "Start" }));
  return { ...view, start };
}

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response("{}", { status: 404 })));
  h.servers.List.mockResolvedValue([]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
});
afterEach(async () => {
  cleanup();
  await act(async () => {}); // a question left open is answered no here, with its toast
  vi.clearAllMocks();
  vi.unstubAllGlobals();
  toasts.clear();
});

describe("Tasks when the project beside it changes", () => {
  it("shows the new project's run, and the start of the one before does not mark it as running", async () => {
    const { rerender, start } = await pressed();
    rerender(page(site));
    await act(async () => {});
    fireEvent.click(screen.getByRole("button", { name: "View log" }));
    await show({ root: site.root, data: btoa("building the site\n"), offset: 0 });
    expect.soft(screen.getByRole("log").textContent).toContain("building the site");

    await act(async () => start.resolve({ running: true, pid: 4242 }));
    expect.soft(startButton()).toBeTruthy();
    expect.soft(screen.queryByRole("button", { name: "Stop run" })).toBeNull();
  });

  it("asks an Estimate's Run about its own project only, and again on the way back", async () => {
    const confirm = () => screen.queryByRole("alertdialog", { name: "Start the run?" });
    const { rerender } = render(page(app, true));
    await act(() => vi.dynamicImportSettled());
    expect(confirm()).toBeTruthy();
    rerender(page(site));
    expect(confirm()).toBeNull();
    rerender(page(app, true)); // the tab keeps its flag until it is answered
    expect(confirm()).toBeTruthy();
  });

  it.each(["before", "after"])("answers no to the commands' question when the refusal arrives %s the change", async (when) => {
    const { rerender, start } = await pressed();
    const refuse = () => act(async () => start.reject(refusal()));
    const question = () => screen.queryByRole("alertdialog", { name: "Run this project's commands?" });
    if (when === "before") {
      await refuse();
      expect(question()).toBeTruthy();
    }
    rerender(page(site));
    if (when === "after") await refuse();
    await vi.waitFor(() => expect(toasts.snapshot().visible).toHaveLength(1));
    expect(toasts.snapshot().visible[0]).toMatchObject({ kind: "error", code: "run.untrusted_commands" });
    expect(question()).toBeNull();
    expect(h.projects.TrustRunCommands).not.toHaveBeenCalled();
    expect(h.projects.StartRun.mock.calls).toEqual([[app.root, { small: false, stop_after_s: 0 }]]);
  });
});
