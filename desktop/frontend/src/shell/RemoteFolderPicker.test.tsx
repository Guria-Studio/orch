// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ api: { Browse: vi.fn(), AddFolder: vi.fn() } }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Servers: h.api }));

import { RemoteFolderPicker } from "./RemoteFolderPicker";
import { toasts } from "../toasts";

const server = { id: "ab12cd34", name: "devbox", target: "me@devbox" };

beforeEach(() => {
  h.api.Browse.mockResolvedValue({ path: "/srv", dirs: ["app", "logs"] });
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

describe("RemoteFolderPicker", () => {
  it("lists the directories of the server's home", async () => {
    render(<RemoteFolderPicker server={server} onClose={() => {}} />);
    expect(await screen.findByRole("button", { name: "app" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "logs" })).toBeTruthy();
    expect(h.api.Browse).toHaveBeenCalledWith("ab12cd34", "");
  });

  it("adds the chosen folder and closes", async () => {
    h.api.AddFolder.mockResolvedValue("remote://ab12cd34/srv/app");
    const onClose = vi.fn();
    const onAdded = vi.fn();
    render(<RemoteFolderPicker server={server} onAdded={onAdded} onClose={onClose} />);
    fireEvent.click(await screen.findByRole("button", { name: "Add folder: app" }));
    await vi.waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(h.api.AddFolder).toHaveBeenCalledWith("ab12cd34", "/srv/app");
    expect(onAdded).toHaveBeenCalledWith("remote://ab12cd34/srv/app");
  });

  it("shows a refusal as its coded text and stays open", async () => {
    h.api.AddFolder.mockRejectedValue({ message: "no", cause: { code: "remote.not_a_folder", params: { path: "/nope" } } });
    const onClose = vi.fn();
    render(<RemoteFolderPicker server={server} onClose={onClose} />);
    await screen.findByRole("button", { name: "app" });
    fireEvent.change(screen.getByLabelText("Path on the server"), { target: { value: "/nope" } });
    fireEvent.click(screen.getByRole("button", { name: "Add folder" }));
    expect((await screen.findByRole("alert")).textContent).not.toBe("");
    expect(h.api.AddFolder).toHaveBeenCalledWith("ab12cd34", "/nope");
    expect(onClose).not.toHaveBeenCalled();
  });

  it("says a folder too broad to add (/, home) under the path, with the hint to add one inside it", async () => {
    h.api.AddFolder.mockRejectedValue({ message: "too broad", cause: { code: "remote.folder_too_broad", params: { path: "/" } } });
    const onClose = vi.fn();
    render(<RemoteFolderPicker server={server} onClose={onClose} />);
    await screen.findByRole("button", { name: "app" });
    fireEvent.change(screen.getByLabelText("Path on the server"), { target: { value: "/" } });
    fireEvent.click(screen.getByRole("button", { name: "Add folder" }));
    const alert = (await screen.findByRole("alert")).textContent ?? "";
    expect(alert).toContain("/ covers too much of the server");
    expect(alert).toContain("project folder inside it");
    expect(toasts.snapshot().visible).toEqual([]);
    expect(onClose).not.toHaveBeenCalled();
  });

  it("toasts an add that fails for a reason other than the path, with no field error", async () => {
    h.api.AddFolder.mockRejectedValue({ message: "the server went away", cause: { code: "test.gone", params: null } });
    const onClose = vi.fn();
    render(<RemoteFolderPicker server={server} onClose={onClose} />);
    fireEvent.click(await screen.findByRole("button", { name: "Add folder: app" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible).toMatchObject([{ kind: "error", code: "test.gone" }]));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("toasts a listing that fails", async () => {
    h.api.Browse.mockRejectedValue(new Error("permission denied"));
    render(<RemoteFolderPicker server={server} onClose={() => {}} />);
    await vi.waitFor(() => expect(toasts.snapshot().visible.map((x) => x.text)).toEqual(["permission denied"]));
  });

  it("refuses a relative typed path without calling AddFolder", async () => {

    render(<RemoteFolderPicker server={server} onClose={() => {}} />);
    await screen.findByRole("button", { name: "app" });
    fireEvent.change(screen.getByLabelText("Path on the server"), { target: { value: "srv/app" } });
    fireEvent.click(screen.getByRole("button", { name: "Add folder" }));
    expect((await screen.findByRole("alert")).textContent).toContain("starts with /");
    expect(h.api.AddFolder).not.toHaveBeenCalled();
  });

  it("with onPick, chooses the folder listed, a row or a typed path, and adds none", async () => {
    const onPick = vi.fn();
    const onClose = vi.fn();
    render(<RemoteFolderPicker server={server} onPick={onPick} onClose={onClose} />);
    expect(screen.getByRole("heading").textContent).toBe("Choose a folder on devbox");
    await screen.findByRole("button", { name: "app" });
    fireEvent.click(screen.getByRole("button", { name: "Choose this folder" }));
    fireEvent.click(screen.getByRole("button", { name: "Choose: logs" }));
    fireEvent.change(screen.getByLabelText("Path on the server"), { target: { value: "/opt/x" } });
    fireEvent.click(screen.getByRole("button", { name: "Choose" }));
    expect(onPick.mock.calls).toEqual([["/srv"], ["/srv/logs"], ["/opt/x"]]);
    expect(onClose).toHaveBeenCalledTimes(3);
    expect(h.api.AddFolder).not.toHaveBeenCalled();
  });
});
