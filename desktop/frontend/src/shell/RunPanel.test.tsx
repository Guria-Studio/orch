// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  projects: { StartRun: vi.fn(), StopRun: vi.fn(), AttachRunOutput: vi.fn() },
  servers: { List: vi.fn() },
  handlers: {} as Record<string, (ev: { data: unknown }) => void>,
}));
vi.mock("@wailsio/runtime", () => ({
  Events: {
    On: (name: string, cb: (ev: { data: unknown }) => void) => {
      h.handlers[name] = cb;
      return () => {};
    },
  },
}));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: h.projects, Servers: h.servers }));

import { RunPanel } from "./RunPanel";
import { toasts } from "../toasts";

const root = "remote://ab12cd34/srv/app";
const server = { id: "ab12cd34", name: "devbox", target: "me@devbox", state: "connected", lastContact: "" };

// Mounts the panel and lets the server list land, so the offline guard sees it connected.
async function mount(running = false) {
  render(<RunPanel root={root} server="devbox" running={running} />);
  await act(async () => {});
}

// The Go side sends the log's bytes base64: UTF-8 first, as the log holds ≈ and ·.
const b64 = (s: string) => btoa(String.fromCharCode(...new TextEncoder().encode(s)));
const output = (data: string, offset: number, gap?: number) => act(() => h.handlers["run-output"]({ data: { root, data: b64(data), offset, gap } }));

beforeEach(() => {
  h.servers.List.mockResolvedValue([server]);
  h.projects.AttachRunOutput.mockResolvedValue(undefined);
  h.projects.StartRun.mockResolvedValue({ running: true, pid: 4242 });
  h.projects.StopRun.mockResolvedValue({ running: true, pid: 4242 });
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  toasts.clear();
  localStorage.clear();
});

// The feed is folded into its latest line until the person opens it.
const openFeed = async () => {
  const toggle = screen.getByTestId("run-feed-toggle");
  if (toggle.getAttribute("aria-expanded") === "false") fireEvent.click(toggle);
};

describe("RunPanel", () => {
  it("Start run calls StartRun and shows running", async () => {
    await mount();
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    expect(await screen.findByRole("button", { name: "Stop run" })).toBeTruthy();
    expect(h.projects.StartRun).toHaveBeenCalledWith(root, { small: false, stop_after_s: 0 });
    expect(screen.getByText("Running")).toBeTruthy();
  });

  it("a run.already_running refusal is a toast whose text names the pid", async () => {
    h.projects.StartRun.mockRejectedValue(
      Object.assign(new Error("a run is already going"), { cause: { code: "run.already_running", params: { pid: "4242", started: "10:00" } } }),
    );
    await mount();
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.map((x) => x.text).join()).toContain("pid 4242"));
    expect(toasts.snapshot().visible[0]).toMatchObject({ kind: "error", code: "run.already_running", detail: "a run is already going" });
    expect(screen.queryByRole("alert")).toBeNull();

  });

  it("renders run-output events in order, with the gap marker, under View log", async () => {
    await mount(true);
    expect(screen.queryByRole("log")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "View log" }));
    await output("one\n", 0);
    await output("two\n", 4);
    await output("three\n", 108, 100);
    const log = screen.getByRole("log").textContent ?? "";
    expect(log).toContain("100 bytes of earlier output were skipped");
    expect(log.indexOf("one")).toBeLessThan(log.indexOf("two"));
    expect(log.indexOf("two")).toBeLessThan(log.indexOf("earlier output"));
    expect(log.indexOf("earlier output")).toBeLessThan(log.indexOf("three"));
  });

  it("Stop run then Stop now call StopRun with now false, then true", async () => {
    await mount(true);
    fireEvent.click(screen.getByRole("button", { name: "Stop run" }));
    fireEvent.click(await screen.findByRole("button", { name: "Stop now" }));
    expect(h.projects.StopRun).toHaveBeenNthCalledWith(1, root, false);
    await screen.findByText("Stopping…");
    expect(h.projects.StopRun).toHaveBeenNthCalledWith(2, root, true);
  });
});

