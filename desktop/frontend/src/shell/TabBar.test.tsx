// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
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
