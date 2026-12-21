// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { qualify } from "../hosts";
import type { ServersState } from "../servers";

// The tree's Refresh button: every level on screen reads again, so files made,
// removed or renamed outside the app show, while what is open and selected
// stays; while a remote folder's server is offline it is disabled and says why.
const api = vi.hoisted(() => ({
  List: vi.fn(),
  Capabilities: vi.fn(),
  Find: vi.fn(),
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Files: api }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} } }));
vi.mock("./FileEditor", () => new Promise(() => {}));

import { FileTree } from "./Files";

const entry = (path: string, dir = false) => ({ name: path.split("/").pop()!, path, dir });
let listings: Record<string, ReturnType<typeof entry>[]>;

beforeEach(() => {
  listings = {
    "": [entry("lib", true), entry("a.go"), entry("b.go")],
    lib: [entry("lib/x.go")],
  };
  api.List.mockImplementation(async (_root: string, rel: string) => listings[rel] ?? []);
  api.Capabilities.mockResolvedValue({ reveal: false, trash: false, apps: [] });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const refresh = () => screen.getByRole("button", { name: "Refresh files" }) as HTMLButtonElement;
const row = (name: string) => screen.findByRole("treeitem", { name });
const calls = (rel: string) => api.List.mock.calls.filter(([, r]) => r === rel).length;

describe("refreshing the file tree", () => {
  it("re-lists the root and every open folder, keeping what is open and selected", async () => {
    render(<FileTree root="/work/app" selected="" onOpen={() => {}} />);
    fireEvent.click(within(await row("lib")).getByRole("button")); // open lib
    await row("x.go");
    fireEvent.click(within(await row("a.go")).getByRole("button"), { metaKey: true }); // select a.go
    expect(calls("")).toBe(1);
    expect(calls("lib")).toBe(1);

    // Outside the app: b.go renamed to c.go, a file added in lib.
    listings[""] = [entry("lib", true), entry("a.go"), entry("c.go")];
    listings.lib = [entry("lib/x.go"), entry("lib/y.go")];
    fireEvent.click(refresh());

    expect(await row("c.go")).toBeTruthy();
    expect(await row("y.go")).toBeTruthy();
    expect(screen.queryByRole("treeitem", { name: "b.go" })).toBeNull();
    expect(calls("")).toBe(2);
    expect(calls("lib")).toBe(2);
    expect((await row("lib")).getAttribute("aria-expanded")).toBe("true"); // not collapsed
    expect((await row("a.go")).getAttribute("aria-selected")).toBe("true"); // still selected
  });

  it("spins, disabled, until the reads are back", async () => {
    render(<FileTree root="/work/app" selected="" onOpen={() => {}} />);
    await row("a.go");
    let release = () => {};
    api.List.mockImplementationOnce(() => new Promise((ok) => (release = () => ok(listings[""]))));

    fireEvent.click(refresh());

    await waitFor(() => expect(refresh().getAttribute("aria-busy")).toBe("true"));
    expect(refresh().disabled).toBe(true);
    release();
    await waitFor(() => expect(refresh().getAttribute("aria-busy")).toBe("false"));
    expect(refresh().disabled).toBe(false);
  });

  it("is disabled while the folder's server is offline, and says why", async () => {
    const root = qualify("s1", "/srv/app");
    const servers = (state: string) => ({ servers: [{ id: "s1", name: "alpha", target: "me@alpha", state, step: "", progress: 0, lastContact: "10:42", os: "", arch: "", home: "" }] }) as unknown as ServersState;
    const { rerender } = render(<FileTree root={root} selected="" onOpen={() => {}} servers={servers("connected")} />);
    await row("a.go");
    expect(refresh().disabled).toBe(false);

    rerender(<FileTree root={root} selected="" onOpen={() => {}} servers={servers("offline")} />);

    expect(refresh().disabled).toBe(true);
    expect(refresh().title).toContain("alpha is offline since 10:42");
    fireEvent.click(refresh());
    expect(api.List).toHaveBeenCalledTimes(1); // nothing was read
  });
});
