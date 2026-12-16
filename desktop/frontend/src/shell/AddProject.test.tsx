// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ServerInfo } from "../servers";

const h = vi.hoisted(() => ({
  projects: { Clone: vi.fn(), CreateNew: vi.fn(), ChooseFolder: vi.fn() },
  servers: { Connect: vi.fn(), Browse: vi.fn(), AddFolder: vi.fn() },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers }));

import { AddProjectContext, AddProjectFlow, AddProjectMenu, RepoDialog, type AddProjectCtx } from "./AddProject";
import { saveParent, saveTarget } from "../addProject";
import { toasts } from "../toasts";

const srv = (id: string, name: string, state = "connected", home = "/home/dev"): ServerInfo => ({ id, name, target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home });

// A binding call that answers when the test says, with the cancel Wails'
// CancellablePromise has: cancelling rejects it, as the Go side's ctx does.
function pending<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const p = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  }) as Promise<T> & { cancel: ReturnType<typeof vi.fn> };
  p.cancel = vi.fn(() => reject(new Error("cancelled")));
  return { p, resolve, reject };
}

beforeEach(() => {
  localStorage.clear();
  h.servers.Connect.mockResolvedValue(undefined);
  h.servers.Browse.mockResolvedValue({ path: "/home/dev", dirs: ["src", "work"] });
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
});

function menu(servers: ServerInfo[] = [], over: Partial<AddProjectCtx> = {}) {
  const ctx: AddProjectCtx = { servers, onPick: vi.fn(), request: 0, onOpened: vi.fn(), added: 0, ...over };
  const view = render(
    <AddProjectContext.Provider value={ctx}>
      <AddProjectMenu listen />
    </AddProjectContext.Provider>,
  );
  return { ctx, ...view };
}

const openMenu = () => fireEvent.click(screen.getByRole("button", { name: "Add project (⌘O)" }));
const item = (name: string) => within(screen.getByRole("menu", { name: "Add project" })).getByRole("menuitem", { name });

