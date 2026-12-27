// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ status: vi.fn(), impact: vi.fn(), restart: vi.fn(), flush: vi.fn(), kept: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Updates: { Status: h.status, Impact: h.impact, RestartNow: h.restart }, Drafts: {} }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));
vi.mock("../draftStore", () => ({ draftStore: { flush: h.flush, kept: h.kept } }));

import { dropDraft, seedDraft } from "../editor";
import { tabKey } from "../tabs";
import { updateStore } from "../updates";
import { RestartConfirm } from "./RestartConfirm";

const seeded: string[] = [];
function unsaved(path: string) {
  const key = tabKey({ kind: "file", root: "/w", path });
  seeded.push(key);
  seedDraft(key, { root: "/w", path, text: "x", base: "v1" });
}

const impact = { terminals: 2, conversations: 1, busy: 1, links: 1, unsaved: 1, servers: [{ name: "buildbox", sessions: 1 }], lost: [] as { root: string; path: string; kept: boolean }[] };

async function open(over: Partial<typeof impact> = {}, status: { atQuit?: boolean } = {}, ask?: () => Promise<typeof impact>) {
  h.status.mockResolvedValue({ current: "v0.30.0", phase: "ready", version: "v0.31.0", ...status });
  h.impact.mockImplementation(ask ?? (async () => ({ ...impact, ...over })));
  h.restart.mockResolvedValue(undefined);
  h.flush.mockResolvedValue(undefined);
  const view = render(<RestartConfirm />);
  await vi.waitFor(() => expect(h.status).toHaveBeenCalled());
  await act(async () => updateStore.ask());
  await screen.findByRole("alertdialog", { name: "Restart orch to install v0.31.0?" });
  return view;
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  seeded.splice(0).forEach(dropDraft);
});

describe("the restart question", () => {
  it("lists what closes now, what the servers lose later and what goes on", async () => {
    await open();
    const closes = screen.getByRole("group", { name: "Closes now" });
    expect(await within(closes).findByText("2 terminals on this Mac")).toBeTruthy();
    expect(within(closes).getByText("1 conversation on this Mac")).toBeTruthy();
    expect(within(closes).getByText("1 reply in progress stops")).toBeTruthy();
    expect(within(closes).getByText("1 public link")).toBeTruthy();
    expect(within(closes).getByText("1 file with unsaved changes, kept for next time")).toBeTruthy();
    const servers = screen.getByRole("group", { name: "On your servers" });
    expect(within(servers).getByText("buildbox: 1 session")).toBeTruthy();
    expect(within(servers).getByText(/keep running until you next connect.*ends them.*asks you first/)).toBeTruthy();
    expect(screen.getByRole("group", { name: "Keeps going" }).textContent).toContain("Detached runs");
  });

  it("leaves out what there is none of", async () => {
    await open({ terminals: 0, conversations: 0, busy: 0, links: 0, unsaved: 0, servers: [] });
    expect(await screen.findByText("Nothing open on this Mac would be closed.")).toBeTruthy();
    expect(screen.queryByRole("group", { name: "On your servers" })).toBeNull();
  });

  it("Later and Escape restart nothing, and Later has the focus", async () => {
    await open();
    const later = screen.getByRole("button", { name: "Later" });
    expect(document.activeElement).toBe(later);
    fireEvent.click(later);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    await act(async () => updateStore.ask());
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(h.restart).not.toHaveBeenCalled();
  });

  it("writes the drafts before restarting", async () => {
    await open();
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Restart now" })));
    expect(h.flush).toHaveBeenCalled();
    expect(h.restart).toHaveBeenCalledTimes(1);
  });

  it("does not restart over changes that could not be kept without saying so", async () => {
    unsaved("secret.env.txt");
    h.kept.mockReturnValue(false);
    await open();
    // Said from the start: nothing is lost by a press that did not say so.
    expect((await screen.findByRole("alert")).textContent).toContain("secret.env.txt");
    expect(h.restart).not.toHaveBeenCalled();
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Restart and lose them" })));
    expect(h.restart).toHaveBeenCalledTimes(1);
  });
});

describe("the restart question, further", () => {
  it("names what the app's own record of drafts says would be lost", async () => {
    await open();
    h.impact.mockResolvedValue({ ...impact, lost: [{ root: "/w", path: "gone.txt", kept: false }] });
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Restart now" })));
    expect(h.restart).not.toHaveBeenCalled();
    expect(screen.getByRole("alert").textContent).toContain("gone.txt");
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "Restart and lose them" })));
    expect(h.restart).toHaveBeenCalledTimes(1);
  });

  it("says Later installs at quit only when it does", async () => {
    await open();
    expect(screen.getByText("Later keeps it for another time. Quitting orch alone does not install it.")).toBeTruthy();
    cleanup();
    await open({}, { atQuit: true });
    expect(screen.getByText("Later installs it when you quit.")).toBeTruthy();
  });
});

describe("the restart question's count of kept files", () => {
  const gone = (path: string) => ({ root: "/w", path, kept: false });
  const restart = () => act(async () => void fireEvent.click(screen.getByRole("button", { name: "Restart now" })));

  it("leaves out the ones that could not be kept", async () => {
    await open({ unsaved: 2 });
    await screen.findByText("2 files with unsaved changes, kept for next time");
    h.impact.mockResolvedValue({ ...impact, unsaved: 2, lost: [gone("gone.txt")] });
    await restart();
    expect(screen.getByText("1 file with unsaved changes, kept for next time")).toBeTruthy();
    expect(screen.queryByText(/2 files/)).toBeNull();
  });

  it("has no kept line when none is", async () => {
    unsaved("secret.env.txt");
    h.kept.mockReturnValue(false);
    await open({ unsaved: 1, lost: [gone("secret.env.txt")] });
    expect(screen.getByRole("alert").textContent).toContain("secret.env.txt");
    expect(screen.queryByText(/kept for next time/)).toBeNull();
  });
});

describe("the restart question before it knows what closes", () => {
  const button = () => screen.getByRole("button", { name: "Restart now" }) as HTMLButtonElement;

  it("cannot restart until it does", async () => {
    let answer: (i: typeof impact) => void = () => {};
    await open({}, {}, () => new Promise((done) => (answer = done)));
    expect(button().disabled).toBe(true);
    await vi.waitFor(() => expect(h.impact).toHaveBeenCalled());
    await act(async () => answer(impact));
    expect(button().disabled).toBe(false);
  });

  it("says it could not check, and leaves the person to decide", async () => {
    await open({}, {}, () => Promise.reject(new Error("no")));
    expect(await screen.findByText("What will close could not be checked.")).toBeTruthy();
    expect(button().disabled).toBe(false);
    await act(async () => void fireEvent.click(button()));
    expect(h.restart).toHaveBeenCalledTimes(1);
  });

  it("does not call kept what is lost from the start", async () => {
    await open({ unsaved: 2, lost: [{ root: "/w", path: "big.bin", kept: false }] });
    expect(await screen.findByText("1 file with unsaved changes, kept for next time")).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toContain("big.bin");
  });
});
