// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectEntry, SidebarModel, SidebarRow } from "../sidebarModel";
import { ProjectTree } from "./ProjectTree";

afterEach(cleanup);

const root = "/Users/me/app";
const row = (over: Partial<SidebarRow>): SidebarRow => ({ key: "", kind: "worktree", root: "", projectRoot: root, branch: "", repo: true, agents: [], prs: [], lastAt: "", idle: false, ...over });
const project = (over: Partial<ProjectEntry> = {}): ProjectEntry => ({
  root,
  name: "app",
  host: "local",
  orch: true,
  warning: null,
  avatar: { initials: "AP", hue: 10 },
  checkout: row({ key: `checkout:${root}`, kind: "checkout", root, branch: "develop" }),
  worktrees: [row({ key: `worktree:${root}:/wt/T7`, root: "/wt/T7", branch: "orch/T7", taskId: "T7" })],
  hidden: [],
  showHint: false,
  conversations: [],
  prState: "ok",
  ...over,
});
const model = (p: ProjectEntry): SidebarModel => ({ groups: [{ host: "local", label: "This Mac", projects: [p], stale: false }] });

function mount(p: ProjectEntry, over: { activeRoot?: string } = {}) {
  const fns = { onWorkspace: vi.fn(), onOpenWorktree: vi.fn(), onOpenTerminal: vi.fn(), onExpandHidden: vi.fn(), onDismissHint: vi.fn() };
  const noop = () => {};
  render(
    <ProjectTree
      model={model(p)}
      activeRoot={over.activeRoot ?? ""}
      chatId=""
      view="home"
      conversations={[]}
      servers={[]}
      {...fns}
      onConversation={noop}
      onNewConversation={noop}
      onInitOrch={noop}
      onToggleHost={noop}
      onToggleProject={noop}
      foldedHosts={new Set()}
      foldedProjects={new Set()}
      openCheckouts={new Set()}
      onToggleCheckout={noop}
    />,
  );
  return fns;
}

describe("ProjectTree worktree rows", () => {
  it("renders a worktree row by its branch, names its task in the tooltip and opens it", () => {
    const fns = mount(project());
    const branch = screen.getByText("orch/T7");
    expect(branch.closest("button")?.getAttribute("title")).toBe("T7");
    fireEvent.click(branch);
    expect(fns.onOpenWorktree).toHaveBeenCalledWith(root, { taskId: "T7", root: "/wt/T7", branch: "orch/T7", legacy: false });
  });

  it("opens the project's root from the checkout row", () => {
    const fns = mount(project());
    fireEvent.click(screen.getByText("develop"));
    expect(fns.onWorkspace).toHaveBeenCalledWith(root);
  });

  it("marks only the row whose root is the active one", () => {
    mount(project(), { activeRoot: "/wt/T7" });
    const current = document.querySelectorAll('[aria-current="true"]');
    expect(current).toHaveLength(1);
    expect(current[0]?.getAttribute("data-row")).toBe(`worktree:${root}:/wt/T7`);
  });

  it("gives every host, project, checkout, worktree and hiding row a data-row", () => {
    mount(project({ showHint: true, hidden: [row({ key: "worktree:h", root: "/wt/H", taskId: "H" })] }));
    const keys = [...document.querySelectorAll("[data-row]")].map((e) => e.getAttribute("data-row"));
    expect(keys).toEqual(["host:local", `project:${root}`, `checkout:${root}`, `worktree:${root}:/wt/T7`, `hiding:${root}`]);
  });

  it("renders the hiding row only with showHint and wires its two buttons to the project's root", () => {
    mount(project());
    expect(document.querySelector(`[data-row="hiding:${root}"]`)).toBeNull();
    cleanup();
    const fns = mount(project({ showHint: true, hidden: [row({ key: "worktree:h", root: "/wt/H", taskId: "H" })] }));
    const hiding = document.querySelector(`[data-row="hiding:${root}"]`) as HTMLElement;
    expect(hiding.textContent).toContain("1");
    const [expand, dismiss] = hiding.querySelectorAll("button");
    fireEvent.click(expand as HTMLElement);
    fireEvent.click(dismiss as HTMLElement);
    expect(fns.onExpandHidden).toHaveBeenCalledWith(root);
    expect(fns.onDismissHint).toHaveBeenCalledWith(root);
  });
});
