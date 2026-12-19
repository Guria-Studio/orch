// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Workspace } from "../api";
import type { Conversation } from "../chat";
import type { ServerInfo } from "../servers";
import type { FolderOverview } from "../models";
import { emptyOverviews, type Overviews } from "../sidebarSnapshot";
import { Sidebar, type View } from "./Sidebar";

// The children that talk to the Go side are out of this test's way.
vi.mock("./Usage", () => ({ Usage: () => null }));
vi.mock("./Shares", () => ({ ShareBadge: () => null }));
// The folded hosts' storage is F13.2's; the tree calls its writer on each fold.
const writeFoldedHosts = vi.hoisted(() => vi.fn());
vi.mock("../hostFold", () => ({ readFoldedHosts: () => new Set<string>(), writeFoldedHosts }));

// Each test starts without the last-known model an earlier one saved: an offline server shows those rows.
beforeEach(() => localStorage.clear());
afterEach(cleanup);

const srv = (id: string, name: string, state = "offline"): ServerInfo => ({ id, name, target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });

type Extra = { overviews?: Overviews; query?: string; workspaces?: Workspace[]; conversations?: Conversation[]; onNewConversation?: (root: string) => void; onInitOrch?: (root: string) => void; view?: View; onView?: (v: View) => void };

// A project's checkout row, by its key: a folder with no overview has no
// branch to read it by.
const checkout = (root: string) => document.querySelector<HTMLElement>(`[data-row="checkout:${root}"]`) as HTMLElement;
const open = (root: string) => within(checkout(root)).getAllByRole("button")[1];
const unfold = (root: string) => fireEvent.click(checkout(root).querySelector("[data-row-toggle]") as HTMLElement);

function mount(onWorkspace: (root: string) => void, servers = [srv("ab12cd34", "build box"), srv("ef56ab78", "gpu box")], onConnectServer?: (id: string) => void, extra: Extra = {}) {
  const noop = () => {};
  return render(
    <Sidebar
      width={240}
      onResize={noop}
      workspaces={extra.workspaces ?? [{ root: "/Users/me/app", name: "app", project: null }]}
      activeRoot=""
      remoteFolders={[{ server: "ab12cd34", path: "/srv/app" }, { server: "ef56ab78", path: "/srv/app" }]}
      servers={servers}
      onConnectServer={onConnectServer}
      overviews={extra.overviews ?? emptyOverviews()}
      projects={[]}
      conversations={extra.conversations ?? []}
      chatId=""
      view={extra.view ?? "home"}
      query={extra.query ?? ""}
      searchRef={createRef<HTMLInputElement>()}
      onQuery={noop}
      onView={extra.onView ?? noop}
      onConversation={noop}
      onWorkspace={onWorkspace}
      onInitOrch={extra.onInitOrch ?? noop}
      onOpenWorktree={noop}
      onOpenTerminal={noop}
      onNewConversation={extra.onNewConversation ?? noop}
      onToggle={noop}
    />,
  );
}

