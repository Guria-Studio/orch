// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ago } from "../api";
import type { Conversation } from "../chat";
import { en } from "../i18n/parts/rows";
import type { AgentGlyph, RowPR, SidebarModel, SidebarRow as Row } from "../sidebarModel";
import { CheckoutChats } from "./CheckoutChats";
import { ProjectTree } from "./ProjectTree";
import { SidebarRow } from "./SidebarRow";

const openExternal = vi.hoisted(() => vi.fn(() => Promise.resolve()));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Browser: { OpenExternal: openExternal } }));

afterEach(() => {
  cleanup();
  openExternal.mockClear();
});

const NOW = Date.parse("2026-12-18T12:00:00Z");

const row = (over: Partial<Row> = {}): Row => ({
  key: "checkout:/p/app",
  kind: "checkout",
  root: "/p/app",
  projectRoot: "/p/app",
  branch: "develop",
  repo: true,
  agents: [],
  prs: [],
  lastAt: "",
  idle: false,
  ...over,
});

const glyph = (over: Partial<AgentGlyph> = {}): AgentGlyph => ({ key: "g1", kind: "chat", brand: "claude", label: "Claude chat", working: false, attention: null, ...over });
const pr = (n: number): RowPR => ({ number: n, url: `https://forge/pr/${n}`, title: `Title ${n}`, source: "forge" });

type Over = { row?: Partial<Row>; prState?: string; prDetail?: string; onOpen?: () => void; onToggle?: () => void; expanded?: boolean };
const mount = (o: Over = {}) =>
  render(
    <SidebarRow row={row(o.row)} active={false} now={NOW} onOpen={o.onOpen ?? (() => {})} onOpenTerminal={() => {}} onToggle={o.onToggle} expanded={o.expanded} prState={o.prState as never} prDetail={o.prDetail} />,
  );

describe("SidebarRow (checkout)", () => {
  it("shows the home icon and the branch, and a click opens", () => {
    const onOpen = vi.fn();
    const { container } = mount({ onOpen });
    expect(container.querySelector("[data-row-icon]")).not.toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /develop/ }));
    expect(onOpen).toHaveBeenCalledOnce();
  });

  it("says there is no branch for a folder without git", () => {
    mount({ row: { repo: false, branch: "" } });
    expect(screen.getByText(en["rows.no_branch"])).toBeTruthy();
  });

  it("renders a working glyph with its label and ring, and the ! badge for attention", () => {
    const { container } = mount({ row: { agents: [glyph({ working: true }), glyph({ key: "g2", label: "Codex", attention: "question" })] } });
    expect(screen.getByRole("img", { name: "Claude chat" })).toBeTruthy();
    expect(container.querySelectorAll("[data-ring]")).toHaveLength(1);
    expect(screen.getByText("!")).toBeTruthy();
    expect(container.querySelector('[data-attention="question"]')).not.toBeNull();
  });

  it("renders no glyph without agents", () => {
    const { container } = mount();
    expect(container.querySelector("[data-working]")).toBeNull();
    expect(screen.queryByRole("img")).toBeNull();
  });

  it("opens the URL of a single pull request", () => {
    mount({ row: { prs: [pr(7)] } });
    const b = screen.getByRole("button", { name: "1 open pull requests" });
    expect(b.textContent).toBe("1");
    fireEvent.click(b);
    expect(openExternal).toHaveBeenCalledWith("https://forge/pr/7");
  });

  it("lists several pull requests in a menu and opens the chosen one", () => {
    mount({ row: { prs: [pr(7), pr(9)] } });
    const b = screen.getByRole("button", { name: "2 open pull requests" });
    expect(b.textContent).toBe("2");
    fireEvent.click(b);
    expect(screen.getByRole("menuitem", { name: "#7 Title 7" })).toBeTruthy();
    fireEvent.click(screen.getByRole("menuitem", { name: "#9 Title 9" }));
    expect(openExternal).toHaveBeenCalledWith("https://forge/pr/9");
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it.each([
    ["off", "rows.pr.off"],
    ["no_cli", "rows.pr.no_cli"],
    ["unsupported", "rows.pr.unsupported"],
  ] as const)("notes why a %s forge has no pull request info", (state, key) => {
    mount({ prState: state });
    expect(screen.getByRole("img", { name: en[key] }).getAttribute("title")).toBe(en[key]);
  });

  it.each([
    ["no_auth", "rows.pr.no_auth", "run gh auth login"],
    ["error", "rows.pr.error", "boom"],
  ] as const)("appends the detail for %s", (state, key, detail) => {
    mount({ prState: state, prDetail: detail });
    const note = screen.getByRole("img", { name: en[key].replace("{detail}", detail) });
    expect(note.getAttribute("title")).toContain(detail);
  });

  it("shows no note for ok or pending", () => {
    for (const state of ["ok", "pending"]) {
      const { unmount } = mount({ prState: state });
      expect(screen.queryByRole("img")).toBeNull();
      unmount();
    }
  });

  it("reads the relative time from lastAt", () => {
    const lastAt = new Date(NOW - 30 * 60 * 1000).toISOString();
    mount({ row: { lastAt } });
    expect(screen.getByText(ago(lastAt, NOW))).toBeTruthy();
  });

  it("shows no time without lastAt", () => {
    mount();
    expect(screen.queryByText(/min|^\d+h$|^\d+d$|now/)).toBeNull();
  });

  it("marks an idle row by icon and dimming", () => {
    const { container } = mount({ row: { idle: true } });
    expect(screen.getByRole("img", { name: en["rows.idle"] })).toBeTruthy();
    expect(container.querySelector("[data-row]")?.className).toContain("opacity-60");
  });

  it("draws the idle marker without an svg, and only on idle rows", () => {
    const { container } = mount({ row: { kind: "worktree", key: "worktree:/p/app:/wt/T7", root: "/wt/T7", taskId: "T7", idle: true, lastAt: "2026-12-18T10:00:00Z" } });
    const marker = screen.getByRole("img", { name: en["rows.idle"] });
    expect(marker.hasAttribute("data-row-idle")).toBe(true);
    expect(container.querySelectorAll("svg")).toHaveLength(0);
    cleanup();
    expect(mount({ row: { idle: false } }).container.querySelector("[data-row-idle]")).toBeNull();
  });

  it("toggles with the chevron", () => {
    const onToggle = vi.fn();
    mount({ onToggle, expanded: true });
    const chev = screen.getByRole("button", { name: /Fold/ });
    expect(chev.getAttribute("aria-expanded")).toBe("true");
    fireEvent.click(chev);
    expect(onToggle).toHaveBeenCalledOnce();
  });
});

