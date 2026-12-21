// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { setLanguage } from "../../i18n";
import type { CLISpend, SpendTotals } from "../../models";
import type { FooterActions } from "../StatusBar";
import { SpendItem } from "./SpendItem";

afterEach(() => {
  cleanup();
  setLanguage("en");
});

const tot = (cost: number): SpendTotals => ({ cost, tokensIn: 0, tokensOut: 0, tokensCache: 0, currency: "USD" });
const cli = (over: Partial<CLISpend> = {}): CLISpend => ({
  cli: "pi",
  mode: "api",
  sharesQuotaWith: [],
  today: tot(0),
  week: tot(0),
  todayFrom: "",
  weekFrom: "",
  costKnown: true,
  estimated: false,
  unpricedModels: [],
  lastAt: "",
  budget: null,
  partial: false,
  error: "",
  ...over,
});
const budget = (weekly: number) => ({ weekly, currency: "USD" });
const actions = () => ({ revealUsage: vi.fn() }) as unknown as FooterActions & { revealUsage: ReturnType<typeof vi.fn> };

// 18.40 of a 20 budget (92 %) plus a 30 budget unspent: "$18.40 / $50 wk".
const atLimit = [cli({ week: tot(18.4), budget: budget(20) }), cli({ cli: "opencode", budget: budget(30) })];

describe("SpendItem", () => {
  it("renders the week against the budget with the level in its accessible name", () => {
    render(<SpendItem spend={atLimit} actions={actions()} />);
    const button = screen.getByRole("button", { name: /at limit/ });
    expect(button.textContent).toBe("$18.40 / $50 wk");
  });

  it("reveals the first api CLI when activated", () => {
    const a = actions();
    render(<SpendItem spend={atLimit} actions={a} />);
    fireEvent.click(screen.getByRole("button"));
    expect(a.revealUsage).toHaveBeenCalledWith("pi");
  });

  it("renders today and week without a budget", () => {
    render(<SpendItem spend={[cli({ today: tot(3.2), week: tot(18.4) })]} actions={actions()} />);
    expect(screen.getByRole("button").textContent).toBe("$3.20 today · $18.40 wk");
  });

  it("renders a dash with the reason as title on error", () => {
    render(<SpendItem spend={[cli({ error: "no database" })]} actions={actions()} />);
    const button = screen.getByRole("button");
    expect(button.textContent).toBe("—");
    expect(button.getAttribute("title")).toBe("no database");
  });

  it("renders nothing without an api CLI", () => {
    const { container } = render(<SpendItem spend={[cli({ mode: "subscription" })]} actions={actions()} />);
    expect(container.firstChild).toBeNull();
  });

  it("uses the es money format", () => {
    setLanguage("es");
    render(<SpendItem spend={[cli({ today: tot(3.2), week: tot(18.4) })]} actions={actions()} />);
    const text = (screen.getByRole("button").textContent ?? "").replace(/\s/g, " ");
    expect(text).toBe("3,20 US$ hoy · 18,40 US$ sem");
  });
});
