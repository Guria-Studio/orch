// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ chat: { Send: vi.fn(), SendBlocks: vi.fn(), Answer: vi.fn() } }));
vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ ChatService: h.chat }));

import { setLanguage } from "../../i18n";
import { EstimateCard } from "./EstimateCard";
import { ShowActionsContext, type ShowActions } from "./actions";

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  setLanguage("en");
});

const estimate = {
  tasks: ["F2.T1", "F2.T2", "F2.T3"],
  cost_usd: 3.5,
  cost_by_backend: { claude: 2.25, codex: 1.25 },
  wall_s: 5400,
  critical_path_s: 3600,
  slots: 2,
  past_attempts: 12,
  attempts_per_task: 1.5,
  confidence: "medium",
  backlog: ["F3.T1"],
};
const shown = (data: object) => ({ id: "s1", component: "estimate", v: 1, at: "2026-12-17T10:00:00Z", source: "orch" as const, data });
const actions = (over: Partial<ShowActions> = {}): ShowActions => ({ conversationId: "c1", project: "/p/demo", root: "/r/demo", blocked: "", openTask: vi.fn(), runRequest: vi.fn(), draft: vi.fn(), ...over });
const draw = (data: object = { estimate, running: false }, a = actions()) => {
  render(
    <ShowActionsContext.Provider value={a}>
      <EstimateCard shown={shown(data)} />
    </ShowActionsContext.Provider>,
  );
  return a;
};

describe("EstimateCard", () => {
  it("renders the cost, the wall time and every provider's cost", () => {
    draw();
    expect(screen.getByText("$3.50")).toBeTruthy();
    expect(screen.getByText("1h 30m")).toBeTruthy();
    expect(screen.getByText("3 tasks")).toBeTruthy();
    const providers = screen.getByRole("list", { name: "Cost by provider" });
    expect(providers.textContent).toContain("claude");
    expect(providers.textContent).toContain("$2.25");
    expect(providers.textContent).toContain("codex");
    expect(providers.textContent).toContain("$1.25");
    expect(screen.getByText(/F3\.T1/)).toBeTruthy();
  });

  it("says the confidence as a word, with the past attempts", () => {
    draw();
    expect(screen.getByText(/Confidence: medium/)).toBeTruthy();
    expect(screen.getByText(/from 12 past attempts/)).toBeTruthy();
  });

  it("with no history says confidence none", () => {
    draw({ estimate: { ...estimate, past_attempts: 0, confidence: "none" }, running: false });
    expect(screen.getByText(/Confidence: none/)).toBeTruthy();
  });

  it("Run asks for a run of the conversation's root", () => {
    const a = draw();
    fireEvent.click(screen.getByRole("button", { name: "Run" }));
    expect(a.runRequest).toHaveBeenCalledWith("/r/demo");
  });

  it("with a run going, Run is disabled and says why", () => {
    const a = draw({ estimate, running: true });
    const run = screen.getByRole("button", { name: "Run" }) as HTMLButtonElement;
    expect(run.disabled).toBe(true);
    expect(screen.getByText("A run is already going")).toBeTruthy();
    fireEvent.click(run);
    expect(a.runRequest).not.toHaveBeenCalled();
  });

  it("with the server offline, Run is disabled with the offline reason", () => {
    const a = draw(undefined, actions({ blocked: "devbox is offline" }));
    const run = screen.getByRole("button", { name: "Run" }) as HTMLButtonElement;
    expect(run.disabled).toBe(true);
    expect(screen.getByText("devbox is offline")).toBeTruthy();
    fireEvent.click(run);
    expect(a.runRequest).not.toHaveBeenCalled();
  });

  it("Adjust puts a draft in the window's language and sends nothing", () => {
    setLanguage("es");
    const a = draw();
    fireEvent.click(screen.getByRole("button", { name: "Ajustar" }));
    expect(a.draft).toHaveBeenCalledWith("Ajusta la ejecución: ");
    expect(h.chat.Send).not.toHaveBeenCalled();
    expect(h.chat.SendBlocks).not.toHaveBeenCalled();
  });

  it("with nothing to run, says so and offers no Run", () => {
    draw({ estimate: { ...estimate, tasks: [], cost_usd: 0, cost_by_backend: {} }, running: false });
    expect(screen.getByText("Nothing is ready to run")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Run" }) as HTMLButtonElement).disabled).toBe(true);
  });
});
