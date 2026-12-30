// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ ChatService: {} }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, Browser: { OpenURL: vi.fn() } }));

import { AgentsItem } from "./AgentsItem";
import type { FooterActions } from "../StatusBar";

afterEach(cleanup);

const actions = () => ({ openSettings: vi.fn() }) as unknown as FooterActions & { openSettings: ReturnType<typeof vi.fn> };

describe("AgentsItem", () => {
  const agents = { found: ["claude", "codex"], missing: ["agy", "opencode", "gemini", "muse", "pi"] };

  it("draws a logo or, where there is none, the name per found CLI, and counts the missing in words", () => {
    render(<AgentsItem agents={agents} actions={actions()} />);
    expect(screen.getAllByRole("img").map((i) => i.getAttribute("aria-label"))).toEqual(["Claude"]);
    expect(screen.getByText("Codex")).toBeTruthy();
    expect(screen.queryByText("Cx")).toBeNull();
    // The separator keeps the count from reading as "Codex 5".
    expect(screen.getByRole("button").textContent).toContain("Codex· 5 agents not found");
    const tip = screen.getByRole("button").getAttribute("title") ?? "";
    expect(tip.split("\n")).toEqual(["Agy not found", "OpenCode not found", "Gemini not found", "Muse not found", "Pi not found"]);
  });

  it("opens Settings › Agents when activated", () => {
    const a = actions();
    render(<AgentsItem agents={agents} actions={a} />);
    fireEvent.click(screen.getByRole("button"));
    expect(a.openSettings).toHaveBeenCalledWith("agents");
  });

  it("draws nothing before it knows", () => {
    const { container } = render(<AgentsItem agents={null} actions={actions()} />);
    expect(container.firstChild).toBeNull();
  });
});
