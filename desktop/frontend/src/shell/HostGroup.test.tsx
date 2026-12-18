// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { avatar } from "../avatar";
import { warningText, type HostGroupModel, type ProjectEntry } from "../sidebarModel";
import { HostGroup } from "./HostGroup";
import { ProjectRow } from "./ProjectRow";

afterEach(cleanup);

const project = (name: string, over: Partial<ProjectEntry> = {}): ProjectEntry => ({
  root: `/work/${name}`,
  name,
  host: "local",
  orch: false,
  warning: null,
  avatar: avatar(name),
  checkout: { key: `checkout:/work/${name}`, kind: "checkout", root: `/work/${name}`, projectRoot: `/work/${name}`, branch: "", repo: false, agents: [], prs: [], lastAt: "", idle: false },
  worktrees: [],
  hidden: [],
  showHint: false,
  conversations: [],
  prState: "pending",
  ...over,
});

const group = (over: Partial<HostGroupModel> = {}): HostGroupModel => ({
  host: "local",
  label: "This Mac",
  projects: [project("alpha"), project("beta"), project("gamma")],
  stale: false,
  ...over,
});

function mountGroup(g: HostGroupModel, folded = false, handlers: { onToggle?: () => void; onConnect?: () => void } = {}) {
  return render(
    <HostGroup group={g} folded={folded} onToggle={handlers.onToggle ?? (() => {})} onConnect={handlers.onConnect}>
      {g.projects.map((p) => (
        <div key={p.root}>{p.name}</div>
      ))}
    </HostGroup>,
  );
}

function mountRow(p: ProjectEntry, handlers: { onNewConversation?: () => void; onInitOrch?: () => void } = {}) {
  return render(<ProjectRow project={p} folded={false} onToggle={() => {}} onNewConversation={handlers.onNewConversation ?? (() => {})} onInitOrch={handlers.onInitOrch ?? (() => {})} />);
}

describe("HostGroup", () => {
  it("reads its label and the project count", () => {
    mountGroup(group());
    const header = screen.getByRole("button", { name: "Fold This Mac" });
    expect(header.textContent).toContain("This Mac");
    expect(header.textContent).toContain("3");
    expect(header.title).toBe("Fold This Mac");
  });

  it("calls onToggle on click and aria-expanded follows folded", () => {
    const onToggle = vi.fn();
    const { rerender } = mountGroup(group(), false, { onToggle });
    const header = screen.getByRole("button", { name: "Fold This Mac" });
    expect(header.getAttribute("aria-expanded")).toBe("true");
    fireEvent.click(header);
    expect(onToggle).toHaveBeenCalledTimes(1);
    rerender(<HostGroup group={group()} folded onToggle={onToggle} />);
    expect(screen.getByRole("button", { name: "Unfold This Mac" }).getAttribute("aria-expanded")).toBe("false");
  });

  it("renders no project when folded", () => {
    mountGroup(group(), true);
    expect(screen.queryByText("alpha")).toBeNull();
  });

  it("shows an offline server's dot with its text and a Connect button", () => {
    const onConnect = vi.fn();
    mountGroup(group({ host: "ab12cd34", label: "build box", state: "offline" }), false, { onConnect });
    fireEvent.click(screen.getByRole("button", { name: "build box: Offline" }));
    fireEvent.click(screen.getByRole("button", { name: "Connect to build box" }));
    expect(onConnect).toHaveBeenCalledTimes(1);
  });
});

describe("ProjectRow", () => {
  it("shows the initials, hidden from assistive tech, and the name", () => {
    mountRow(project("alpha"));
    const initials = avatar("alpha").initials;
    expect(screen.getByText(initials).getAttribute("aria-hidden")).toBe("true");
    expect(screen.getByText("alpha")).toBeTruthy();
  });

  it("marks an orch project and not a plain folder", () => {
    mountRow(project("alpha", { orch: true }));
    const marker = screen.getByRole("img", { name: "orch project" });
    expect(marker.getAttribute("title")).toBe("orch project");
    cleanup();
    mountRow(project("beta"));
    expect(screen.queryByRole("img", { name: "orch project" })).toBeNull();
  });

  it("badges a warning with its text as the tooltip, coded ones translated", () => {
    mountRow(project("alpha", { warning: "tasks.json is broken" }));
    expect(screen.getByRole("button", { name: "Cannot read this project" }).title).toBe("tasks.json is broken");
    cleanup();
    mountRow(project("beta", { warning: "remote.offline" }));
    const badge = screen.getByRole("button", { name: "Cannot read this project" });
    expect(badge.title).toBe(warningText("remote.offline"));
    expect(badge.title).not.toBe("remote.offline");
  });

  it("starts a conversation here", () => {
    const onNewConversation = vi.fn();
    mountRow(project("alpha"), { onNewConversation });
    fireEvent.click(screen.getByRole("button", { name: "New conversation here" }));
    expect(onNewConversation).toHaveBeenCalledTimes(1);
  });

  it("offers Set up orch here only for a plain folder", () => {
    const onInitOrch = vi.fn();
    mountRow(project("alpha"), { onInitOrch });
    fireEvent.click(screen.getByRole("button", { name: "Set up orch here" }));
    expect(onInitOrch).toHaveBeenCalledTimes(1);
    cleanup();
    mountRow(project("beta", { orch: true }));
    expect(screen.queryByRole("button", { name: "Set up orch here" })).toBeNull();
    cleanup();
    mountRow(project("gamma", { warning: "files.unreadable" }));
    expect(screen.queryByRole("button", { name: "Set up orch here" })).toBeNull();
  });
});
