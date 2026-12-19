// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { qualify } from "../hosts";
import type { ServersState } from "../servers";
import { TabBar, type TabItem } from "./TabBar";

afterEach(cleanup);

const server = (id: string, name: string) => ({ id, name, target: `me@${name}`, state: "connected", step: "", progress: 0, lastContact: "", os: "", arch: "", home: "" });
const servers = { servers: [server("s1", "alpha"), server("s2", "beta")] } as unknown as ServersState;

const file = (root: string): TabItem => ({ key: `file:${root}:src/a.go`, title: "a.go", icon: null, root });
const mount = (items: TabItem[]) => render(<TabBar servers={servers} items={items} active={items[0].key} onActivate={vi.fn()} onClose={vi.fn()} />);

describe("TabBar host labels", () => {
  it("labels the same path on two servers with each server's name", () => {
    mount([file(qualify("s1", "/srv/app")), file(qualify("s2", "/srv/app"))]);
    expect(screen.getAllByRole("tab")).toHaveLength(2);
    expect(screen.getAllByTestId("tab-host").map((e) => e.textContent)).toEqual(["alpha", "beta"]);
  });

  it("gives a local tab no server label", () => {
    mount([file("/Users/me/app")]);
    expect(screen.getByRole("tab")).toBeTruthy();
    expect(screen.queryByTestId("tab-host")).toBeNull();
  });
});

describe("TabBar drag and menu", () => {
  const a = file("/Users/me/app");
  const dataTransfer = () => {
    const data = new Map<string, string>();
    const dt = { types: [] as string[], setData: (t: string, v: string) => (data.set(t, v), dt.types.push(t)), getData: (t: string) => data.get(t) ?? "", effectAllowed: "" };
    return dt;
  };

  it("every tab drags, with no drop target, and reports the drag's start and end", () => {
    const onDragStart = vi.fn();
    const onDragEnd = vi.fn();
    render(<TabBar label="Tabs" items={[a]} active={a.key} onActivate={vi.fn()} onClose={vi.fn()} onDragStart={onDragStart} onDragEnd={onDragEnd} />);
    const tab = screen.getByRole("tab", { name: /a\.go/ });
    expect(tab.getAttribute("draggable")).toBe("true");
    const dt = dataTransfer();
    fireEvent.dragStart(tab, { dataTransfer: dt });
    expect(onDragStart).toHaveBeenCalledWith(a.key);
    expect(dt.getData("application/x-orch-tab")).toBe(a.key);
    fireEvent.dragEnd(tab, { dataTransfer: dt });
    expect(onDragEnd).toHaveBeenCalled();
  });

  it("a tab from another strip dropped here moves here; its own tab does nothing", () => {
    const onDrop = vi.fn();
    render(<TabBar label="Left pane" items={[a]} active={a.key} onActivate={vi.fn()} onClose={vi.fn()} onDrop={onDrop} />);
    const strip = screen.getByRole("tablist", { name: "Left pane" });
    const own = dataTransfer();
    own.setData("application/x-orch-tab", a.key);
    fireEvent.drop(strip, { dataTransfer: own });
    expect(onDrop).not.toHaveBeenCalled();
    const other = dataTransfer();
    other.setData("application/x-orch-tab", "terminal:t1");
    fireEvent.drop(strip, { dataTransfer: other });
    expect(onDrop).toHaveBeenCalledWith("terminal:t1");
  });

  it("the context menu offers Split right, Split down, Move to next pane and Close tab", async () => {
    const onSplit = vi.fn();
    const onMove = vi.fn();
    render(<TabBar items={[a]} active={a.key} onActivate={vi.fn()} onClose={vi.fn()} onSplit={onSplit} onMove={onMove} />);
    const tab = screen.getByRole("tab", { name: /a\.go/ });
    fireEvent.contextMenu(tab);
    expect((await screen.findAllByRole("menuitem")).map((m) => m.textContent)).toEqual(["Split right", "Split down", "Move to next pane", "Close tab"]);
    expect(screen.queryByRole("menuitem", { name: "Move to other side" })).toBeNull();
    fireEvent.click(screen.getByRole("menuitem", { name: "Split down" }));
    expect(onSplit).toHaveBeenCalledWith(a.key, "bottom");
    fireEvent.contextMenu(tab);
    fireEvent.click(await screen.findByRole("menuitem", { name: "Move to next pane" }));
    expect(onMove).toHaveBeenCalledWith(a.key);
  });
});
