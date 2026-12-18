// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { CLIUsage } from "../models";

const h = vi.hoisted(() => ({ usage: vi.fn(), spend: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Projects: { CLIUsage: h.usage, UsageSpend: h.spend },
}));

import { Usage } from "./Usage";

const cli = (id: string, utilization: number | null): CLIUsage =>
  ({ id, name: id, via: "", detected: true, off: false, asOf: "", note: "", windows: utilization === null ? [] : [{ window: "five_hour", utilization, resets_at: 0 }] }) as unknown as CLIUsage;

// Eight backends, the count that made the folded rings wrap (#842).
const ALL: [string, number | null][] = [
  ["claude", 0.4],
  ["codex", 0.82],
  ["opencode", null],
  ["gemini", 0],
  ["agy", null],
  ["muse", 0.1],
  ["pi", null],
  ["kimi", 0.55],
];

beforeEach(() => {
  localStorage.setItem("orch.usage.collapsed", "1");
  h.usage.mockResolvedValue(ALL.map(([id, u]) => cli(id, u)));
  h.spend.mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.clearAllMocks();
});

const classes = (el: Element) => (el.getAttribute("class") ?? "").split(/\s+/);

describe("Usage, folded with every provider", () => {
  it("shows one summary ring, the provider closest to its limit, and how many others", async () => {
    render(<Usage projectIds={[]} />);
    const summary = await screen.findByRole("button", { name: /^Usage: codex at 82%, 7 other providers$/ });
    expect(summary.getAttribute("aria-haspopup")).toBe("dialog");
    expect(summary.textContent).toContain("+7");
    // One ring whatever the number of providers: nothing wraps.
    expect(summary.querySelectorAll("svg circle[stroke-dasharray]")).toHaveLength(1);
    expect(summary.querySelector("[aria-hidden] [aria-label=Codex]")).toBeTruthy();
    expect(document.querySelector(".flex-wrap")).toBeNull();
  });

  it("opens a list of every provider by usage, the ones without a number last and dimmed", async () => {
    render(<Usage projectIds={[]} />);
    const summary = await screen.findByRole("button", { name: /^Usage: codex/ });
    expect(summary.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(summary);
    expect(summary.getAttribute("aria-expanded")).toBe("true");
    const dialog = screen.getByRole("dialog", { name: "CLI usage" });
    const rows = within(dialog).getAllByRole("listitem");
    expect(rows.map((r) => r.dataset.cli)).toEqual(["codex", "kimi", "claude", "muse", "opencode", "gemini", "agy", "pi"]);
    expect(rows.map((r) => classes(r).includes("opacity-50"))).toEqual([false, false, false, false, true, true, true, true]);
    expect(rows[0].textContent).toContain("82%");
    expect(document.activeElement).toBe(dialog);
  });

  it("closes the list on Escape and gives the focus back to the ring", async () => {
    render(<Usage projectIds={[]} />);
    const summary = await screen.findByRole("button", { name: /^Usage: codex/ });
    fireEvent.click(summary);
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(summary);
  });

  it("hides the visible label but keeps it as the toggle's accessible name", async () => {
    render(<Usage projectIds={[]} />);
    const button = await screen.findByRole("button", { name: "Usage" });
    expect(classes(button)).toContain("min-h-7");
    const label = [...button.querySelectorAll("span")].find((s) => s.textContent === "Usage");
    expect(label).toBeTruthy();
    expect(classes(label!)).toContain("sr-only");
  });

  it("shows the label once unfolded, and the cards in the same order as the list", async () => {
    localStorage.setItem("orch.usage.collapsed", "0");
    render(<Usage projectIds={[]} />);
    const button = await screen.findByRole("button", { name: "Usage" });
    const label = [...button.querySelectorAll("span")].find((s) => s.textContent === "Usage");
    expect(label).toBeTruthy();
    expect(classes(label!)).not.toContain("sr-only");
    expect(screen.queryByRole("button", { name: /^Usage: / })).toBeNull();
    const cards = [...document.querySelectorAll("li[id^=usage-card-]")].map((li) => li.id.replace("usage-card-", ""));
    expect(cards).toEqual(["codex", "kimi", "claude", "muse", "opencode", "gemini", "agy", "pi"]);
  });
});