describe("AddProjectMenu", () => {
  it("offers the three ways on this Mac, Browse first and focused for ↵", () => {
    const { ctx } = menu();
    openMenu();
    expect(screen.getByRole("menuitem", { name: "Add to This Mac" })).toBeTruthy();
    const browse = item("Browse folder…");
    expect(document.activeElement).toBe(browse);
    fireEvent.click(browse);
    expect(ctx.onPick).toHaveBeenCalledWith({ action: "browse", target: "" });
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it.each([
    ["Clone from URL…", "clone"],
    ["Create new project…", "create"],
  ])("%s picks %s on the target", (name, action) => {
    const { ctx } = menu();
    openMenu();
    fireEvent.click(item(name));
    expect(ctx.onPick).toHaveBeenCalledWith({ action, target: "" });
  });

  it("lists this Mac and every saved server with its state, and adds to the one chosen, remembered", () => {
    const servers = [srv("ab12cd34", "devbox"), srv("ef56ab78", "gpu box", "offline")];
    const { ctx } = menu(servers);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: "Add to This Mac" }));
    const targets = screen.getByRole("menu", { name: "Where to add the project" });
    const radios = within(targets).getAllByRole("menuitemradio");
    expect(radios.map((r) => [r.textContent, r.getAttribute("aria-checked")])).toEqual([
      ["This Mac", "true"],
      ["devboxConnected", "false"],
      ["gpu boxOffline", "false"],
    ]);
    fireEvent.click(radios[1]);
    expect(screen.queryByRole("menu", { name: "Where to add the project" })).toBeNull();
    fireEvent.click(item("Clone from URL…"));
    expect(ctx.onPick).toHaveBeenCalledWith({ action: "clone", target: "ab12cd34" });
    expect(h.servers.Connect).not.toHaveBeenCalled();

    // Next time the menu starts on it.
    cleanup();
    menu(servers);
    openMenu();
    expect(screen.getByRole("menuitem", { name: "Add to devbox" })).toBeTruthy();
  });

  it("connects an offline server when it is chosen, and waits for it with the actions disabled", () => {
    const off = [srv("ab12cd34", "devbox", "offline")];
    const { ctx, rerender } = menu(off);
    openMenu();
    fireEvent.click(screen.getByRole("menuitem", { name: "Add to This Mac" }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /devbox/ }));
    expect(h.servers.Connect).toHaveBeenCalledWith("ab12cd34");
    expect(screen.getByRole("status").textContent).toContain("devbox is offline");
    expect((item("Browse folder…") as HTMLButtonElement).disabled).toBe(true);
    expect((item("Clone from URL…") as HTMLButtonElement).disabled).toBe(true);

    const show = (state: string) =>
      rerender(
        <AddProjectContext.Provider value={{ ...ctx, servers: [srv("ab12cd34", "devbox", state)] }}>
          <AddProjectMenu listen />
        </AddProjectContext.Provider>,
      );
    show("connecting");
    expect(screen.getByRole("status").textContent).toContain("Connecting to devbox");
    show("connected");
    expect(screen.queryByRole("status")).toBeNull();
    fireEvent.click(item("Browse folder…"));
    expect(ctx.onPick).toHaveBeenCalledWith({ action: "browse", target: "ab12cd34" });
  });

  it("offers Connect again for an offline server it starts on", () => {
    saveTarget("ab12cd34");
    menu([srv("ab12cd34", "devbox", "offline")]);
    openMenu();
    fireEvent.click(within(screen.getByRole("status")).getByRole("button", { name: "Connect" }));
    expect(h.servers.Connect).toHaveBeenCalledWith("ab12cd34");
  });

  it("starts on this Mac when the remembered server was removed", () => {
    saveTarget("gone0000");
    const { ctx } = menu([srv("ab12cd34", "devbox")]);
    openMenu();
    fireEvent.click(item("Create new project…"));
    expect(ctx.onPick).toHaveBeenCalledWith({ action: "create", target: "" });
  });

  it("opens on ⌘O's request and says so", () => {
    const { ctx } = menu([], { request: 1 });
    expect(screen.getByRole("menu", { name: "Add project" })).toBeTruthy();
    expect(ctx.onOpened).toHaveBeenCalled();
  });

  it("moves with the arrows and closes with Esc", () => {
    menu();
    openMenu();
    const m = screen.getByRole("menu", { name: "Add project" });
    fireEvent.keyDown(m, { key: "ArrowDown" });
    expect(document.activeElement).toBe(item("Clone from URL…"));
    fireEvent.keyDown(m, { key: "Escape" });
    expect(screen.queryByRole("menu")).toBeNull();
  });
});

function clone(target = "", servers: ServerInfo[] = []) {
  const onDone = vi.fn();
  const onClose = vi.fn();
  render(<RepoDialog mode="clone" target={target} servers={servers} onClose={onClose} onDone={onDone} />);
  return { onDone, onClose };
}

const urlField = () => screen.getByLabelText("Git URL") as HTMLInputElement;
const nameField = () => screen.getByLabelText("Folder name") as HTMLInputElement;
const parentField = () => screen.getByLabelText("Create it in") as HTMLInputElement;
const type = (el: HTMLElement, value: string) => fireEvent.change(el, { target: { value } });

