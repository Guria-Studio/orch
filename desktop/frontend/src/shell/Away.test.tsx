// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Absence } from "../absence";
import type { Workspace } from "../api";
import { setLanguage } from "../i18n";
import { AwayCard } from "./Away";
import { Home } from "./Home";

afterEach(() => {
  cleanup();
  setLanguage("en");
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const since = Date.parse("2026-12-26T12:00:00Z");
const ws = (id: string, tasks: { id: string; title: string }[] = []): Workspace => ({
  root: `/code/${id}`,
  name: id,
  project: { project_id: id, project_name: id, root: `/code/${id}`, available: true, in_progress: 0, blocked: 0, done: 0, tasks: tasks as never },
});
const absent = (...ids: string[]): Absence => new Map(ids.map((id) => [`/p/${id}`, { since }]));
const ev = (event_type: string, task_id: string, extra: Record<string, unknown> = {}) => ({ ts: "2026-12-26T12:30:00Z", event_type, task_id, raw: { extra } });
type Answer = { events?: unknown[]; tasks?: unknown[] };
const serve = (by: Record<string, Answer>) => {
  const read = vi.fn(async (url: string) => {
    const [, id, what] = /^\/p\/([^/]+)\/api\/(events|tasks)/.exec(url) ?? [];
    const body = by[id];
    return { ok: !!body && !!what, json: async () => ({ events: body?.events ?? [], tasks: body?.tasks ?? [] }) };
  });
  vi.stubGlobal("fetch", read);
  return read;
};
const handed = (...ids: string[]) => ({ events: ids.map((id) => ev("escalate", id, { cause: "ci" })) });

function Card({ absence, workspaces, onOpenTask = () => {} }: { absence: Absence; workspaces: Workspace[]; onOpenTask?: (p: string, t: string) => void }) {
  const [shown, setShown] = useState<Absence | null>(absence);
  return shown && <AwayCard absence={shown} workspaces={workspaces} onOpenTask={onOpenTask} onDismiss={() => setShown(null)} />;
}
const card = () => screen.findByRole("region", { name: "While you were away" });
const flush = () => act(async () => void (await new Promise((r) => setTimeout(r, 0))));

describe("the card of what happened while away", () => {
  it("says it per project, and a press opens the task", async () => {
    serve({
      app: { events: [ev("pr_merged", "T1"), ev("block", "T2"), ev("run_ended", "-", { reason: "stopped" })], tasks: [{ id: "T1", status: "done" }, { id: "T2", status: "blocked" }] },
      web: { events: [ev("escalate", "W1", { cause: "stalled" }), ev("route_paused", "W1", { server: "http://a:1" }), ev("route_paused", "W1", { server: "http://b:1" }), ev("route_resumed", "W1", { server: "http://b:1" })] },
    });
    const open = vi.fn();
    render(<Card absence={absent("app", "web")} workspaces={[ws("app", [{ id: "T1", title: "Sign in" }]), ws("web")]} onOpenTask={open} />);
    const region = await card();
    await flush();
    const text = region.textContent!;
    for (const words of ["Finished: 1", "Blocked:", "Handed over:", "The run ended: stopped", "Model server not available: http://a:1", "Model server was not available for a while: http://b:1"]) expect(text).toContain(words);
    expect(screen.getByRole("button", { name: "T1" }).getAttribute("title")).toBe("Sign in");
    fireEvent.click(screen.getByRole("button", { name: "W1" })); // not in the project's tasks any more
    expect(open).toHaveBeenCalledWith("/p/web", "W1");
  });

  // As /api/events serves an outcome: priced_usd by the table, or unpriced.
  const won = (id: string, usd?: number) => ev("success", id, usd === undefined ? { unpriced: true } : { cost_usd: usd, priced_usd: usd });

  it("says what the attempts finished while away cost", async () => {
    const before = { ...won("T0", 9), ts: "2026-12-26T11:00:00Z" };
    serve({ app: { events: [before, won("T1", 0.5), won("T2", 0.25), ev("dispatch", "T3")] } });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    const region = await card();
    expect(region.textContent).toContain("Cost: $0.75");
    expect(region.textContent).not.toContain("Not priced");
  });

  it("adds up every attempt that ended, however it ended, and the table's price for one nobody billed", async () => {
    const ended = (type: string, id: string, usd: number, more: Record<string, unknown> = {}) => ev(type, id, { cost_usd: 0, priced_usd: usd, ...more });
    serve({ app: { events: [
      ended("success", "T1", 1), ended("fail", "T2", 0.5), ended("timeout", "T3", 0.25),
      ended("operator_stop", "T4", 0.125, { stopped: "attempt" }),
      // Neither is an attempt: the request to stop, and the verdict that blocks.
      ev("operator_stop", "T5", { requested_by: "me" }),
      ev("fail", "T2", { verdict: true }),
    ] } });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    const region = await card();
    expect(region.textContent).toContain("Cost: $1.88");
    expect(region.textContent).not.toMatch(/priced|incomplete/);
  });

  it("says the figure is incomplete when an attempt has no recorded cost", async () => {
    serve({ app: { events: [ev("success", "T1", { cost_usd: 0.5 }), ev("fail", "T2")] } });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    const region = await card();
    expect(region.textContent).toContain("Cost: $0.50");
    expect(region.textContent).toContain("Incomplete: some attempts have no recorded cost");
  });

  it("adds the reviews, so the total is the one orch status gives", async () => {
    serve({ app: { events: [
      won("T1", 0.5),
      ev("verify_passed", "T1", { reviewer: "codex", review_spend: [{}], priced_usd: 0.25 }),
      ev("verify_failed", "T2", { review_spend: [{}, {}], priced_usd: 0.25, unpriced_reviews: 1 }),
      ev("verify_passed", "T3", { reviewer: "", review_spend: [] }),
    ] } });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    const region = await card();
    expect(region.textContent).toContain("Cost: $1.00Not priced: 1 attempt");
    expect(region.textContent).not.toContain("Incomplete");
  });

  it("says the figure is incomplete for a review recorded without its cost", async () => {
    serve({ app: { events: [won("T1", 0.5), ev("verify_passed", "T1", { reviewer: "codex" })] } });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    expect((await card()).textContent).toContain("Incomplete: some attempts have no recorded cost");
  });

  it("counts the attempts it has no price for, and never says 0 for them", async () => {
    serve({ app: { events: [won("T1"), won("T2")] }, web: { events: [won("W1", 0.5), ev("fail", "W2", { unpriced: true })] } });
    render(<Card absence={absent("app", "web")} workspaces={[ws("app"), ws("web")]} />);
    const region = await card();
    await flush();
    const text = region.textContent!;
    expect(text).toContain("Not priced: 2 attempts");
    expect(text).not.toContain("Incomplete");
    expect(text).toContain("Cost: $0.50Not priced: 1 attempt");
    expect(text).not.toContain("$0.00");
  });

  it("says neither when no attempt finished", async () => {
    serve({ app: handed("T1") });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    expect((await card()).textContent).not.toMatch(/Cost|priced/);
  });

  it.each([
    ["es", "Costo: ", "Sin precio: 2 intentos"],
    ["pt", "Custo: ", "Sem preço: 2 tentativas"],
  ] as const)("says it in %s", async (lang, cost, unpriced) => {
    setLanguage(lang);
    serve({ app: { events: [won("T1", 0.5), won("T2"), won("T3")] } });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    const region = await screen.findByRole("region");
    expect(region.textContent).toContain(cost);
    expect(region.textContent).toContain(unpriced);
  });

  it("names five tasks and counts the other two", async () => {
    serve({ app: handed("T1", "T2", "T3", "T4", "T5", "T6", "T7") });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    const region = await card();
    expect(within(region).getAllByRole("button", { name: /^T\d$/ })).toHaveLength(5);
    expect(within(region).getByText("+2")).toBeTruthy();
  });

  it("is gone once dismissed", async () => {
    serve({ app: handed("T1") });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    fireEvent.click(await screen.findByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("region")).toBeNull();
  });

  it("is not there when nothing happened", async () => {
    const read = serve({ app: { events: [ev("dispatch", "T1")] } });
    const { container } = render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    await flush();
    expect(read).toHaveBeenCalledTimes(2);
    expect(container.textContent).toBe("");
  });

  it.each([
    ["en", "finished", "The run ended: finished"],
    ["es", "stuck", "La ejecución terminó: atascada"],
    ["pt", "failed", "A execução terminou: falhou"],
    ["en", "brand_new", "The run ended"],
    ["es", "", "La ejecución acabó"],
  ] as const)("says a run's end in words (%s, %j)", async (lang, reason, line) => {
    setLanguage(lang);
    serve({ app: { events: [ev("run_ended", "-", { reason })] } });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    expect(await screen.findByText(line)).toBeTruthy();
  });

  it("says the cap instead of the run's end, in one line", async () => {
    serve({ app: { events: [ev("handover_capped", "T1"), ev("run_ended", "-", { reason: "stopped" })] } });
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    expect(await screen.findByText("The run stopped at the hand-over cap")).toBeTruthy();
    expect(screen.queryByText(/The run ended/)).toBeNull();
  });

  it("shows the others when one project fails or does not answer", async () => {
    const ok = serve({ app: handed("T1") });
    vi.stubGlobal("fetch", (url: string) => (url.startsWith("/p/slow/") ? new Promise(() => {}) : ok(url)));
    render(<Card absence={absent("slow", "gone", "app")} workspaces={[ws("slow"), ws("gone"), ws("app")]} />);
    const region = await card();
    expect(within(region).getByText("app")).toBeTruthy();
    expect(within(region).queryByText("gone")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("reads thirty projects a few at a time", async () => {
    const ids = Array.from({ length: 30 }, (_, i) => `p${i}`);
    let now = 0;
    let most = 0;
    const read = vi.fn(async () => {
      most = Math.max(most, ++now);
      await new Promise((r) => setTimeout(r, 0));
      now--;
      return { ok: true, json: async () => ({ events: [ev("escalate", "T1", { cause: "ci" })], tasks: [] }) };
    });
    vi.stubGlobal("fetch", read);
    render(<Card absence={absent(...ids)} workspaces={ids.map((id) => ws(id))} />);
    await vi.waitFor(() => expect(screen.getAllByRole("button", { name: "T1" })).toHaveLength(30));
    expect(read).toHaveBeenCalledTimes(60);
    expect(most).toBeLessThanOrEqual(8);
  });

  it("asks again for a project that did not answer, as a server does after a sleep", async () => {
    vi.useFakeTimers();
    let up = false;
    const ok = serve({ app: handed("T1") });
    vi.stubGlobal("fetch", async (url: string) => (up ? ok(url) : { ok: false }));
    render(<Card absence={absent("app")} workspaces={[ws("app")]} />);
    await act(async () => void (await vi.advanceTimersByTimeAsync(0)));
    up = true;
    await act(async () => void (await vi.advanceTimersByTimeAsync(60_000)));
    expect(screen.getByRole("button", { name: "T1" })).toBeTruthy();
  });

  it("is at the top of Home, and coming back to Home reads nothing again", async () => {
    const read = serve({ app: handed("T1") });
    const absence = absent("app");
    const home = () => (
      <Home workspaces={[ws("app")]} conversations={[]} chatOrder={[]} onInit={() => {}} onOpenFolder={() => {}} onOpenTask={() => {}} onOpenChat={() => {}} absence={absence} onDismissAway={() => {}} />
    );
    const calls = () => read.mock.calls.filter(([url]) => /api\/(events|tasks)/.test(url)).length;
    const first = render(home());
    await card();
    first.unmount();
    render(home());
    await card();
    expect(calls()).toBe(2);
  });
});
