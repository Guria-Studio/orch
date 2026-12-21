// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { avatar } from "../avatar";
import type { HostGroupModel, ProjectEntry } from "../sidebarModel";
import { HostGroup } from "./HostGroup";
import { ProjectRow } from "./ProjectRow";

afterEach(cleanup);

const project = (name: string): ProjectEntry =>
  ({
    root: `remote://devbox/srv/${name}`,
    name,
    host: "devbox",
    orch: false,
    warning: null,
    avatar: avatar(name),
    checkout: { key: `checkout:${name}`, kind: "checkout", root: `remote://devbox/srv/${name}`, projectRoot: `remote://devbox/srv/${name}`, branch: "", repo: false, agents: [], prs: [], lastAt: "", idle: false },
    worktrees: [],
    hidden: [],
    showHint: false,
    conversations: [],
    prState: "pending",
  }) as ProjectEntry;

const group = (over: Partial<HostGroupModel> = {}): HostGroupModel => ({ host: "devbox", label: "devbox", state: "offline", projects: [project("api")], stale: false, ...over });

const mount = (g: HostGroupModel) =>
  render(
    <HostGroup group={g} folded={false} onToggle={() => {}}>
      <div>rows</div>
    </HostGroup>,
  );

describe("HostGroup, stale", () => {
  it("a stale group is dimmed, with the Last known note and accessible text", () => {
    mount(group({ stale: true, since: new Date(Date.now() - 2 * 3600_000).toISOString() }));
    const container = screen.getByRole("group", { name: "devbox" });
    expect(container.className).toContain("opacity-60");
    expect(container.hasAttribute("data-stale")).toBe(true);
    expect(screen.getByText(/^Last known · 2h$/)).toBeTruthy();
    expect(screen.getByText(/the rows of devbox are not current/)).toBeTruthy();
  });

  it("a live group has neither", () => {
    mount(group());
    const container = screen.getByRole("group", { name: "devbox" });
    expect(container.className).not.toContain("opacity-60");
    expect(container.hasAttribute("data-stale")).toBe(false);
    expect(screen.queryByText(/Last known/)).toBeNull();
    expect(screen.queryByText(/not current/)).toBeNull();
  });

  it("a stale project's warning tooltip says the server is offline", () => {
    render(<ProjectRow project={project("api")} stale folded={false} onToggle={() => {}} onNewConversation={() => {}} onInitOrch={() => {}} />);
    expect(screen.getByRole("button", { name: "Cannot read this project" }).getAttribute("title")).toMatch(/server is offline/);
  });
});
