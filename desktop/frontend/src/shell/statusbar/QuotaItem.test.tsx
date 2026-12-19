// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Card } from "../Usage";
import type { FooterActions } from "../StatusBar";

vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Projects: {}, Browser: {}, Tunnels: {} }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

import { QuotaItem } from "./QuotaItem";

afterEach(cleanup);

const NOW = Date.UTC(2026, 11, 19, 12, 0, 0);
const card = (id: string, five: number): Card => ({ id, name: id[0].toUpperCase() + id.slice(1), via: "", windows: [{ window: "five_hour", utilization: five, resets_at: 0 }], asOf: "", note: "", live: "", paused: null });
const actions = () => ({ revealUsage: vi.fn() }) as unknown as FooterActions & { revealUsage: ReturnType<typeof vi.fn> };
const three = [card("codex", 0.2), card("claude", 0.5), card("agy", 0.3)];

describe("QuotaItem", () => {
  it("renders one button per card with its accessible name", () => {
    render(<QuotaItem cards={three} now={NOW} compact={false} actions={actions()} />);
    expect(screen.getAllByRole("button")).toHaveLength(3);
    expect(screen.getByRole("button", { name: /Claude quota: 50% 5h/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: /Codex quota: 20% 5h/ })).toBeTruthy();
  });

  it("compact keeps the fullest and counts the rest", () => {
    render(<QuotaItem cards={three} now={NOW} compact actions={actions()} />);
    expect(screen.getAllByRole("button")).toHaveLength(1);
    expect(screen.getByText("Claude 50% 5h")).toBeTruthy();
    expect(screen.getByText("+2")).toBeTruthy();
  });

  it("reveals that CLI; a native button turns Enter into this click", () => {
    const a = actions();
    render(<QuotaItem cards={three} now={NOW} compact={false} actions={a} />);
    const button = screen.getByText("Agy 30% 5h");
    expect(button.tagName).toBe("BUTTON");
    fireEvent.click(button);
    expect(a.revealUsage).toHaveBeenCalledWith("agy");
  });

  it("names a red segment 'at limit'", () => {
    render(<QuotaItem cards={[card("codex", 0.95)]} now={NOW} compact={false} actions={actions()} />);
    const b = screen.getByRole("button", { name: /at limit/ });
    expect(b.className).toContain("text-red-400");
  });

  it("renders nothing without a segment", () => {
    const { container } = render(<QuotaItem cards={[]} now={NOW} compact={false} actions={actions()} />);
    expect(container.innerHTML).toBe("");
  });
});
