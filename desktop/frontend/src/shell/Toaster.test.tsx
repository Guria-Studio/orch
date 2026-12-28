// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createToastStore, errorToast, FOLD_AFTER, type Scheduler } from "../toasts";
import { NoticesItem, Toaster } from "./Toaster";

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

describe("folded notices", () => {
  function folding(child?: string) {
    vi.useFakeTimers();
    const store = createToastStore();
    render(
      <>
        <Toaster store={store}>{child && <div data-testid="card">{child}</div>}</Toaster>
        <button type="button">elsewhere</button>
        <NoticesItem store={store} />
      </>,
    );
    return store;
  }
  const wait = (ms = FOLD_AFTER) => act(() => void vi.advanceTimersByTime(ms));
  const push = (store: ReturnType<typeof createToastStore>, ...texts: string[]) => act(() => texts.forEach((text) => void store.push({ kind: "error", text })));
  const item = () => screen.queryByRole("button", { name: /notices?$/ });

  afterEach(() => vi.useRealTimers());

  it("folds an error into the status bar item after 10 seconds, saying nothing new", () => {
    const store = folding("telemetry");
    push(store, "one");
    expect(item()).toBeNull();
    wait();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(item()!.textContent).toBe("1 notice");
    expect(item()!.closest("[aria-live]")).toBeNull();
    push(store, "two");
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    wait();
    expect(item()!.textContent).toBe("2 notices");
    expect(screen.getByTestId("card").textContent).toBe("telemetry"); // not a notice: never folds
  });

  it("does not fold while the pointer or the focus is on it", () => {
    const store = folding();
    push(store, "one");
    const card = screen.getByRole("alert");
    fireEvent.pointerEnter(card);
    wait(FOLD_AFTER * 2);
    act(() => screen.getByRole("button", { name: "Dismiss" }).focus());
    fireEvent.pointerLeave(card);
    wait(FOLD_AFTER * 2);
    expect(screen.getByRole("alert")).toBeTruthy();
    act(() => screen.getByRole("button", { name: "elsewhere" }).focus());
    wait();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("lists what folded without announcing it, and closes one or all", () => {
    const store = folding();
    push(store, "one", "two", "three");
    wait();
    fireEvent.click(item()!);
    expect(item()!.getAttribute("aria-expanded")).toBe("true");
    for (const text of ["one", "two", "three"]) expect(screen.getByText(text)).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByText("one").closest("[aria-live]")).toBeNull();
    fireEvent.click(screen.getAllByRole("button", { name: "Dismiss" })[0]);
    expect(screen.queryByText("one")).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Close all" }));
    fireEvent.click(screen.getByRole("button", { name: "Close all" }));
    expect(screen.queryByText("two")).toBeNull();
    expect(item()).toBeNull();
    expect(store.snapshot().folded).toHaveLength(0);
  });

  it("closes the list on Escape and on a click outside, giving the focus back to the item", () => {
    const store = folding();
    push(store, "one");
    wait();
    fireEvent.click(item()!);
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(screen.queryByText("one")).toBeNull();
    expect(document.activeElement).toBe(item());

    fireEvent.click(item()!);
    fireEvent.mouseDown(screen.getByText("one"));
    expect(screen.getByText("one")).toBeTruthy(); // inside
    act(() => (document.activeElement as HTMLElement).blur());
    fireEvent.mouseDown(document.body);
    wait(50);
    expect(screen.queryByText("one")).toBeNull();
    expect(document.activeElement).toBe(item());
  });
});