describe("Clone from URL", () => {
  it("takes the folder name from the URL until it is typed", () => {
    clone();
    type(urlField(), "git@github.com:owner/app.git");
    expect(nameField().value).toBe("app");
    type(urlField(), "https://github.com/owner/tool");
    expect(nameField().value).toBe("tool");
    type(nameField(), "mine");
    type(urlField(), "https://github.com/owner/other.git");
    expect(nameField().value).toBe("mine");
  });

  it("says under the field that a URL cannot be cloned, and sends nothing", () => {
    saveParent("", "/Users/me/code");
    clone();
    type(urlField(), "http://host/r.git");
    expect(screen.queryByRole("alert")).toBeNull(); // not while typing
    fireEvent.blur(urlField());
    expect(screen.getByRole("alert").textContent).toContain("not a git URL orch can clone");
    expect(urlField().getAttribute("aria-invalid")).toBe("true");
    fireEvent.click(screen.getByRole("button", { name: "Clone" }));
    expect(h.projects.Clone).not.toHaveBeenCalled();
    type(urlField(), "https://host/r.git");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("asks for the URL and the folder on send", () => {
    clone();
    fireEvent.click(screen.getByRole("button", { name: "Clone" }));
    expect(screen.getAllByRole("alert").map((a) => a.textContent)).toEqual(["Type the URL of a git repository.", "Choose the folder to create it in."]);
    expect(h.projects.Clone).not.toHaveBeenCalled();
  });

  it("clones on this Mac into the folder chosen, busy meanwhile, then hands the new root on", async () => {
    const call = pending<string>();
    h.projects.Clone.mockReturnValue(call.p);
    h.projects.ChooseFolder.mockResolvedValue("/Users/me/code");
    const { onDone } = clone();
    type(urlField(), "git@github.com:owner/app.git");
    fireEvent.click(screen.getByRole("button", { name: "Choose…" }));
    await vi.waitFor(() => expect(parentField().value).toBe("/Users/me/code"));
    fireEvent.click(screen.getByRole("button", { name: "Clone" }));

    expect(h.projects.Clone).toHaveBeenCalledWith("", "/Users/me/code", "app", "git@github.com:owner/app.git");
    const busy = screen.getByRole("button", { name: "Cloning…" }) as HTMLButtonElement;
    expect(busy.disabled).toBe(true);
    expect(urlField().disabled).toBe(true);
    expect(screen.getByRole("status").textContent).toContain("git is cloning");

    await act(async () => call.resolve("/Users/me/code/app"));
    expect(onDone).toHaveBeenCalledWith({ root: "/Users/me/code/app", name: "app", init: false });
    // The folder is remembered for the next one.
    cleanup();
    clone();
    expect(parentField().value).toBe("/Users/me/code");
  });

  it("Cancel stops a clone that is running and gives the form back, with no toast", async () => {
    const call = pending<string>();
    h.projects.Clone.mockReturnValue(call.p);
    saveParent("", "/Users/me/code");
    const { onDone, onClose } = clone();
    type(urlField(), "https://github.com/owner/big.git");
    fireEvent.click(screen.getByRole("button", { name: "Clone" }));
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Cancel" })));
    expect(call.p.cancel).toHaveBeenCalled();
    expect((screen.getByRole("button", { name: "Clone" }) as HTMLButtonElement).disabled).toBe(false);
    expect(onDone).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
    expect(toasts.snapshot().visible).toEqual([]);
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onClose).toHaveBeenCalled();
  });

  it("toasts a clone that failed for want of credentials, and stays open", async () => {
    h.projects.Clone.mockRejectedValue({ message: "cloning x needs credentials", cause: { code: "git.clone_auth", params: { url: "https://github.com/o/private.git" } } });
    saveParent("", "/Users/me/code");
    const { onDone } = clone();
    type(urlField(), "https://github.com/o/private.git");
    fireEvent.click(screen.getByRole("button", { name: "Clone" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible).toMatchObject([{ kind: "error", code: "git.clone_auth" }]));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(onDone).not.toHaveBeenCalled();
    expect((screen.getByRole("button", { name: "Clone" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("says a refusal about a field under that field, not as a toast", async () => {
    h.projects.Clone.mockRejectedValue({ message: "exists", cause: { code: "project.exists", params: { path: "/Users/me/code/app" } } });
    saveParent("", "/Users/me/code");
    clone();
    type(urlField(), "https://github.com/o/app.git");
    fireEvent.click(screen.getByRole("button", { name: "Clone" }));
    expect((await screen.findByRole("alert")).textContent).toContain("/Users/me/code/app already exists");
    expect(nameField().getAttribute("aria-invalid")).toBe("true");
    expect(toasts.snapshot().visible).toEqual([]);
  });

  it("on a server, starts at its home and picks the folder with the server's browser", async () => {
    h.projects.Clone.mockResolvedValue("remote://ab12cd34/home/dev/work/app");
    const { onDone } = clone("ab12cd34", [srv("ab12cd34", "devbox")]);
    expect(screen.getByText(/On devbox/)).toBeTruthy();
    expect(parentField().value).toBe("/home/dev");
    fireEvent.click(screen.getByRole("button", { name: "Choose…" }));
    fireEvent.click(await screen.findByRole("button", { name: "Choose: work" }));
    expect(h.servers.AddFolder).not.toHaveBeenCalled();
    expect(parentField().value).toBe("/home/dev/work");
    type(urlField(), "git@github.com:o/app.git");
    fireEvent.click(screen.getByRole("button", { name: "Clone" }));
    await vi.waitFor(() => expect(onDone).toHaveBeenCalledWith({ root: "remote://ab12cd34/home/dev/work/app", name: "app", init: false }));
    expect(h.projects.Clone).toHaveBeenCalledWith("ab12cd34", "/home/dev/work", "app", "git@github.com:o/app.git");
    expect(h.projects.ChooseFolder).not.toHaveBeenCalled();
  });
});

describe("Create new project", () => {
  function create(target = "") {
    const onDone = vi.fn();
    render(<RepoDialog mode="create" target={target} servers={[srv("ab12cd34", "devbox")]} onClose={() => {}} onDone={onDone} />);
    return onDone;
  }

  it("creates the folder and offers orch's setup by default", async () => {
    h.projects.CreateNew.mockResolvedValue("/Users/me/code/new-app");
    saveParent("", "/Users/me/code");
    const onDone = create();
    type(nameField(), "new-app");
    expect((screen.getByLabelText(/Set up orch in it/) as HTMLInputElement).checked).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await vi.waitFor(() => expect(onDone).toHaveBeenCalledWith({ root: "/Users/me/code/new-app", name: "new-app", init: true }));
    expect(h.projects.CreateNew).toHaveBeenCalledWith("", "/Users/me/code", "new-app");
  });

  it("leaves the setup out when unticked, on a server", async () => {
    h.projects.CreateNew.mockResolvedValue("remote://ab12cd34/home/dev/svc");
    const onDone = create("ab12cd34");
    type(nameField(), "svc");
    fireEvent.click(screen.getByLabelText(/Set up orch in it/));
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await vi.waitFor(() => expect(onDone).toHaveBeenCalledWith({ root: "remote://ab12cd34/home/dev/svc", name: "svc", init: false }));
    expect(h.projects.CreateNew).toHaveBeenCalledWith("ab12cd34", "/home/dev", "svc");
  });

  it("refuses a name the Go side would refuse, under the field", () => {
    saveParent("", "/Users/me/code");
    create();
    type(nameField(), ".hidden");
    fireEvent.blur(nameField());
    expect(screen.getByRole("alert").textContent).toContain("not starting with a dot");
    type(parentField(), "code");
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    expect(screen.getAllByRole("alert").map((a) => a.textContent)).toContain("Type the full path of a folder, starting with /.");
    expect(h.projects.CreateNew).not.toHaveBeenCalled();
  });
});

describe("AddProjectFlow", () => {
  it("browses a server's folders and hands the added root on", async () => {
    h.servers.AddFolder.mockResolvedValue("remote://ab12cd34/home/dev/src");
    const onAdded = vi.fn();
    const onClose = vi.fn();
    render(<AddProjectFlow choice={{ action: "browse", target: "ab12cd34" }} servers={[srv("ab12cd34", "devbox")]} onClose={onClose} onAdded={onAdded} />);
    fireEvent.click(await screen.findByRole("button", { name: "Add folder: src" }));
    await vi.waitFor(() => expect(onAdded).toHaveBeenCalledWith("remote://ab12cd34/home/dev/src"));
    expect(h.servers.AddFolder).toHaveBeenCalledWith("ab12cd34", "/home/dev/src");
  });

  it("hands a clone's root on with what it was", async () => {
    h.projects.Clone.mockResolvedValue("/Users/me/code/app");
    saveParent("", "/Users/me/code");
    const onAdded = vi.fn();
    render(<AddProjectFlow choice={{ action: "clone", target: "" }} servers={[]} onClose={() => {}} onAdded={onAdded} />);
    type(urlField(), "https://github.com/o/app.git");
    fireEvent.click(screen.getByRole("button", { name: "Clone" }));
    await vi.waitFor(() => expect(onAdded).toHaveBeenCalledWith("/Users/me/code/app", { root: "/Users/me/code/app", name: "app", init: false, action: "clone" }));
  });
});
