// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn() },
  servers: { List: vi.fn() },
  handlers: {} as Record<string, (ev: { data: unknown }) => void>,
}));
vi.mock("@wailsio/runtime", () => ({
  Events: {
    On: (name: string, cb: (ev: { data: unknown }) => void) => {
      h.handlers[name] = cb;
      return () => {};
    },
  },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers }));

import { RunPanel } from "./RunPanel";
import { toasts } from "../toasts";

const root = "remote://ab12cd34/srv/app";
const server = { id: "ab12cd34", name: "devbox", target: "me@devbox", state: "connected", lastContact: "" };

// Mounts the panel and lets the server list land, so the offline guard sees it connected.
async function mount(running = false) {
  render(<RunPanel root={root} server="devbox" running={running} />);
  await act(async () => {});
}

const output = (data: string, offset: number, gap?: number) => act(() => h.handlers["run-output"]({ data: { root, data: btoa(data), offset, gap } }));

beforeEach(() => {
  h.servers.List.mockResolvedValue([server]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  h.projects.StartRun.mockResolvedValue({ running: true, pid: 4242 });
  h.projects.StopRun.mockResolvedValue({ running: true, pid: 4242 });
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

describe("RunPanel", () => {
  it("Start run calls StartRun and shows running", async () => {
    await mount();
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    expect(await screen.findByRole("button", { name: "Stop run" })).toBeTruthy();
    expect(h.projects.StartRun).toHaveBeenCalledWith(root);
    expect(screen.getByText("Running")).toBeTruthy();
  });

  it("a run.already_running refusal is a toast whose text names the pid", async () => {
    h.projects.StartRun.mockRejectedValue(
      Object.assign(new Error("a run is already going"), { cause: { code: "run.already_running", params: { pid: "4242", started: "10:00" } } }),
    );
    await mount();
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.map((x) => x.text).join()).toContain("pid 4242"));
    expect(toasts.snapshot().visible[0]).toMatchObject({ kind: "error", code: "run.already_running", detail: "a run is already going" });
    expect(screen.queryByRole("alert")).toBeNull();

  });

  it("renders run-output events in order, with the gap marker", async () => {
    await mount(true);
    await output("one\n", 0);
    await output("two\n", 4);
    await output("three\n", 108, 100);
    const log = screen.getByRole("log").textContent ?? "";
    expect(log).toContain("100 bytes of earlier output were skipped");
    expect(log.indexOf("one")).toBeLessThan(log.indexOf("two"));
    expect(log.indexOf("two")).toBeLessThan(log.indexOf("earlier output"));
    expect(log.indexOf("earlier output")).toBeLessThan(log.indexOf("three"));
  });

  it("Stop run then Stop now call StopRun with now false, then true", async () => {
    await mount(true);
    fireEvent.click(screen.getByRole("button", { name: "Stop run" }));
    fireEvent.click(await screen.findByRole("button", { name: "Stop now" }));
    expect(h.projects.StopRun).toHaveBeenNthCalledWith(1, root, false);
    await screen.findByText("Stopping…");
    expect(h.projects.StopRun).toHaveBeenNthCalledWith(2, root, true);
  });
});

// An Estimate's Run in the chat opens the tasks tab with confirmRun (arch
// 004 D9): the panel asks once, and only its Start starts the run.
describe("RunPanel asked to confirm a run", () => {
  async function mountConfirm(onConfirmHandled = vi.fn()) {
    render(<RunPanel root={root} server="devbox" running={false} confirmRun onConfirmHandled={onConfirmHandled} />);
    await act(async () => {});
    return onConfirmHandled;
  }

  it("shows the confirmation and starts nothing by itself", async () => {
    await mountConfirm();
    expect(screen.getByRole("alertdialog", { name: "Start the run?" })).toBeTruthy();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
  });

  it("Start in the confirmation calls StartRun once", async () => {
    const handled = await mountConfirm();
    const dialog = screen.getByRole("alertdialog", { name: "Start the run?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Start" }));
    await vi.waitFor(() => expect(h.projects.StartRun).toHaveBeenCalledTimes(1));
    expect(h.projects.StartRun).toHaveBeenCalledWith(root);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(handled).toHaveBeenCalledTimes(1);
  });

  it("Cancel never calls StartRun", async () => {
    const handled = await mountConfirm();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await act(async () => {});
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(handled).toHaveBeenCalledTimes(1);
  });

  it("without confirmRun there is no confirmation", async () => {
    await mount();
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
  });
});

describe("RunPanel of a project on this Mac", () => {
  const local = "/Users/me/app";
  const noLog = () => Object.assign(new Error("run.attach: no run has output here yet"), { cause: { code: "remote.protocol", params: { detail: "no run log" } } });

  it("says it runs on this Mac and starts the run there", async () => {
    render(<RunPanel root={local} server="local" running={false} />);
    await act(async () => {});
    expect(screen.getByRole("heading", { name: "Run on this Mac" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    expect(await screen.findByRole("button", { name: "Stop run" })).toBeTruthy();
    expect(h.projects.StartRun).toHaveBeenCalledWith(local);
  });

  it("reports nothing when no run has written a log yet", async () => {
    h.projects.AttachRunOutput.mockRejectedValue(noLog());
    render(<RunPanel root={local} server="local" running={false} />);
    await act(async () => {});
    expect(h.projects.AttachRunOutput).toHaveBeenCalledWith(local, 0);
    expect(toasts.snapshot().visible).toEqual([]);
    expect(screen.getByText("No run output yet.")).toBeTruthy();
  });

  it("words a refusal for this project, not for a server", async () => {
    h.projects.StartRun.mockRejectedValue(
      Object.assign(new Error("an orch run is already running on this project (pid 4242)"), { cause: { code: "run.already_running", params: { pid: "4242", started: "10:00" } } }),
    );
    render(<RunPanel root={local} server="local" running={false} />);
    await act(async () => {});
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.length).toBe(1));
    expect(toasts.snapshot().visible[0]).toMatchObject({ kind: "error", code: "run.already_running", text: expect.stringContaining("in this project (pid 4242") });
    expect(toasts.snapshot().visible[0].text).not.toContain("server");
  });

  it("shows the Go side's own text for a local remote.protocol error", async () => {
    h.projects.StartRun.mockRejectedValue(
      Object.assign(new Error("/Users/me/app is not an orch project (no .orchestrator/)"), { cause: { code: "remote.protocol", params: { detail: "not an orch project" } } }),
    );
    render(<RunPanel root={local} server="local" running={false} />);
    await act(async () => {});
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.length).toBe(1));
    expect(toasts.snapshot().visible[0]).toMatchObject({ code: "remote.protocol", text: "/Users/me/app is not an orch project (no .orchestrator/)" });
  });
});
