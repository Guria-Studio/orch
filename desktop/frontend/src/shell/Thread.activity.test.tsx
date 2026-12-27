// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Conversation, Item } from "../chat";

// The agent's work in the thread: tool calls and the plan are light inline
// rows (no boxes), consecutive calls fold under one summary row, and what must
// stand out (a permission request, an error) stays a card.
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  ChatService: { ConnectedAgents: vi.fn().mockResolvedValue([]), Answer: vi.fn(), State: vi.fn().mockResolvedValue(null) },
  Files: { FindMentions: vi.fn(), List: vi.fn(), Image: vi.fn(), Machine: vi.fn().mockResolvedValue(""), Checkout: vi.fn().mockResolvedValue(null) },
}));
vi.mock("@wailsio/runtime", () => ({ Clipboard: {}, Events: { On: () => () => {} }, Create: { Events: {} }, Call: { ByName: vi.fn() } }));
vi.mock("../remoteTerminals", () => ({ openHome: vi.fn(), attach: vi.fn(), detach: vi.fn() }));

import { Thread } from "./Thread";

afterEach(cleanup);

const conv = (items: Item[], busy = false): Conversation => ({
  id: "c1", projectId: "p", root: "/r", agent: "Claude", version: "1", options: [], title: "t", items, busy,
});
const view = (items: Item[], busy = false) =>
  render(<Thread conversation={conv(items, busy)} onSend={async () => {}} onCancel={() => {}} onOpenFile={() => {}} />);

const tool = (id: string, toolKind: string | undefined, status = "completed", title = "Read /r/a" + id + ".go", body: Extract<Item, { kind: "tool" }>["body"] = []): Item => ({
  kind: "tool", id, title, status, body, toolKind,
});
const diff = { type: "diff" as const, path: "/r/a.go", oldText: "a\n", newText: "b\n" };
const out = { type: "text" as const, text: "hello output" };
const user: Item = { kind: "user", text: "go" };
const hasCard = (el: Element | null) => !!el?.closest(".rounded-lg.border");

describe("a tool call", () => {
  it("is one row with the kind's verb and its argument in monospace, not a bordered card", () => {
    view([user, tool("1", "read", "completed", "Read /r/a.go", [out])]);
    const row = screen.getByRole("button", { name: /Read/ });
    expect(row.textContent).toContain("Read");
    const arg = within(row).getByText("/r/a.go");
    expect(arg.className).toContain("font-mono");
    expect(hasCard(row)).toBe(false);
    expect(row.closest("details")).toBeNull();
  });

  it.each([
    ["in_progress", "Running", "motion-safe:animate-pulse"],
    ["completed", "Completed", "bg-emerald-500"],
    ["failed", "Failed", "bg-red-500"],
  ])("shows a %s status as a dot plus screen-reader text", (status, text, cls) => {
    view([user, tool("1", "read", status, "Read /r/a.go", [out])], status === "in_progress");
    const row = screen.getByRole("button", { name: /Read/ });
    const sr = within(row).getByText(text);
    expect(sr.className).toContain("sr-only");
    const dot = row.querySelector("[data-status-dot]");
    expect(dot?.getAttribute("aria-hidden")).toBe("true");
    expect(dot?.className).toContain(cls);
  });

  it("expands its output below the row, behind a left rule", () => {
    view([user, tool("1", "execute", "completed", "ls", [out])]);
    const row = screen.getByRole("button", { name: /Run/ });
    expect(row.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText("hello output")).toBeNull();
    fireEvent.click(row);
    expect(row.getAttribute("aria-expanded")).toBe("true");
    const body = document.getElementById(row.getAttribute("aria-controls")!)!;
    expect(body.className).toContain("border-l");
    expect(within(body).getByText("hello output")).toBeTruthy();
    expect(hasCard(body)).toBe(false);
  });

  it("opens by default when it carries a diff", () => {
    view([user, tool("1", "edit", "completed", "Edit /r/a.go", [diff])]);
    const row = screen.getByRole("button", { name: /Edit/ });
    expect(row.getAttribute("aria-expanded")).toBe("true");
  });
});

