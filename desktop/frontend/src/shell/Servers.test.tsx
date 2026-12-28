// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { act, useReducer, type ComponentProps } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  on: null as null | ((ev: { data: unknown }) => void),
  api: { List: vi.fn(), Add: vi.fn(), Remove: vi.fn(), Rename: vi.fn(), Connect: vi.fn(), Disconnect: vi.fn(), RetryNow: vi.fn(), StopRetrying: vi.fn(), Browse: vi.fn(), AddFolder: vi.fn(), RemoveFolder: vi.fn() },
  openHome: vi.fn(),
  openURL: vi.fn(),
}));
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (_: string, fn: (ev: { data: unknown }) => void) => ((h.on = fn), () => {}) },
  Browser: { OpenURL: h.openURL },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Servers: h.api }));
vi.mock("../remoteTerminals", () => ({ openHome: h.openHome }));

import { initialServers, serversAction } from "../servers";
import { HostBadge } from "./HostBadge";
import { ServersSection, useServers } from "./Servers";
import { toasts } from "../toasts";

type Rest = Omit<ComponentProps<typeof ServersSection>, "servers" | "onServer">;

// Settings > Servers as App mounts it: the window keeps the list (useServers
// over the "server" events) and hands it to the section.
function Servers(props: Rest) {
  const [state, dispatch] = useReducer(serversAction, initialServers);
  useServers(dispatch);
  return <ServersSection servers={state.servers} onServer={dispatch} {...props} />;
}

const info = (over: Record<string, unknown> = {}) => ({
  id: "ab12cd34", name: "devbox", target: "me@devbox", state: "offline", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "", ...over,
});
const send = (over: Record<string, unknown>) => act(() => h.on?.({ data: info(over) }));