describe("SidebarRow (worktree open, highlight and menu)", () => {
  const wt = (over: Partial<Row> = {}): Partial<Row> => ({ key: "worktree:/p/app:/wt/T7", kind: "worktree", root: "/wt/T7", branch: "orch/T7", taskId: "T7", ...over });
  const withMenu = (o: { row?: Partial<Row>; onOpen?: () => void; onOpenTerminal?: (root: string) => void } = {}) => {
    const r = row(wt(o.row));
    return render(<SidebarRow row={r} active={false} now={NOW} onOpen={o.onOpen ?? (() => {})} onOpenTerminal={() => o.onOpenTerminal?.(r.root)} />);
  };
  const rowEl = () => document.querySelector("[data-row]") as HTMLElement;

  it("calls onOpen once when the row is clicked", () => {
    const onOpen = vi.fn();
    mount({ row: wt(), onOpen });
    fireEvent.click(screen.getByText("orch/T7"));
    expect(onOpen).toHaveBeenCalledOnce();
  });

  it("marks the active row with aria-current and the highlight", () => {
    render(<SidebarRow row={row(wt())} active now={NOW} onOpen={() => {}} onOpenTerminal={() => {}} />);
    expect(rowEl().getAttribute("aria-current")).toBe("true");
    expect(rowEl().className).toContain("bg-sidebar-accent");
    cleanup();
    mount({ row: wt() });
    expect(rowEl().getAttribute("aria-current")).toBeNull();
    expect(rowEl().className).not.toContain("bg-sidebar-accent");
  });

  it("keeps the row's data-row, tabIndex and chevron aria-expanded", () => {
    mount({ row: wt(), onToggle: () => {}, expanded: false });
    expect(rowEl().getAttribute("data-row")).toBe("worktree:/p/app:/wt/T7");
    expect(rowEl().getAttribute("tabindex")).toBe("-1");
    expect(screen.getByRole("button", { name: /Unfold/ }).getAttribute("aria-expanded")).toBe("false");
  });

  it("opens the menu on a contextmenu event and Open runs onOpen", () => {
    const onOpen = vi.fn();
    withMenu({ onOpen });
    expect(screen.queryByRole("menu")).toBeNull();
    fireEvent.contextMenu(rowEl(), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByRole("menuitem", { name: "Open" }));
    expect(onOpen).toHaveBeenCalledOnce();
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("opens a terminal at the worktree's root from the menu", () => {
    const onOpenTerminal = vi.fn();
    withMenu({ onOpenTerminal });
    fireEvent.contextMenu(rowEl(), { clientX: 10, clientY: 20 });
    fireEvent.click(screen.getByRole("menuitem", { name: "Open terminal" }));
    expect(onOpenTerminal).toHaveBeenCalledWith("/wt/T7");
  });

  it("has no Open pull request item without PRs", () => {
    withMenu();
    fireEvent.contextMenu(rowEl());
    expect(screen.getAllByRole("menuitem").map((m) => m.textContent)).toEqual(["Open", "Open terminal"]);
    expect(screen.queryByRole("menuitem", { name: "Open pull request" })).toBeNull();
  });

  it("opens the URL of a single PR through Browser.OpenExternal", () => {
    withMenu({ row: { prs: [pr(7)] } });
    fireEvent.contextMenu(rowEl());
    fireEvent.click(screen.getByRole("menuitem", { name: "Open pull request" }));
    expect(openExternal).toHaveBeenCalledWith("https://forge/pr/7");
  });

  it("lists two PRs as #number title and opens the chosen one", () => {
    withMenu({ row: { prs: [pr(7), pr(9)] } });
    fireEvent.contextMenu(rowEl());
    expect(screen.queryByRole("menuitem", { name: "Open pull request" })).toBeNull();
    expect(screen.getByRole("menuitem", { name: "#7 Title 7" })).toBeTruthy();
    fireEvent.click(screen.getByRole("menuitem", { name: "#9 Title 9" }));
    expect(openExternal).toHaveBeenCalledWith("https://forge/pr/9");
  });
});

describe("ProjectTree active row", () => {
  const root = "/p/app";
  const mk = (r: Partial<Row>): Row => row(r);
  const project = {
    root,
    name: "app",
    host: "local",
    orch: true,
    warning: null,
    avatar: { initials: "AP", hue: 10 },
    checkout: mk({ key: `checkout:${root}`, kind: "checkout", root, branch: "develop" }),
    worktrees: [mk({ key: `worktree:${root}:/wt/T7`, kind: "worktree", root: "/wt/T7", branch: "orch/T7", taskId: "T7" })],
    hidden: [],
    showHint: false,
    conversations: [],
    prState: "ok" as const,
  };
  const model: SidebarModel = { groups: [{ host: "local", label: "This Mac", projects: [project], stale: false }] };

  function Harness() {
    const [active, setActive] = useState("");
    const noop = () => {};
    return (
      <ProjectTree
        model={model}
        activeRoot={active}
        chatId=""
        view="home"
        conversations={[]}
        servers={[]}
        onWorkspace={setActive}
        onOpenWorktree={(_p, w) => setActive(w.root)}
        onOpenTerminal={noop}
        onConversation={noop}
        onNewConversation={noop}
        onInitOrch={noop}
        onToggleHost={noop}
        onToggleProject={noop}
        foldedHosts={new Set()}
        foldedProjects={new Set()}
        openCheckouts={new Set()}
        onToggleCheckout={noop}
        onExpandHidden={noop}
        onDismissHint={noop}
      />
    );
  }

  it("has exactly one aria-current row, which follows the click", () => {
    render(<Harness />);
    expect(document.querySelectorAll('[aria-current="true"]')).toHaveLength(0);
    fireEvent.click(screen.getByText("orch/T7"));
    let current = document.querySelectorAll('[aria-current="true"]');
    expect(current).toHaveLength(1);
    expect(current[0].getAttribute("data-row")).toBe(`worktree:${root}:/wt/T7`);
    fireEvent.click(screen.getByText("develop"));
    current = document.querySelectorAll('[aria-current="true"]');
    expect(current).toHaveLength(1);
    expect(current[0].getAttribute("data-row")).toBe(`checkout:${root}`);
  });
});

describe("CheckoutChats", () => {
  const conv = (id: string, title: string, busy = false) => ({ id, title, busy, projectId: "/p/app", items: [] }) as unknown as Conversation;

  it("lists every conversation and picks one", () => {
    const onConversation = vi.fn();
    render(<CheckoutChats ids={["a", "b"]} conversations={[conv("a", "First"), conv("b", "")]} chatId="a" onConversation={onConversation} />);
    expect(screen.getByRole("button", { name: "First" }).getAttribute("aria-current")).toBe("true");
    fireEvent.click(screen.getByRole("button", { name: "New conversation" }));
    expect(onConversation).toHaveBeenCalledWith("b");
  });
});
