// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Browser: {
    State: () => Promise.resolve({ recent: [], hidden: [] }),
    Listening: () => Promise.resolve([]),
    Remember: () => Promise.resolve(),
    OpenExternal: () => Promise.resolve(),
  },
  Tunnels: { List: () => Promise.resolve([]) },
}));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

import { BrowserView, type BrowserTab } from "./BrowserView";

afterEach(cleanup);

const tab = (id: string, url: string): BrowserTab => ({ kind: "browser", id, url });
const address = () => screen.getByRole("textbox", { name: "Address" });

describe("BrowserView address bar focus", () => {
  it("a new tab with no address starts in its address bar", () => {
    render(<BrowserView tab={tab("a", "")} root="" onChange={vi.fn()} />);
    expect(document.activeElement).toBe(address());
  });

  it("a tab with an address leaves the focus where it was", () => {
    render(<BrowserView tab={tab("a", "about:blank")} root="" onChange={vi.fn()} />);
    expect(document.activeElement).not.toBe(address());
  });

  // ⇧⌘L from a browser tab: the view stays mounted, the tab is a new one.
  it("going from a browser tab to a new one focuses the address bar again", () => {
    const view = render(<BrowserView tab={tab("a", "about:blank")} root="" onChange={vi.fn()} />);
    expect(document.activeElement).not.toBe(address());
    view.rerender(<BrowserView tab={tab("b", "")} root="" onChange={vi.fn()} />);
    expect(document.activeElement).toBe(address());
  });
});