describe("the plan", () => {
  it("is a borderless list that marks each entry's state", () => {
    view([user, { kind: "plan", entries: [{ content: "Plan it", status: "completed" }, { content: "Build it", status: "in_progress" }, { content: "Ship it", status: "pending" }] }]);
    const list = screen.getByRole("list");
    expect(list.className).not.toMatch(/\bborder\b/);
    expect(list.className).not.toContain("rounded-lg");
    const [done, doing, todo] = within(list).getAllByRole("listitem");
    expect(done.className).toContain("line-through");
    expect(within(done).getByText("Completed").className).toContain("sr-only");
    expect(within(doing).getByText("In progress").className).toContain("sr-only");
    expect(doing.className).toContain("font-medium");
    expect(doing.querySelector(".animate-spin")).toBeNull();
    expect(within(todo).getByText("Pending").className).toContain("sr-only");
    expect(todo.className).not.toContain("line-through");
  });
});

describe("a run of tool calls", () => {
  const run = [user, tool("1", "read"), tool("2", "read"), tool("3", "read"), tool("4", "execute", "completed", "ls"), tool("5", "edit", "completed", "Edit /r/b.go")];

  it("folds into one summary row with counts per kind, not a card", () => {
    view(run);
    const head = screen.getByRole("button", { name: /Read 3 files, ran 1 command and edited 1 file/ });
    expect(hasCard(head)).toBe(false);
    expect(head.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText("/r/a1.go")).toBeNull();
    fireEvent.click(head);
    expect(head.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByText("/r/a1.go")).toBeTruthy();
    const body = document.getElementById(head.getAttribute("aria-controls")!)!;
    expect(body.className).toContain("border-l");
  });

  it("uses the singular for one of a kind", () => {
    view([user, tool("1", "read"), tool("2", "execute", "completed", "ls")]);
    expect(screen.getByRole("button", { name: /Read 1 file and ran 1 command/ })).toBeTruthy();
  });

  it("is broken by any other item between the calls", () => {
    view([user, tool("1", "read"), { kind: "agent", text: "so far so good" }, tool("2", "read")]);
    expect(screen.queryByRole("button", { name: /files/ })).toBeNull();
    // two rows of their own (no output, so plain rows rather than toggles)
    expect(screen.getAllByText("Read")).toHaveLength(2);
    expect(screen.getByText("/r/a1.go")).toBeTruthy();
    expect(screen.getByText("/r/a2.go")).toBeTruthy();
  });

  it("shows failed as its status when a call failed", () => {
    view([user, tool("1", "read"), tool("2", "read", "failed")]);
    const head = screen.getByRole("button", { name: /Read 2 files/ });
    expect(within(head).getByText("Failed").className).toContain("sr-only");
    expect(head.querySelector("[data-status-dot]")?.className).toContain("bg-red-500");
  });

  it("is running while a call runs, and keeps the call running now in view under the summary", () => {
    view([user, tool("1", "read"), tool("2", "execute", "in_progress", "pnpm test")], true);
    const head = screen.getByRole("button", { name: /Reading 1 file and running 1 command/ });
    expect(head.getAttribute("aria-expanded")).toBe("false");
    expect(within(head).getByText("Running").className).toContain("sr-only");
    expect(head.querySelector("[data-status-dot]")?.className).toContain("motion-safe:animate-pulse");
    // the current action, but not the finished one
    expect(screen.getByText("pnpm test")).toBeTruthy();
    expect(screen.queryByText("/r/a1.go")).toBeNull();
  });

  it("opens by default when one of its calls carries a diff", () => {
    view([user, tool("1", "read"), tool("2", "edit", "completed", "Edit /r/a.go", [diff])]);
    const head = screen.getByRole("button", { name: /Read 1 file and edited 1 file/ });
    expect(head.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByRole("button", { name: /^Edit \/r\/a\.go/ }).getAttribute("aria-expanded")).toBe("true");
  });
});

