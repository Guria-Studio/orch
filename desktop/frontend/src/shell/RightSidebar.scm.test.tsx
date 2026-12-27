// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

// The panel's tab bodies read the disk, git and the server; only which tab is
// shown matters here, so each body is a marker.
vi.mock("../gitStatus", () => ({ useGitStatus: () => ({ status: null, error: "", refresh: () => {} }) }));
vi.mock("./Files", () => ({ FileTree: () => <div>files body</div> }));
vi.mock("./SearchPanel", () => ({ SearchPanel: () => <div>search body</div> }));
vi.mock("./SourceControl", () => ({ SourceControl: () => <div>scm body</div> }));
vi.mock("./ProjectPanels", () => ({ ProjectSettings: ({ focus }: { focus?: { key: string } }) => <div>config body {focus?.key}</div> }));
vi.mock("./TaskPage", () => ({ TaskProperties: () => <div>details body</div> }));
vi.mock("./TaskActivity", () => ({ ProjectActivity: () => <div>activity body</div>, TaskActivity: () => <div>activity body</div> }));
vi.mock("./TaskChanges", () => ({ TaskChanges: () => <div>changes body</div> }));
vi.mock("./TaskOverview", () => ({ TaskOverview: () => <div>overview body</div> }));

import { RightSidebar } from "./RightSidebar";

afterEach(cleanup);

const panel = (showScm: number) => (
  <RightSidebar
    width={320}
    onResize={() => {}}
    task={null}
    project={null}
    onOpenTask={() => {}}
    onChanged={() => {}}
    root="/Users/me/app"
    rootName="app"
    openFile=""
    onOpenFile={() => {}}
    onToggle={() => {}}
    showScm={showScm}
  />
);

describe("RightSidebar showScm", () => {
  it("starts on Files and switches to Source Control when showScm is bumped", () => {
    const { rerender } = render(panel(0));
    expect(screen.getByText("files body")).toBeTruthy();
    expect(screen.queryByText("scm body")).toBeNull();
    rerender(panel(1));
    expect(screen.getByText("scm body")).toBeTruthy();
    expect(screen.queryByText("files body")).toBeNull();
  });

  it("switches back to Source Control on a later bump after the user went elsewhere", () => {
    const { rerender } = render(panel(1));
    expect(screen.getByText("scm body")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Files" }));
    expect(screen.queryByText("scm body")).toBeNull();
    rerender(panel(2));
    expect(screen.getByText("scm body")).toBeTruthy();
  });
});

describe("RightSidebar showConfig", () => {
  const project = { project_id: "app", project_name: "app", root: "/Users/me/app", available: true, in_progress: 0, blocked: 0, done: 0, tasks: [] };
  const at = (n: number) => (
    <RightSidebar width={320} onResize={() => {}} task={null} project={project} onOpenTask={() => {}} onChanged={() => {}} root="/Users/me/app" rootName="app" openFile="" onOpenFile={() => {}} onToggle={() => {}} showConfig={n ? { n, key: "verify.enabled" } : undefined} />
  );

  it("opens Project settings at the key asked for, again on each ask", () => {
    const { rerender } = render(at(0));
    expect(screen.getByText("files body")).toBeTruthy();
    rerender(at(1));
    expect(screen.getByText("config body verify.enabled")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Files" }));
    rerender(at(2));
    expect(screen.getByText("config body verify.enabled")).toBeTruthy();
  });
});