describe("Sidebar remote folders", () => {
  it("shows a remote folder under its server's name, even offline, and opens its qualified root", () => {
    const onWorkspace = vi.fn();
    mount(onWorkspace);
    const group = screen.getByRole("group", { name: "build box" });
    expect(within(group).getByRole("button", { name: "app" })).toBeTruthy();
    fireEvent.click(open("remote://ab12cd34/srv/app"));
    expect(onWorkspace).toHaveBeenCalledWith("remote://ab12cd34/srv/app");
  });

  it("keeps the same path on two servers as two entries", () => {
    const onWorkspace = vi.fn();
    mount(onWorkspace);
    expect(within(screen.getByRole("group", { name: "gpu box" })).getByRole("button", { name: "app" })).toBeTruthy();
    fireEvent.click(open("remote://ef56ab78/srv/app"));
    expect(onWorkspace).toHaveBeenCalledWith("remote://ef56ab78/srv/app");
  });

  // A folder on a server works as a local one: its conversations are listed
  // under it, a new one starts on its root, and an orch project there shows
  // under its server by its project name, never in the local list.
  it("lists a remote folder's conversations and starts one on its qualified root", () => {
    const onNewConversation = vi.fn();
    const chat = { id: "ab12cd34:c1", projectId: "remote://ab12cd34/srv/app", root: "remote://ab12cd34/srv/app", title: "Fix the build", items: [], busy: false } as unknown as Conversation;
    mount(() => {}, undefined, undefined, { conversations: [chat], onNewConversation });
    unfold("remote://ab12cd34/srv/app"); // the checkout row's chevron lists its conversations
    const group = screen.getByRole("group", { name: "build box" });
    expect(within(group).getByText("Fix the build")).toBeTruthy();
    expect(within(screen.getByRole("group", { name: "gpu box" })).queryByText("Fix the build")).toBeNull();
    fireEvent.click(within(group).getByRole("button", { name: "New conversation here" }));
    expect(onNewConversation).toHaveBeenCalledWith("remote://ab12cd34/srv/app");
  });

  it("shows a remote orch project under its server, by its name, and offers orch init on a plain one", () => {
    const onInitOrch = vi.fn();
    const project = { project_id: "api", project_name: "API", root: "remote://ab12cd34/srv/app", server: "ab12cd34", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] };
    const workspaces: Workspace[] = [
      { root: "/Users/me/app", name: "app", project: null },
      { root: "remote://ab12cd34/srv/app", name: "API", project },
      { root: "remote://ef56ab78/srv/app", name: "app", project: null, reason: "no tasks.json — not an orch project" },
    ];
    // Connected: an offline server's folders carry the remote.offline warning, which hides the setup action.
    mount(() => {}, [srv("ab12cd34", "build box", "connected"), srv("ef56ab78", "gpu box", "connected")], undefined, { workspaces, onInitOrch });
    expect(within(screen.getByRole("group", { name: "build box" })).getByRole("button", { name: "API" })).toBeTruthy();
    expect(screen.getAllByRole("button", { name: "API" })).toHaveLength(1); // not in the local list too
    fireEvent.click(within(screen.getByRole("group", { name: "gpu box" })).getByRole("button", { name: /Set up orch/ }));
    expect(onInitOrch).toHaveBeenCalledWith("remote://ef56ab78/srv/app");
  });
});

