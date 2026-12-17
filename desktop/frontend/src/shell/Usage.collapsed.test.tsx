// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { CLIUsage } from "../models";

const h = vi.hoisted(() => ({ usage: vi.fn(), spend: vi.fn() }));
vi.mock("../../bindings/github.com/Guria-Studio/orch/desktop", () => ({
  Projects: { CLIUsage: h.usage, UsageSpend: h.spend },
}));

import { Usage } from "./Usage";

const cli = (id: string): CLIUsage =>
  ({ id, name: id, via: "", detected: true, off: false, asOf: "", note: "", windows: [{ window: "five_hour", utilization: 0.4, resets_at: 0 }] }) as unknown as CLIUsage;

beforeEach(() => {
  localStorage.setItem("orch.usage.collapsed", "1");
  h.usage.mockResolvedValue(["claude", "codex", "opencode", "gemini", "agy", "muse"].map(cli));
  h.spend.mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
  localStorage.clear();
  vi.clearAllMocks();
});

const classes = (el: Element) => (el.getAttribute("class") ?? "").split(/\s+/);

describe("Usage, folded with every provider", () => {
  it("lets the rings wrap and the header grow instead of overflowing", async () => {
    render(<Usage projectIds={[]} />);
    const button = await screen.findByRole("button", { name: /^Usage/ });
    expect(classes(button)).toContain("min-h-7");
    expect(classes(button)).not.toContain("h-7");
    const rings = screen.getAllByRole("img")[0].parentElement!;
    expect(rings.querySelectorAll('[role="img"]')).toHaveLength(6);
    expect(classes(rings)).toContain("flex-wrap");
  });

  it("hides the visible label but keeps it as the button's accessible name", async () => {
    render(<Usage projectIds={[]} />);
    const button = await screen.findByRole("button", { name: /^Usage/ });
    const label = [...button.querySelectorAll("span")].find((s) => s.textContent === "Usage");
    expect(label).toBeTruthy();
    expect(classes(label!)).toContain("sr-only");
  });

  it("shows the label as before once unfolded", async () => {
    localStorage.setItem("orch.usage.collapsed", "0");
    render(<Usage projectIds={[]} />);
    const button = await screen.findByRole("button", { name: "Usage" });
    const label = [...button.querySelectorAll("span")].find((s) => s.textContent === "Usage");
    expect(label).toBeTruthy();
    expect(classes(label!)).not.toContain("sr-only");
  });
});
