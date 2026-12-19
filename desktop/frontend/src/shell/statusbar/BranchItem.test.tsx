// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { FooterActions } from "../StatusBar";
import { BranchItem } from "./BranchItem";

afterEach(cleanup);

const actions = () => ({ showSourceControl: vi.fn() }) as unknown as FooterActions & { showSourceControl: ReturnType<typeof vi.fn> };
const wt = { branch: "feat/x", repo: true, worktree: true };

describe("BranchItem", () => {
  it("shows the branch and 'worktree' in its text and accessible name", () => {
    render(<BranchItem branch={wt} root="/p" actions={actions()} />);
    const button = screen.getByRole("button", { name: /feat\/x.*worktree/ });
    expect(button.textContent).toBe("feat/x · worktree");
  });

  it("shows 'checkout' for the main checkout", () => {
    render(<BranchItem branch={{ branch: "main", repo: true, worktree: false }} root="/p" actions={actions()} />);
    expect(screen.getByRole("button").textContent).toBe("main · checkout");
  });

  it("shows Source Control for its root when activated", () => {
    const a = actions();
    render(<BranchItem branch={wt} root="/p" actions={a} />);
    fireEvent.click(screen.getByRole("button"));
    expect(a.showSourceControl).toHaveBeenCalledWith("/p");
  });

  it("cuts a 60-character branch with an ellipsis and keeps it whole in the title", () => {
    const long = "feature/" + "x".repeat(52);
    render(<BranchItem branch={{ branch: long, repo: true, worktree: false }} root="/p" actions={actions()} />);
    const button = screen.getByRole("button");
    expect(button.textContent).toContain("…");
    expect(button.textContent).not.toContain(long);
    expect(button.getAttribute("title")).toContain(long);
    expect(button.getAttribute("aria-label")).toContain(long);
  });

  it("renders nothing without an answer or outside a repository", () => {
    const a = render(<BranchItem branch={null} root="/p" actions={actions()} />);
    expect(a.container.firstChild).toBeNull();
    const b = render(<BranchItem branch={{ branch: "", repo: false, worktree: false }} root="/p" actions={actions()} />);
    expect(b.container.firstChild).toBeNull();
  });
});
