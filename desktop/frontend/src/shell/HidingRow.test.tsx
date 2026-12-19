// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { HidingRow } from "./HidingRow";

afterEach(cleanup);

describe("HidingRow", () => {
  it("reads 'Hiding 6 worktrees' with named › and × buttons that call back", () => {
    const onExpand = vi.fn();
    const onDismiss = vi.fn();
    render(<HidingRow projectRoot="/p" count={6} onExpand={onExpand} onDismiss={onDismiss} />);
    expect(screen.getByText("Hiding 6 worktrees")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Show 6 hidden worktrees" }));
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(onExpand).toHaveBeenCalledTimes(1);
    expect(onDismiss).toHaveBeenCalledTimes(1);
  });

  it("uses the singular for one worktree", () => {
    render(<HidingRow projectRoot="/p" count={1} onExpand={() => {}} onDismiss={() => {}} />);
    expect(screen.getByText("Hiding 1 worktree")).toBeTruthy();
  });
});
