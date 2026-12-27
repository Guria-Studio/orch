// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createToastStore, errorToast, type Scheduler } from "../toasts";
import { Toaster } from "./Toaster";

const clip = vi.hoisted(() => ({ setText: vi.fn(() => Promise.resolve()) }));
vi.mock("@wailsio/runtime", async (original) => ({ ...(await original<object>()), Clipboard: { SetText: clip.setText } }));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

// Nothing in these tests waits for a toast to go by itself: the clock never runs.
const still: Scheduler = { after: () => () => {} };
const thrown = (message: string, cause?: unknown) => Object.assign(new Error(message), { cause });

function mount() {
  const store = createToastStore({ scheduler: still });
  render(<Toaster store={store} />);
  return store;
}

describe("Toaster", () => {
  it("shows an error as an alert and an info toast as a status", () => {
    const store = mount();
    act(() => void store.push({ kind: "error", text: "could not save" }));
    act(() => void store.push({ kind: "info", text: "saved elsewhere" }));
    expect(screen.getByRole("alert").textContent).toContain("could not save");
    expect(screen.getByRole("alert").getAttribute("aria-live")).toBe("assertive");
    expect(screen.getByRole("status").textContent).toContain("saved elsewhere");
    expect(screen.getByRole("status").getAttribute("aria-live")).toBe("polite");
  });

  it("removes a toast when its dismiss button is pressed", () => {
    const store = mount();
    act(() => void store.push({ kind: "error", text: "could not save" }));
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("alert")).toBeNull();
    expect(store.snapshot().visible).toHaveLength(0);
  });

  it("counts a repeated toast instead of showing it twice", () => {
    const store = mount();
    act(() => {
      store.push({ kind: "error", text: "offline" });
      store.push({ kind: "error", text: "offline" });
    });
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(screen.getByTitle("Shown 2 times").textContent).toBe("×2");
  });

  it("opens the details: code, English message and params, and copies them", async () => {
    const store = mount();
    act(() => void store.push(errorToast(thrown("ssh: connect to host box: refused", { code: "remote.unreachable_x", params: { server: "box" } }))));
    const toggle = screen.getByRole("button", { name: "Details" });
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText("remote.unreachable_x")).toBeNull();

    fireEvent.click(toggle);
    expect(screen.getByRole("button", { name: "Hide details" }).getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText("remote.unreachable_x")).toBeTruthy();
    expect(screen.getByText("server=box")).toBeTruthy();
    // The text is the untranslated message here (no code.* key), so it shows twice: once as the toast, once as the detail.
    expect(screen.getAllByText("ssh: connect to host box: refused")).toHaveLength(2);

    fireEvent.click(screen.getByRole("button", { name: "Copy details" }));
    expect(clip.setText).toHaveBeenCalledWith('code: remote.unreachable_x\nmessage: ssh: connect to host box: refused\nparams: {"server":"box"}');
    expect(await screen.findByRole("button", { name: "Copied" })).toBeTruthy();
  });

  it("offers no details when the toast has nothing more to say", () => {
    const store = mount();
    act(() => void store.push(errorToast(new Error("boom"))));
    expect(screen.getByRole("alert").textContent).toContain("boom");
    expect(screen.queryByRole("button", { name: "Details" })).toBeNull();
  });

  it("says how many toasts wait behind the ones up", () => {
    const store = createToastStore({ scheduler: still, max: 1 });
    render(<Toaster store={store} />);
    act(() => {
      store.push({ kind: "error", text: "first" });
      store.push({ kind: "error", text: "second" });
    });
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(screen.getByText("+1 more")).toBeTruthy();
  });
});