describe("what must stand out", () => {
  it("keeps a permission request and an error as cards", () => {
    view([user, { kind: "permission", id: "p1", title: "Allow rm?", options: [{ optionId: "a", name: "Allow", kind: "allow_once" }], done: false }, { kind: "error", text: "boom" }]);
    expect(screen.getByText("Allow rm?").closest(".rounded-lg.border")).not.toBeNull();
    expect(screen.getByText("boom").className).toContain("border");
    expect(screen.getByText("boom").className).toContain("rounded-md");
  });
});

// jsdom has no layout, so these pin the classes that do the wrapping: without
// them a long URL widens the bubble past the column and its start is hidden.
describe("a long unbroken text", () => {
  const long = "curl https://example.com/" + "a".repeat(400) + "\n\n  -o out";

  it("wraps inside the person's bubble, the text as it was sent", () => {
    const { container } = view([{ kind: "user", text: long }]);
    const bubble = container.querySelector(".rounded-br-md")!;
    const body = screen.getByText(/^curl/);
    expect(body.textContent).toBe(long);
    expect(body.classList).toContain("break-words");
    expect(body.classList).toContain("whitespace-pre-wrap");
    expect(bubble.classList).toContain("max-w-full");
  });

  it("wraps in the agent's answer, thinking, the plan and a permission card", () => {
    view([
      { kind: "thought", text: "thought " + long },
      { kind: "agent", text: "[link](https://example.com)" },
      { kind: "plan", entries: [{ content: "step one", status: "pending" }] },
      { kind: "permission", id: "p", title: "Run it", done: false, options: [{ optionId: "a", name: "Always allow it", kind: "allow_always" }] },
    ]);
    expect(screen.getByText(/^thought curl/).classList).toContain("break-words");
    expect(screen.getByText("link").closest(".prose")!.className).toContain("prose-a:wrap-anywhere");
    expect(screen.getByText("step one").closest("li")!.classList).toContain("wrap-anywhere");
    expect(screen.getByText("Run it").classList).toContain("break-words");
    expect(screen.getByRole("button", { name: "Always allow it" }).classList).toContain("max-w-full");
  });
});

// jsdom has no layout: the height a message is drawn at is stubbed, at 20px a
// line. The scroll positions were measured in a real browser.
describe("a long message of the person's", () => {
  const drawn = (lines: number) => vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(lines * 20);
  const text = "first\n" + "more\n".repeat(30) + "last";
  afterEach(() => vi.restoreAllMocks());

  it("folds past 14 drawn lines, opens and folds again, the text whole all along", () => {
    drawn(15);
    view([{ kind: "user", text }]);
    const body = screen.getByText(/^first/);
    const button = screen.getByRole("button", { name: "Show all" });
    const clip = document.getElementById(button.getAttribute("aria-controls")!)!;
    expect(button.getAttribute("aria-expanded")).toBe("false");
    expect(clip.classList).toContain("max-h-50");
    expect(body.textContent).toBe(text);
    fireEvent.click(button);
    expect(screen.getByRole("button", { name: "Show less" }).getAttribute("aria-expanded")).toBe("true");
    expect(clip.classList).not.toContain("max-h-50");
    fireEvent.click(screen.getByRole("button", { name: "Show less" }));
    expect(clip.classList).toContain("max-h-50");
  });

  it("is left whole at 14 lines", () => {
    drawn(14);
    view([{ kind: "user", text }]);
    expect(screen.queryByRole("button", { name: "Show all" })).toBeNull();
  });

  it("stops following the end of the thread when opened", () => {
    drawn(40);
    view([{ kind: "user", text }]);
    Object.defineProperty(document.querySelector("[data-thread-scroller]")!, "scrollHeight", { value: 2000 });
    fireEvent.click(screen.getByRole("button", { name: "Show all" }));
    expect(screen.getByRole("button", { name: "Jump to latest" })).toBeTruthy();
  });
});
