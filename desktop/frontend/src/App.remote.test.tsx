// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The assembled window with a connected server: the folders this Mac added on
// it are listed under its name, one added through Settings > Servers appears
// without a reload, and opening one sends the window's calls to its qualified
// root. Every bound service is a stub: a call resolves to null unless the
// test gives it an answer (h.answers), and each call is recorded (h.calls).

const SID = "ab12cd34";
const ROOT = `remote://${SID}/srv/far`;

const h = vi.hoisted(() => {
  const calls: { service: string; method: string; args: unknown[] }[] = [];
  const answers: Record<string, (...args: unknown[]) => unknown> = {};
  const service = (name: string) =>
    new Proxy(
      {},
      {
        get: (_, method) => {
          if (typeof method !== "string" || method === "then") return undefined;
          return (...args: unknown[]) => {
            calls.push({ service: name, method, args });
            const answer = answers[`${name}.${method}`];
            return Promise.resolve(answer ? answer(...args) : null);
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
  Call: { ByName: (name: string, ...args: unknown[]) => (h.calls.push({ service: "Call", method: name, args }), Promise.resolve(null)) },
  Browser: { OpenURL: () => Promise.resolve() },
  Clipboard: { SetText: () => Promise.resolve(), Text: () => Promise.resolve("") },
}));

import App from "./App";

const server = { id: SID, name: "devbox", target: "me@devbox", state: "connected", step: "", progress: 0, lastContact: "", os: "linux", arch: "amd64", home: "/home/me" };
const farProject = { project_id: "far", project_name: "Far", root: "/srv/far", available: true, in_progress: 0, blocked: 0, done: 0 };

let saved: { server: string; path: string }[] = [];
const fetched: string[] = [];

beforeEach(() => {
  saved = [{ server: SID, path: "/srv/far" }];
  Object.assign(h.answers, {
    "Servers.List": () => [server],
    "Servers.Folders": () => [...saved],
    "Servers.Tabs": () => [],
    "Servers.Browse": () => ({ path: "/srv", dirs: ["far", "new"] }),
    "Servers.AddFolder": (id: unknown, path: unknown) => {
      saved.push({ server: id as string, path: path as string });
      return `remote://${id}${path}`;
    },
    "Projects.Prefs": () => ({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false, usageOff: [] }),
    "Files.Capabilities": () => ({ reveal: false, trash: false, apps: [] }),
    "ChatService.Saved": () => [],
    "ChatService.ConnectedAgents": () => [],
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      fetched.push(url);
      const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
      if (url === "/api/portfolio") return json({ projects: [], unavailable: [] });
      // The bridge qualifies the roots a server sends (remote/qualify.go).
      // A folder added on the server is in its portfolio from then on.
      if (url === `/r/${SID}/api/portfolio`)
        return json({
          projects: saved.map((f) => (f.path === "/srv/far" ? { ...farProject, root: ROOT } : { ...farProject, project_id: "new", project_name: "New", root: `remote://${SID}${f.path}` })),
          unavailable: [],
        });
      if (url === `/r/${SID}/p/far/api/tasks`) return json({ tasks: [] });
      return new Response("{}", { status: 404 });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  h.calls.length = 0;
  fetched.length = 0;
  for (const k of Object.keys(h.answers)) delete h.answers[k];
});

const callsOf = (service: string, method: string) => h.calls.filter((c) => c.service === service && c.method === method);

describe("App with a connected server", () => {
  it("lists the server's folder under its name, from the server's portfolio", async () => {
    render(<App />);
    const group = await screen.findByRole("group", { name: "devbox" });
    // The project's name comes from the server's portfolio, read through the bridge.
    expect(await within(group).findByRole("button", { name: "Far" })).toBeTruthy();
    expect(fetched).toContain(`/r/${SID}/api/portfolio`);
    // Home reads a remote project's figures through its server, never as a local one.
    await waitFor(() => expect(fetched).toContain(`/r/${SID}/p/far/api/now`));
    expect(fetched).not.toContain("/p/far/api/now");
    // No panel reads a remote project as a local one (the usage panel's quota is this Mac's).
    expect(fetched.filter((u) => u.startsWith("/p/far/"))).toEqual([]);
  });

  it("shows a folder added through Settings > Servers, with its project, without a reload", async () => {
    render(<App />);
    await screen.findByRole("group", { name: "devbox" });
    fireEvent.click(screen.getByRole("button", { name: /^Settings/ }));
    // The lazy page's import, not findBy's one second for it. This import only:
    // vi.dynamicImportSettled would wait for the editor App prefetches too.
    await act(async () => void (await import("./shell/Settings")));
    fireEvent.click(await screen.findByRole("button", { name: "Servers" }));
    fireEvent.click(await screen.findByText("Add a folder on devbox"));
    fireEvent.click(await screen.findByLabelText("Add folder: new"));
    expect(callsOf("Servers", "AddFolder")[0]?.args).toEqual([SID, "/srv/new"]);
    const group = screen.getByRole("group", { name: "devbox" });
    expect(await within(group).findByRole("button", { name: "New" })).toBeTruthy(); // the server's portfolio, read again
  });

  it("shows a folder added through the sidebar's Add project on the server, with its project, without a reload", async () => {
    render(<App />);
    await screen.findByRole("group", { name: "devbox" });
    fireEvent.click(screen.getByRole("button", { name: /^Add project/ }));
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Add to / }));
    fireEvent.click(await screen.findByRole("menuitemradio", { name: /devbox/ }));
    fireEvent.click(await screen.findByRole("menuitem", { name: /Browse folder/ }));
    fireEvent.click(await screen.findByLabelText("Add folder: new"));
    expect(callsOf("Servers", "AddFolder")[0]?.args).toEqual([SID, "/srv/new"]);
    const group = screen.getByRole("group", { name: "devbox" });
    expect(await within(group).findByRole("button", { name: "New" })).toBeTruthy();
  });

  it("opens the folder on its remote root: the file tree and a new conversation go to the server", async () => {
    render(<App />);
    const group = await screen.findByRole("group", { name: "devbox" });
    await act(async () => fireEvent.click(await within(group).findByRole("button", { name: "Far" })));
    await waitFor(() => expect(callsOf("Files", "List").some((c) => c.args[0] === ROOT)).toBe(true));
    expect(callsOf("Files", "List").every((c) => c.args[0] === ROOT)).toBe(true);

    fireEvent.click(within(group).getAllByRole("button", { name: "New conversation here" })[0]);
    await waitFor(() => expect(callsOf("ChatService", "ConnectedAgents").some((c) => c.args[0] === ROOT)).toBe(true));
    // The new conversation's folder is the server's, named with its server.
    const folder = screen.getByRole("combobox", { name: "Folder" }) as HTMLSelectElement;
    expect(folder.value).toBe(ROOT);
    expect(folder.selectedOptions[0].textContent).toBe("devbox: Far");
  });
});

// The same repo cloned on this Mac and on a server shares its project id
// (orch defaults it to the folder's name): a task tab is keyed by the
// project's root, so each opens its own task, both can be open at once, and
// the remote one's steering goes to its server.
describe("a local and a remote project sharing an id", () => {
  const posts: string[] = [];
  const task = (title: string) => ({ id: "T1", title, status: "in-progress", description: "", model: "", phase: 1, files: [], dependencies: [], last_updated: "" });
  beforeEach(() => {
    posts.length = 0;
    h.answers["Files.Worktrees"] = () => ({ worktrees: [], truncated: false });
    h.answers["Git.TaskSource"] = () => new Promise(() => {});
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        fetched.push(url);
        if (init?.method && init.method !== "GET") posts.push(`${init.method} ${url}`);
        const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
        if (url === "/api/portfolio") return json({ projects: [{ ...farProject, in_progress: 1, root: "/Users/me/far" }], unavailable: [] });
        if (url === "/p/far/api/tasks") return json({ tasks: [task("Local task")] });
        if (url === `/r/${SID}/api/portfolio`) return json({ projects: [{ ...farProject, in_progress: 1, root: ROOT }], unavailable: [] });
        if (url === `/r/${SID}/p/far/api/tasks`) return json({ tasks: [task("Remote task")] });
        return new Response("{}", { status: 404 });
      }),
    );
  });

  // Tasks first: on a folder's tasks, picking a folder shows its tasks (on a
  // task tab the folder in use stays the task's).
  const openTask = async (folder: HTMLElement, title: string) => {
    fireEvent.click(screen.getByRole("button", { name: "Tasks" }));
    // the folder's project row folds it; its checkout row picks it
    fireEvent.click(folder.closest("div.mb-1")!.querySelector<HTMLElement>('[data-row^="checkout:"] button:not([data-row-toggle])')!);
    fireEvent.click(await screen.findByText(title));
  };

  it("opens each one's task in its own tab, and steers the remote one through its server", async () => {
    render(<App />);
    const group = await screen.findByRole("group", { name: "devbox" });
    const remote = await within(group).findByRole("button", { name: "Far" });
    const sidebar = group.closest("aside")!;
    await waitFor(() => expect(within(sidebar).getAllByRole("button", { name: "Far" })).toHaveLength(2));
    const local = within(sidebar).getAllByRole("button", { name: "Far" }).find((b) => !group.contains(b))!;

    await openTask(remote, "Remote task");
    expect(await screen.findByText("T1 Remote task")).toBeTruthy(); // the tab's title
    fireEvent.click(screen.getByRole("button", { name: "Stop and hold" }));
    await waitFor(() => expect(posts).toHaveLength(1));
    expect(posts[0]).toBe(`POST /r/${SID}/p/far/api/task/T1/stop`);

    await openTask(local, "Local task");
    expect(await screen.findByText("T1 Local task")).toBeTruthy();
    expect(screen.getByText("T1 Remote task")).toBeTruthy(); // both tabs are open
  });
});
