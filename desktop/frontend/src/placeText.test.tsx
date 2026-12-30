// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { errorText } from "./coded";
import { nameServers } from "./hosts";
import type { ServerInfo } from "./servers";
import { SidebarRow } from "./shell/SidebarRow";
import { createToastStore } from "./toasts";

// remote://<id>/<path> is how the window keys a folder on a server, never what
// a person reads.
const root = "remote://s1/home/demo/api";

afterEach(() => {
  cleanup();
  nameServers([]);
});

describe("a server folder shown to a person", () => {
  it("in an error message and in a toast", () => {
    nameServers([{ id: "s1", name: "build" } as ServerInfo]);
    expect(errorText(new Error(`${root} is not a folder of this window`))).toBe("build: /home/demo/api is not a folder of this window");
    const store = createToastStore();
    store.push({ kind: "error", text: `could not read ${root}` });
    expect(store.snapshot().visible[0].text).toBe("could not read build: /home/demo/api");
  });

  it("in a checkout row's accessible name", () => {
    nameServers([{ id: "s1", name: "build" } as ServerInfo]);
    const row = { key: `checkout:${root}`, kind: "checkout", root, projectRoot: root, branch: "", repo: false, agents: [], prs: [], lastAt: "", idle: false };
    const { container } = render(<SidebarRow {...({ row, active: false, onOpen: () => {}, onToggle: () => {}, onOpenTerminal: () => {} } as unknown as React.ComponentProps<typeof SidebarRow>)} />);
    expect(container.querySelector("[data-row-toggle]")?.getAttribute("aria-label")).toContain("build: /home/demo/api");
  });
});