beforeEach(() => {
  h.api.List.mockResolvedValue([]);
  for (const call of [h.api.Remove, h.api.Rename, h.api.Connect, h.api.Disconnect, h.api.RetryNow, h.api.StopRetrying]) call.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

describe("Servers", () => {
  it("lists a server by the name it was added with", async () => {
    h.api.Add.mockResolvedValue(info());
    render(<Servers onTerminal={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText("user@host or ssh alias"), { target: { value: "me@devbox" } });
    fireEvent.change(within(dialog).getByLabelText("Name (optional)"), { target: { value: "devbox" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add server" }));
    expect(await screen.findByText("devbox")).toBeTruthy();
    expect(h.api.Add).toHaveBeenCalledWith("me@devbox", "devbox");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("shows the orch version the server runs once it answered", async () => {
    h.api.List.mockResolvedValue([info({ state: "connected", version: "v0.34.1" })]);
    render(<Servers onTerminal={() => {}} />);
    expect((await screen.findByLabelText("orch v0.34.1 on the server")).textContent).toBe("orch v0.34.1");
    send({ state: "offline", version: "" });
    expect(screen.queryByLabelText(/on the server$/)).toBeNull();
  });

  it("keeps the add dialog open and says a target it cannot use under the field, not in a toast", async () => {
    h.api.Add.mockRejectedValue({ message: "bad", cause: { code: "remote.bad_target", params: { target: "a b" } } });
    render(<Servers onTerminal={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText("user@host or ssh alias"), { target: { value: "a b" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add server" }));
    expect((await within(dialog).findByRole("alert")).textContent).toContain("a b is not a valid server or remote folder");
    expect(within(dialog).getByLabelText("user@host or ssh alias").getAttribute("aria-invalid")).toBe("true");
    expect(toasts.snapshot().visible).toEqual([]);
  });

  it("toasts an add that fails for another reason, and keeps the dialog open with no field error", async () => {
    h.api.Add.mockRejectedValue({ message: "saving servers.json: disk full", cause: { code: "test.save_failed", params: null } });
    render(<Servers onTerminal={() => {}} />);
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText("user@host or ssh alias"), { target: { value: "me@devbox" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Add server" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible).toMatchObject([{ kind: "error", code: "test.save_failed", detail: "saving servers.json: disk full" }]));
    expect(screen.getByRole("dialog")).toBeTruthy();
    expect(within(dialog).queryByRole("alert")).toBeNull();
  });

  it("toasts a connect that is refused, with no inline error in the list", async () => {
    h.api.List.mockResolvedValue([info()]);
    h.api.Connect.mockRejectedValue(new Error("ssh: connect refused"));
    render(<Servers onTerminal={() => {}} />);
    fireEvent.click(await screen.findByRole("button", { name: "Connect" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.map((x) => x.text)).toEqual(["ssh: connect refused"]));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("toasts the error a server event carries once, not on every event", async () => {
    h.api.List.mockResolvedValue([]);
    render(<Servers onTerminal={() => {}} />);
    await act(async () => {});
    send({ id: "ee55ff66", state: "offline", errorCode: "test.unreachable", error: "no route to host", params: { host: "h" } });
    send({ id: "ee55ff66", state: "offline", errorCode: "test.unreachable", error: "no route to host", params: { host: "h" }, lastContact: "x" });
    expect(toasts.snapshot().visible).toMatchObject([{ kind: "error", text: "devbox: no route to host", count: 1 }]);
  });


  it("keeps the keyboard in the remove question and gives it back", async () => {
    h.api.List.mockResolvedValue([info()]);
    render(<Servers onTerminal={() => {}} openCounts={() => ({ terminals: 2, folders: 1 })} />);
    await screen.findByText("devbox");
    const from = screen.getByRole("button", { name: "Remove" });
    from.focus();
    fireEvent.click(from);
    const dialog = await screen.findByRole("alertdialog");
    fireEvent.keyDown(document.activeElement!, { key: "Tab" });
    expect(dialog.contains(document.activeElement)).toBe(true);
    (document.activeElement as HTMLElement).blur();
    fireEvent.keyDown(document.body, { key: "Escape" });
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(document.activeElement).toBe(from);
    expect(h.api.Remove).not.toHaveBeenCalled();
  });

  it("asks before removing, and Cancel keeps the server", async () => {
    h.api.List.mockResolvedValue([info()]);
    render(<Servers onTerminal={() => {}} openCounts={() => ({ terminals: 2, folders: 1 })} />);
    await screen.findByText("devbox");
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog.textContent).toContain("closes the 2 terminals and 1 folders");
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(screen.getByText("devbox")).toBeTruthy();
    expect(h.api.Remove).not.toHaveBeenCalled();
  });

  it("removes the server once the confirmation is accepted, and says its folders changed", async () => {
    h.api.List.mockResolvedValue([info()]);
    const onFoldersChanged = vi.fn();
    render(<Servers onTerminal={() => {}} onFoldersChanged={onFoldersChanged} />);
    await screen.findByText("devbox");
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Remove server" }));
    expect(await screen.findByText(/No servers yet/)).toBeTruthy();
    expect(h.api.Remove).toHaveBeenCalledWith("ab12cd34");
    expect(onFoldersChanged).toHaveBeenCalledTimes(1);
  });

  it("opens the add dialog when asked from elsewhere, and says it did once", async () => {
    const onAddOpened = vi.fn();
    render(<Servers onTerminal={() => {}} addRequest={1} onAddOpened={onAddOpened} />);
    expect(await screen.findByRole("dialog")).toBeTruthy();
    expect(onAddOpened).toHaveBeenCalledTimes(1);
  });

  it("adds a folder on a connected server and says the folders changed", async () => {
    h.api.List.mockResolvedValue([info({ state: "connected" })]);
    h.api.Browse.mockResolvedValue({ path: "/srv", dirs: ["app"] });
    h.api.AddFolder.mockResolvedValue("remote://ab12cd34/srv/app");
    const onFoldersChanged = vi.fn();
    render(<Servers onTerminal={() => {}} onFoldersChanged={onFoldersChanged} />);
    fireEvent.click(await screen.findByRole("button", { name: "Add a folder on devbox" }));
    fireEvent.click(await screen.findByRole("button", { name: "Add folder: app" }));
    await vi.waitFor(() => expect(onFoldersChanged).toHaveBeenCalledTimes(1));
    expect(h.api.AddFolder).toHaveBeenCalledWith("ab12cd34", "/srv/app");
  });

  it("renames a server through the bound call", async () => {
    h.api.List.mockResolvedValue([info()]);
    h.api.Rename.mockResolvedValue(undefined);
    render(<Servers onTerminal={() => {}} />);
    await screen.findByText("devbox");
    fireEvent.click(screen.getByRole("button", { name: "Rename" }));
    const field = await screen.findByLabelText("Rename");
    fireEvent.change(field, { target: { value: "build box" } });
    fireEvent.keyDown(field, { key: "Enter" });
    expect(h.api.Rename).toHaveBeenCalledWith("ab12cd34", "build box");
  });

  it("shows install progress for an installing event", async () => {
    h.api.List.mockResolvedValue([info()]);
    render(<Servers onTerminal={() => {}} />);
    await screen.findByText("devbox");
    send({ state: "connecting", step: "installing", progress: 0.4 });
    expect(await screen.findByText("Installing: 40%")).toBeTruthy();
    expect(screen.getByText("Installing orch on the server")).toBeTruthy();
  });

  it("shows Retry now, Stop and the last contact for a reconnecting event", async () => {
    h.api.List.mockResolvedValue([info()]);
    render(<Servers onTerminal={() => {}} />);
    await screen.findByText("devbox");
    send({ state: "reconnecting", lastContact: "2026-12-13T10:00:00Z" });
    fireEvent.click(await screen.findByRole("button", { name: "Retry now" }));
    expect(h.api.RetryNow).toHaveBeenCalledWith("ab12cd34");
    fireEvent.click(screen.getByRole("button", { name: "Stop" }));
    expect(h.api.StopRetrying).toHaveBeenCalledWith("ab12cd34");
    expect(screen.getByText(/^Last contact: /).textContent).not.toContain("Never");
  });

  it("shows the approve action for an approving event and opens its page in the system browser", async () => {
    h.api.List.mockResolvedValue([info()]);
    render(<Servers onTerminal={() => {}} />);
    await screen.findByText("devbox");
    send({ state: "connecting", step: "approving", url: "https://login.tailscale.com/a/abc" });
    fireEvent.click(await screen.findByRole("button", { name: "Open approval page" }));
    expect(h.openURL).toHaveBeenCalledWith("https://login.tailscale.com/a/abc");
  });

  it("opens a home terminal on a connected server", async () => {
    h.api.List.mockResolvedValue([info()]);
    h.openHome.mockResolvedValue("ab12cd34:t1");
    const onTerminal = vi.fn();
    render(<Servers onTerminal={onTerminal} />);
    await screen.findByText("devbox");
    expect(screen.queryByText("Open terminal")).toBeNull();
    send({ state: "connected" });
    fireEvent.click(await screen.findByText("Open terminal"));
    await vi.waitFor(() => expect(onTerminal).toHaveBeenCalled());
    expect(onTerminal.mock.calls[0][1]).toBe("ab12cd34:t1");
  });
});

describe("HostBadge", () => {
  it("reads This Mac for a local root", () => {
    render(<HostBadge root="/Users/me/app" servers={initialServers} />);
    expect(screen.getByText("This Mac")).toBeTruthy();
  });

  it("reads the server name and its state for a remote root", () => {
    render(<HostBadge root="remote://ab12cd34/home/me" servers={{ servers: [info({ state: "connected" })] }} />);
    expect(screen.getByText("devbox")).toBeTruthy();
    expect(screen.getByText("Connected")).toBeTruthy();
  });
});

// The folders this Mac added on a server are listed under it, each with a
// remove: the folder stays on the server, only this Mac stops listing it.
describe("a server's folders", () => {
  it("lists them under the server, offline too, and removes one through Servers.RemoveFolder", async () => {
    h.api.List.mockResolvedValue([info()]);
    h.api.RemoveFolder.mockResolvedValue(undefined);
    const onFoldersChanged = vi.fn();
    render(<Servers onTerminal={() => {}} onFoldersChanged={onFoldersChanged} folders={[{ server: "ab12cd34", path: "/srv/app" }, { server: "ee55ff66", path: "/srv/other" }]} />);
    expect(await screen.findByText("/srv/app")).toBeTruthy();
    expect(screen.queryByText("/srv/other")).toBeNull(); // another server's
    fireEvent.click(screen.getByRole("button", { name: "Remove /srv/app from this Mac's list for devbox" }));
    await vi.waitFor(() => expect(onFoldersChanged).toHaveBeenCalledTimes(1));
    expect(h.api.RemoveFolder).toHaveBeenCalledWith("remote://ab12cd34/srv/app");
  });
});