describe("Sidebar host status", () => {
  it("offers Connect from an offline server's status dot", () => {
    const onConnect = vi.fn();
    mount(() => {}, undefined, onConnect);
    const group = screen.getByRole("group", { name: "build box" });
    expect(within(group).queryByRole("button", { name: "Connect to build box" })).toBeNull();
    fireEvent.click(within(group).getByRole("button", { name: "build box: Offline" }));
    fireEvent.click(within(group).getByRole("button", { name: "Connect to build box" }));
    expect(onConnect).toHaveBeenCalledWith("ab12cd34");
    expect(within(group).queryByRole("button", { name: "Connect to build box" })).toBeNull();
  });

  it("only says the state of a connected or connecting server, with nothing to click", () => {
    mount(() => {}, [srv("ab12cd34", "build box", "connected"), srv("ef56ab78", "gpu box", "reconnecting")], vi.fn());
    expect(within(screen.getByRole("group", { name: "build box" })).getByRole("img", { name: "build box: Connected" })).toBeTruthy();
    expect(within(screen.getByRole("group", { name: "gpu box" })).getByRole("img", { name: "gpu box: Reconnecting" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /: (Connected|Reconnecting)$/ })).toBeNull();
  });

  it("has no server management of its own any more", () => {
    mount(() => {});
    expect(screen.queryByRole("region", { name: "Servers" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Add server" })).toBeNull();
  });
});


describe("Sidebar navigation", () => {
  // The views live on the rail now (shell/Rail.tsx); the panel keeps folders.
  it("the body has no Tasks, Quality, Agents or Skills item", () => {
    mount(() => {});
    for (const name of ["Tasks", "Quality", "Agents", "Skills"]) expect(screen.queryByRole("button", { name })).toBeNull();
  });

  it("the footer has no Settings button", () => {
    mount(() => {});
    expect(screen.queryByRole("button", { name: /^Settings/ })).toBeNull();
  });

  it("the agents panel row is a button under the search box", () => {
    const onView = vi.fn();
    mount(() => {}, undefined, undefined, { onView });
    const search = screen.getByRole("textbox", { name: "Search projects, chats, branches" });
    const row = within(screen.getByRole("navigation")).getByRole("button");
    expect(search.compareDocumentPosition(row) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    fireEvent.click(row);
    expect(onView).toHaveBeenCalledWith("agents");
  });
});

describe("Sidebar search", () => {
  const project = { project_id: "p", project_name: "app", root: "/Users/me/app", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] };
  const workspaces: Workspace[] = [
    { root: "/Users/me/app", name: "app", project },
    { root: "/Users/me/api", name: "api", project: null },
  ];
  const overviews = (): Overviews => ({
    ...emptyOverviews(),
    byRoot: new Map([
      [
        "/Users/me/app",
        {
          root: "/Users/me/app",
          orch: true,
          truncated: false,
          worktrees: [
            { taskId: "F1.T1", root: "/wt/f1", branch: "orch/F1.T1", legacy: false, headAt: "" },
            { taskId: "F2.T9", root: "/wt/f2", branch: "feat/login", legacy: false, headAt: "" },
          ],
        } as unknown as FolderOverview,
      ],
    ]),
  });
  const run = (query: string) => mount(() => {}, undefined, undefined, { workspaces, overviews: overviews(), query });

  // The worktree rows under a project come with F14; until then a branch or a
  // task id still finds its project, shown folded to its checkout row.
  it("typing a branch or a task id shows its project and no other", () => {
    for (const q of ["login", "f1.t1"]) {
      run(q);
      expect(screen.getByRole("button", { name: "app" })).toBeTruthy();
      expect(screen.queryByRole("button", { name: "api" })).toBeNull();
      cleanup();
    }
  });

  it("typing a project's name shows only that project", () => {
    run("api");
    expect(screen.getByRole("button", { name: "api" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "app" })).toBeNull();
  });

  it("a string nothing matches shows no folder", () => {
    run("zzz-nothing");
    expect(screen.queryByRole("button", { name: "app" })).toBeNull();
    expect(screen.queryByRole("button", { name: "api" })).toBeNull();
    expect(screen.queryByRole("group")).toBeNull(); // a host with no hit has no group
  });

});

describe("Sidebar project tree", () => {
  const root = "/Users/me/app";
  const overviews = (): Overviews => ({
    ...emptyOverviews(),
    byRoot: new Map([[root, { root, orch: false, truncated: false, worktrees: [], checkout: { branch: "develop", repo: true, worktree: false }, prs: { state: "ok" } } as unknown as FolderOverview]]),
  });

  it("renders a This Mac group with the project and a row reading its branch", () => {
    mount(() => {}, undefined, undefined, { overviews: overviews() });
    const group = screen.getByRole("group", { name: "This Mac" });
    expect(within(group).getByRole("button", { name: "app" })).toBeTruthy();
    expect(within(group).getByText("develop")).toBeTruthy();
  });

  it("opens the project's root from its checkout row", () => {
    const onWorkspace = vi.fn();
    mount(onWorkspace, undefined, undefined, { overviews: overviews() });
    fireEvent.click(screen.getByText("develop"));
    expect(onWorkspace).toHaveBeenCalledWith(root);
  });

  it("folding a host hides its projects and saves the fold", () => {
    mount(() => {}, undefined, undefined, { overviews: overviews() });
    const local = () => screen.getByRole("group", { name: "This Mac" });
    fireEvent.click(screen.getByRole("button", { name: "Fold This Mac" }));
    expect(within(local()).queryByRole("button", { name: "app" })).toBeNull();
    expect(screen.queryByText("develop")).toBeNull();
    expect(writeFoldedHosts).toHaveBeenLastCalledWith(localStorage, new Set(["local"]));
    fireEvent.click(screen.getByRole("button", { name: "Unfold This Mac" }));
    expect(screen.getByText("develop")).toBeTruthy();
  });

  it("no longer renders the old Worktrees list", () => {
    mount(() => {}, undefined, undefined, { overviews: overviews() });
    expect(screen.queryByRole("button", { name: "Worktrees" })).toBeNull();
  });

  it("keeps New conversation here and Set up orch here on the project's row", () => {
    const onNewConversation = vi.fn();
    const onInitOrch = vi.fn();
    mount(() => {}, undefined, undefined, { overviews: overviews(), onNewConversation, onInitOrch });
    const group = screen.getByRole("group", { name: "This Mac" });
    fireEvent.click(within(group).getByRole("button", { name: "New conversation here" }));
    fireEvent.click(within(group).getByRole("button", { name: "Set up orch here" }));
    expect(onNewConversation).toHaveBeenCalledWith(root);
    expect(onInitOrch).toHaveBeenCalledWith(root);
  });
});