// With a project to read, Start run shows what it would do first (RunReview).
describe("RunPanel's Start run with a project", () => {
  it("opens the sheet, and only its Start starts the run", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => ({ ok: false, status: 404, json: async () => ({}) })));
    render(<RunPanel root={root} server="devbox" running={false} project={{ project_id: "app" }} />);
    await act(async () => {});
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    const sheet = await screen.findByRole("dialog", { name: "Before the run" });
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    fireEvent.click(within(sheet).getByRole("button", { name: "Start" }));
    await vi.waitFor(() => expect(h.projects.StartRun).toHaveBeenCalledWith(root, { small: false, stop_after_s: 0 }));
    expect(screen.queryByRole("dialog")).toBeNull();
    vi.unstubAllGlobals();
  });
});

// An Estimate's Run in the chat opens the tasks tab with confirmRun (arch
// 004 D9): the panel asks once, and only its Start starts the run.
describe("RunPanel asked to confirm a run", () => {
  async function mountConfirm(onConfirmHandled = vi.fn()) {
    render(<RunPanel root={root} server="devbox" running={false} confirmRun onConfirmHandled={onConfirmHandled} />);
    await act(async () => {});
    return onConfirmHandled;
  }

  it("shows the confirmation and starts nothing by itself", async () => {
    await mountConfirm();
    expect(screen.getByRole("alertdialog", { name: "Start the run?" })).toBeTruthy();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
  });

  it("Start in the confirmation calls StartRun once", async () => {
    const handled = await mountConfirm();
    const dialog = screen.getByRole("alertdialog", { name: "Start the run?" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Start" }));
    await vi.waitFor(() => expect(h.projects.StartRun).toHaveBeenCalledTimes(1));
    expect(h.projects.StartRun).toHaveBeenCalledWith(root, { small: false, stop_after_s: 0 });
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(handled).toHaveBeenCalledTimes(1);
  });

  it("Cancel never calls StartRun", async () => {
    const handled = await mountConfirm();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await act(async () => {});
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
    expect(handled).toHaveBeenCalledTimes(1);
  });

  it("without confirmRun there is no confirmation", async () => {
    await mount();
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(h.projects.StartRun).not.toHaveBeenCalled();
  });
});

describe("RunPanel of a project on this Mac", () => {
  const local = "/Users/me/app";
  const noLog = () => Object.assign(new Error("run.attach: no run has output here yet"), { cause: { code: "remote.protocol", params: { detail: "no run log" } } });

  it("says it runs on this Mac and starts the run there", async () => {
    render(<RunPanel root={local} server="local" running={false} />);
    await act(async () => {});
    expect(screen.getByRole("heading", { name: "Run" })).toBeTruthy();
    expect(screen.getByText("on this Mac")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    expect(await screen.findByRole("button", { name: "Stop run" })).toBeTruthy();
    expect(h.projects.StartRun).toHaveBeenCalledWith(local, { small: false, stop_after_s: 0 });
  });

  it("reports nothing when no run has written a log yet", async () => {
    h.projects.AttachRunOutput.mockRejectedValue(noLog());
    render(<RunPanel root={local} server="local" running={false} />);
    await act(async () => {});
    expect(h.projects.AttachRunOutput).toHaveBeenCalledWith(local, 0);
    expect(toasts.snapshot().visible).toEqual([]);
    expect(screen.getByText("No run output yet.")).toBeTruthy();
  });

  it("words a refusal for this project, not for a server", async () => {
    h.projects.StartRun.mockRejectedValue(
      Object.assign(new Error("an orch run is already running on this project (pid 4242)"), { cause: { code: "run.already_running", params: { pid: "4242", started: "10:00" } } }),
    );
    render(<RunPanel root={local} server="local" running={false} />);
    await act(async () => {});
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.length).toBe(1));
    expect(toasts.snapshot().visible[0]).toMatchObject({ kind: "error", code: "run.already_running", text: expect.stringContaining("in this project (pid 4242") });
    expect(toasts.snapshot().visible[0].text).not.toContain("server");
  });

  it("shows the Go side's own text for a local remote.protocol error", async () => {
    h.projects.StartRun.mockRejectedValue(
      Object.assign(new Error("/Users/me/app is not an orch project (no .orchestrator/)"), { cause: { code: "remote.protocol", params: { detail: "not an orch project" } } }),
    );
    render(<RunPanel root={local} server="local" running={false} />);
    await act(async () => {});
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    await vi.waitFor(() => expect(toasts.snapshot().visible.length).toBe(1));
    expect(toasts.snapshot().visible[0]).toMatchObject({ code: "remote.protocol", text: "/Users/me/app is not an orch project (no .orchestrator/)" });
  });
});

// The activity feed and the header: what the run did, from orch.db's events
// and the run's log, and where the run stands, from /api/now and
// /api/estimate — all off the project's in-process dashboard API.
describe("RunPanel's activity feed and summary", () => {
  const project = { project_id: "app", server: "ab12cd34" };
  const started = "2026-12-22T15:40:00Z";
  const api = (events: unknown[] = [], run: Record<string, unknown> = {}) =>
    vi.fn(async (url: string) => {
      const u = String(url);
      const body = u.startsWith("/r/ab12cd34/p/app/api/now")
        ? { run: { run_id: "9a2c5b4c-run", started_at: started, status: "live", ...run }, summary: { total: 12, done: 5 }, waiting_for_budget: [{ task_id: "A" }, { task_id: "B" }] }
        : u.startsWith("/r/ab12cd34/p/app/api/estimate")
          ? { tasks: ["C", "D"], cost_usd: 3.25, wall_s: 420 }
          : u.startsWith("/r/ab12cd34/p/app/api/events")
            ? { events }
            : null;
      return new Response(JSON.stringify(body), { status: body ? 200 : 404 });
    });
  const success = { ts: "2026-12-22T15:49:47Z", task_id: "F1.3.T1", event_type: "success", backend: "claude", raw: { run_id: "9a2c5b4c-run", extra: { cost_usd: 1.2, duration_s: 60 } } };

  async function mountFeed(onOpenTask = vi.fn()) {
    render(<RunPanel root={root} server="ab12cd34" running project={project} onOpenTask={onOpenTask} />);
    await act(async () => {});
    await act(async () => {});
    return onOpenTask;
  }
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  // A `--small` run leaves the normal tasks: the header must not count them.
  it.each([
    ["a live run of small tasks", { only_small: true }, "?only_small=true"],
    ["one that ended", { only_small: true, status: "ended" }, ""],
    ["a run with no such field", {}, ""],
  ])("asks what is left of %s", async (_, run, query) => {
    const fetched = api([], run);
    vi.stubGlobal("fetch", fetched);
    await mountFeed();
    const asked = fetched.mock.calls.map(([u]) => String(u)).filter((u) => u.includes("/api/estimate"));
    expect(asked[asked.length - 1]).toBe(`/r/ab12cd34/p/app/api/estimate${query}`);
  });

  it("titles the run by when it started, the run id in its tooltip, the server by name", async () => {
    vi.stubGlobal("fetch", api());
    await mountFeed();
    const time = new Intl.DateTimeFormat("en-US", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).format(new Date(started));
    const h3 = await screen.findByRole("heading", { name: `Run · started at ${time}` });
    expect(h3.getAttribute("title")).toContain("9a2c5b4c-run");
    expect(screen.getByText("on devbox")).toBeTruthy();
  });

  it("sums the run up: progress, spent against the estimate, time left, budget waits", async () => {
    vi.stubGlobal("fetch", api([success], { spent_usd: 1.5 }));
    await mountFeed();
    const bar = await screen.findByRole("progressbar");
    expect([bar.getAttribute("aria-valuenow"), bar.getAttribute("aria-valuemax")]).toEqual(["5", "12"]);
    expect(screen.getByText("5/12 tasks done")).toBeTruthy();
    expect(screen.getByText("$1.50 spent of ≈ $4.75")).toBeTruthy();
    expect(screen.getByText("≈ 7m left")).toBeTruthy();
    expect(screen.getByText("2 tasks waiting for budget")).toBeTruthy();
  });

  it("shows the log's lines as activity, the task a chip that opens it", async () => {
    vi.stubGlobal("fetch", api());
    const onOpenTask = await mountFeed();
    await output(
      [
        "estimate: ≈ 4 tasks · ≈ $4.45 (claude $4.45) · ≈ 7m with 8 slots (critical path 7m)",
        "2026/12/22 12:47:11 INFO not merging a dependency's branch: its PR is merged, so its work is in the base task=F1.3.T1 dep=F1.1.T3 pr=https://x/pull/4",
        "2026/12/22 12:47:13 INFO not merging a dependency's branch: its PR is merged, so its work is in the base task=F1.4.T1 dep=F1.1.T3 pr=https://x/pull/4",
        "",
      ].join("\n"),
      0,
    );
    await openFeed();
    const feed = screen.getByRole("list", { name: "Run activity" });
    expect(within(feed).getByText("2 tasks: dependency F1.1.T3 is already merged")).toBeTruthy();
    expect(within(feed).queryByText(/estimate:/)).toBeNull();
    fireEvent.click(within(feed).getByRole("button", { name: "F1.4.T1" }));
    expect(onOpenTask).toHaveBeenCalledWith("F1.4.T1");
  });

  it("shows the run's events from orch.db", async () => {
    vi.stubGlobal("fetch", api([success]));
    await mountFeed();
    await openFeed();
    const feed = screen.getByRole("list", { name: "Run activity" });
    expect(await within(feed).findByText("Agent finished")).toBeTruthy();
    expect(within(feed).getByRole("button", { name: "F1.3.T1" })).toBeTruthy();
  });

  // The header's state word, beside where the run is.
  const state = () => screen.getByText("on devbox").nextElementSibling?.textContent;
  async function mountEnded(run: Record<string, unknown>, running = false) {
    vi.stubGlobal("fetch", api([], run));
    render(<RunPanel root={root} server="ab12cd34" running={running} project={project} />);
    await act(async () => {});
    await act(async () => {});
    await screen.findByRole("progressbar");
  }

  it.each([
    ["finished", "Finished"],
    ["stopped", "Stopped"],
    ["stuck", "Stuck"],
    ["failed", "Failed"],
    ["died", "Died"],
  ])("says a run that ended %s is %s", async (reason, word) => {
    await mountEnded({ status: "ended", end_reason: reason });
    expect(state()).toBe(word);
    expect(screen.queryByTestId("run-end-detail")).toBeNull();
  });

  it("shows the end's detail below", async () => {
    await mountEnded({ status: "ended", end_reason: "stuck", end_detail: "T-1: no route" });
    expect(screen.getByTestId("run-end-detail").textContent).toBe("T-1: no route");
  });

  it("reads as before with no reason", async () => {
    await mountEnded({ status: "ended" });
    expect(state()).toBe("Stopped");
  });

  it("takes the server's word over the count of tasks in progress", async () => {
    await mountEnded({ status: "ended", end_reason: "died" }, true);
    expect(state()).toBe("Died");
    cleanup();
    await mountEnded({ status: "live" }, false);
    expect(state()).toBe("Running");
  });

  it("counts tasks in progress when the server gives no status", async () => {
    await mountEnded({ status: undefined }, true);
    expect(state()).toBe("Running");
  });

  it("keeps reading a live run with no task in progress, and says how it ended", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const run: Record<string, unknown> = { status: "live" };
    const fetch = api([], run);
    vi.stubGlobal("fetch", fetch);
    const panel = (running: boolean) => <RunPanel root={root} server="ab12cd34" running={running} project={project} />;
    const { rerender } = render(panel(true));
    const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
    await pass(100);
    rerender(panel(false)); // the PR waits on CI: nothing in progress, the run live
    await pass(100);
    expect(state()).toBe("Running");
    // One failed read does not end the polling.
    fetch.mockImplementationOnce(async () => new Response("", { status: 500 }));
    await pass(5_000);
    Object.assign(run, { status: "ended", end_reason: "failed" });
    await pass(10_000);
    expect(state()).toBe("Failed");
    const reads = fetch.mock.calls.length;
    await pass(60_000);
    expect(fetch.mock.calls.length).toBe(reads);
  });

  it("does not give a run just started the last one's end", async () => {
    const run: Record<string, unknown> = { status: "ended", end_reason: "failed", end_detail: "boom" };
    await mountEnded(run);
    await startFromSheet();
    await screen.findByRole("button", { name: "Stop run" });
    await act(async () => {});
    expect(state()).toBe("Running");
    expect(screen.queryByTestId("run-end-detail")).toBeNull();
  });

  // With a project, Start run opens the sheet first, and its Start starts.
  const startFromSheet = async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start run" }));
    fireEvent.click(within(await screen.findByRole("dialog", { name: "Before the run" })).getByRole("button", { name: "Start" }));
  };
  const button = (name: string) => screen.queryByRole("button", { name });
  const panel = (running: boolean) => <RunPanel root={root} server="ab12cd34" running={running} project={project} />;
  const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

  it("starts again after a run that died with a task in progress, and follows the new run", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const run: Record<string, unknown> = { status: "ended", end_reason: "died" };
    vi.stubGlobal("fetch", api([], run));
    render(panel(true));
    await pass(100);
    expect([state(), button("Stop run")]).toEqual(["Died", null]);
    await startFromSheet();
    await pass(100);
    expect(h.projects.StartRun).toHaveBeenCalledWith(root, { small: false, stop_after_s: 0 });
    expect(state()).toBe("Running");
    expect(button("Stop run")).toBeTruthy();
    fireEvent.click(button("View log")!);
    await output("new run\n", 0);
    Object.assign(run, { run_id: "new-run", status: "live", end_reason: undefined });
    await pass(5_000);
    expect(state()).toBe("Running");
    expect(screen.getByRole("log").textContent).toContain("new run");
    Object.assign(run, { status: "ended", end_reason: "finished" });
    await pass(5_000);
    expect(state()).toBe("Finished");
    expect(button("Start run")).toBeTruthy();
  });

  it("stops a live run with no task in progress", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const run: Record<string, unknown> = { status: "live" };
    vi.stubGlobal("fetch", api([], run));
    render(panel(false));
    await output("before the first answer\n", 0);
    await pass(100);
    fireEvent.click(button("View log")!);
    expect(screen.getByRole("log").textContent).toContain("before the first answer");
    expect(button("Start run")).toBeNull();
    fireEvent.click(button("Stop run")!);
    await pass(10_000);
    expect(h.projects.StopRun).toHaveBeenCalledWith(root, false);
    expect(state()).toBe("Stopping…");
    expect(button("Stop now")).toBeTruthy();
    expect(screen.getByRole("log").textContent).toContain("before the first answer");
    Object.assign(run, { status: "ended", end_reason: "stopped" });
    await pass(5_000);
    expect(state()).toBe("Stopped");
    expect([button("Stop now"), button("Start run") !== null]).toEqual([null, true]);
  });

  const denied = { ...success, extra: undefined, raw: { run_id: "9a2c5b4c-run", extra: { permission_denials: ["Bash(rm x)", "Bash(ls -la)"] } } };
  const rejected = { ts: "2026-12-22T15:50:00Z", task_id: "F1.3.T1", event_type: "verify_failed", raw: { run_id: "9a2c5b4c-run", extra: { reason: "the review blocks" } } };
  const toggle = () => screen.getByTestId("run-feed-toggle");

  it("folds the feed into one line: the latest event, and how many tasks were denied", async () => {
    vi.stubGlobal("fetch", api([denied, rejected]));
    await mountFeed();
    expect(toggle().getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByRole("list", { name: "Run activity" })).toBeNull();
    expect(toggle().textContent).toContain("F1.3.T1");
    expect(toggle().textContent).toContain("The local verify failed");
    expect(toggle().textContent).toContain("1 task with denied permissions");
    expect(screen.queryByText(/Bash\(rm x\)/)).toBeNull();
  });

  it("opens to one line per event, the commands behind show commands, a failed verify's reason in sight", async () => {
    vi.stubGlobal("fetch", api([denied, rejected]));
    await mountFeed();
    fireEvent.click(toggle());
    const feed = screen.getByRole("list", { name: "Run activity" });
    expect(within(feed).getByText("had 2 denied calls")).toBeTruthy();
    expect(within(feed).getByText("the review blocks")).toBeTruthy();
    expect(within(feed).queryByText(/Bash\(rm x\)/)).toBeNull();
    const show = within(feed).getByRole("button", { name: "show commands" });
    fireEvent.click(show);
    expect(show.getAttribute("aria-expanded")).toBe("true");
    expect(within(feed).getByText("Bash(rm x)")).toBeTruthy();
    expect(within(feed).getByText("Bash(ls -la)")).toBeTruthy();
    fireEvent.click(within(feed).getByRole("button", { name: "hide commands" }));
    expect(within(feed).queryByText("Bash(rm x)")).toBeNull();
  });

  it("remembers that the feed was left open", async () => {
    vi.stubGlobal("fetch", api([success]));
    await mountFeed();
    fireEvent.click(toggle());
    cleanup();
    await mountFeed();
    expect(toggle().getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByRole("list", { name: "Run activity" })).toBeTruthy();
  });

  it("opening the feed closes the log, and never claims to be open behind it", async () => {
    vi.stubGlobal("fetch", api([success]));
    await mountFeed();
    fireEvent.click(toggle());
    fireEvent.click(screen.getByRole("button", { name: "View log" }));
    expect(toggle().getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(toggle());
    expect(screen.queryByRole("log")).toBeNull();
    expect(toggle().getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByRole("list", { name: "Run activity" })).toBeTruthy();
  });

  it("keeps a failed task in the folded line after later events, until it succeeds", async () => {
    const later = { ...success, task_id: "F9.T9", event_type: "dispatch", ts: "2026-12-22T16:00:00Z" };
    vi.stubGlobal("fetch", api([rejected, denied, later]));
    await mountFeed();
    const line = toggle().textContent ?? "";
    expect(line).toContain("1 task failed");
    expect(line.indexOf("1 task failed")).toBeLessThan(line.indexOf("denied permissions"));
  });

  it("shows the log instead of the open feed: one scroll at a time", async () => {
    vi.stubGlobal("fetch", api([success]));
    await mountFeed();
    fireEvent.click(toggle());
    fireEvent.click(screen.getByRole("button", { name: "View log" }));
    expect(screen.queryByRole("list", { name: "Run activity" })).toBeNull();
    expect(screen.getByRole("log")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Hide log" }));
    expect(screen.getByRole("list", { name: "Run activity" })).toBeTruthy();
  });

  // The board polls every 10 s; the run panel sees a dispatch or an outcome first.
  it("asks for the tasks again when the run shows a dispatch or an outcome, and only then", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const events: unknown[] = [];
    vi.stubGlobal("fetch", api(events));
    const stale = vi.fn();
    render(<RunPanel root={root} server="ab12cd34" running project={project} onBoardStale={stale} />);
    const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
    await pass(100);
    expect(stale).not.toHaveBeenCalled();
    events.push({ ...success, event_type: "dispatch" });
    await pass(5_000);
    expect(stale).toHaveBeenCalledTimes(1);
    await pass(10_000);
    expect(stale).toHaveBeenCalledTimes(1);
    events.push(success);
    await pass(5_000);
    expect(stale).toHaveBeenCalledTimes(2);
  });

  it("View log shows the raw output and hides it again", async () => {
    vi.stubGlobal("fetch", api());
    await mountFeed();
    await output("2026/12/22 12:47:11 WARN raw line task=T\n", 0);
    const toggle = screen.getByRole("button", { name: "View log" });
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(toggle);
    expect(screen.getByRole("log").textContent).toContain("2026/12/22 12:47:11 WARN raw line task=T");
    fireEvent.click(screen.getByRole("button", { name: "Hide log" }));
    expect(screen.queryByRole("log")).toBeNull();
  });
});
