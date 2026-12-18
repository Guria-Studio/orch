// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Workspace } from "../api";
import type { Conversation } from "../chat";
import type { ServerInfo } from "../servers";
import type { FolderOverview } from "../models";
import { emptyOverviews, type Overviews } from "../sidebarSnapshot";
import { Sidebar, type View } from "./Sidebar";

// The children that talk to the Go side are out of this test's way.
const filesWorktrees = vi.hoisted(() => vi.fn());
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", async (importOriginal) => {
  const real = await importOriginal<Record<string, unknown>>();
  return { ...real, Files: { ...(real.Files as object), Worktrees: filesWorktrees } };
});
vi.mock("./Usage", () => ({ Usage: () => null }));
vi.mock("./Shares", () => ({ ShareBadge: () => null }));

afterEach(cleanup);

const srv = (id: string, name: string, state = "offline"): ServerInfo => ({ id, name, target: "u@h", state, step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });

type Extra = { overviews?: Overviews; query?: string; workspaces?: Workspace[]; conversations?: Conversation[]; onNewConversation?: (root: string) => void; onInitOrch?: (root: string) => void; view?: View; onView?: (v: View) => void };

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
    fireEvent.click(within(group).getByRole("button", { name: "app" }));
    expect(onWorkspace).toHaveBeenCalledWith("remote://ab12cd34/srv/app");
  });

  it("keeps the same path on two servers as two entries", () => {
    const onWorkspace = vi.fn();
    mount(onWorkspace);
    fireEvent.click(within(screen.getByRole("group", { name: "gpu box" })).getByRole("button", { name: "app" }));
    expect(onWorkspace).toHaveBeenCalledWith("remote://ef56ab78/srv/app");
  });

  // A folder on a server works as a local one: its conversations are listed
  // under it, a new one starts on its root, and an orch project there shows
  // under its server by its project name, never in the local list.
  it("lists a remote folder's conversations and starts one on its qualified root", () => {
    const onNewConversation = vi.fn();
    const chat = { id: "ab12cd34:c1", projectId: "remote://ab12cd34/srv/app", root: "remote://ab12cd34/srv/app", title: "Fix the build", busy: false } as unknown as Conversation;
    mount(() => {}, undefined, undefined, { conversations: [chat], onNewConversation });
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
    mount(() => {}, undefined, undefined, { workspaces, onInitOrch });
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

  it("typing a branch shows its project with the worktree list unfolded on that row", () => {
    run("login");
    expect(screen.getByRole("button", { name: "app" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "api" })).toBeNull();
    expect(screen.getByRole("button", { name: "Worktrees" }).getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText("F2.T9")).toBeTruthy();
    expect(screen.queryByText("F1.T1")).toBeNull();
  });

  it("typing a task id does the same", () => {
    run("f1.t1");
    expect(screen.getByRole("button", { name: "app" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Worktrees" }).getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText("F1.T1")).toBeTruthy();
    expect(screen.queryByText("F2.T9")).toBeNull();
  });

  it("typing a project's name shows only that project", () => {
    run("api");
    expect(screen.getByRole("button", { name: "api" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "app" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Worktrees" })).toBeNull();
  });

  it("a string nothing matches shows no folder", () => {
    run("zzz-nothing");
    expect(screen.queryByRole("button", { name: "app" })).toBeNull();
    expect(screen.queryByRole("button", { name: "api" })).toBeNull();
    expect(within(screen.getByRole("group", { name: "build box" })).queryByRole("button", { name: "app" })).toBeNull();
  });

  it("the worktree list renders the overview's rows without calling Files.Worktrees", () => {
    run("");
    fireEvent.click(screen.getByRole("button", { name: "Worktrees" }));
    expect(screen.getByText("F1.T1")).toBeTruthy();
    expect(screen.getByText("F2.T9")).toBeTruthy();
    expect(filesWorktrees).toHaveBeenCalledTimes(0);
  });
});
