// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ answer: vi.fn(), toastError: vi.fn() }));
vi.mock("../../../bindings/github.com/Guria-Studio/orch/desktop", () => ({ ChatService: { Answer: h.answer } }));
vi.mock("../../toasts", () => ({ toastError: h.toastError }));

const { OptionsCard } = await import("./OptionsCard");
const { ShowActionsContext } = await import("./actions");

beforeEach(() => {
  h.answer.mockReset().mockResolvedValue(undefined);
  h.toastError.mockReset();
});
afterEach(cleanup);

const choices = [
  { id: "1", label: "A" },
  { id: "2", label: "B" },
  { id: "3", label: "<img src=x onerror=alert(1)>" },
  { id: "4", label: "[x](javascript:alert(1))" },
];
const shown = { id: "s7", component: "options", v: 1, at: "2026-12-17T10:00:00Z", source: "agent" as const, wait: true, data: { question: "Which <b>one</b>?", choices } };
const none = () => {};
const draw = (done?: { outcome: string; choice?: string }) =>
  render(
    <ShowActionsContext.Provider value={{ conversationId: "c1", project: "", root: "", blocked: "", openTask: none, runRequest: none, draft: none }}>
      <OptionsCard shown={shown} done={done} />
    </ShowActionsContext.Provider>,
  );

describe("OptionsCard", () => {
  it("answers with the show id and the choice's id", async () => {
    draw();
    expect(screen.getByText("Which <b>one</b>?")).toBeTruthy();
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "B" })));
    expect(h.answer).toHaveBeenCalledWith("c1", "s7", "2");
  });

  it("answers dismiss with None of these", async () => {
    draw();
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "None of these" })));
    expect(h.answer).toHaveBeenCalledWith("c1", "s7", "dismiss");
  });

  it("renders agent labels as text", () => {
    draw();
    expect(screen.getByRole("button", { name: "<img src=x onerror=alert(1)>" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "[x](javascript:alert(1))" })).toBeTruthy();
    expect(document.querySelector("img")).toBeNull();
    expect(document.querySelector("a")).toBeNull();
    expect(document.querySelector("b")).toBeNull();
  });

  it("once chosen, disables every button and marks the choice in words", () => {
    draw({ outcome: "chosen", choice: "2" });
    for (const b of screen.getAllByRole("button")) expect((b as HTMLButtonElement).disabled).toBe(true);
    const b = screen.getByRole("button", { name: /B/ });
    expect(b.getAttribute("aria-pressed")).toBe("true");
    expect(b.textContent).toContain("Chosen");
    expect(screen.getByRole("status").textContent).toContain("You chose B");
  });

  it.each([
    ["dismissed", "Dismissed: the agent will ask in words"],
    ["cancelled", "Cancelled: the agent stopped waiting"],
    ["timed_out", "Timed out: nobody answered in 10 minutes"],
  ])("shows the %s outcome", (outcome, words) => {
    draw({ outcome });
    expect(screen.getByRole("status").textContent).toContain(words);
    for (const b of screen.getAllByRole("button")) expect((b as HTMLButtonElement).disabled).toBe(true);
  });

  it("raises a toast when Answer fails and leaves the buttons enabled", async () => {
    h.answer.mockRejectedValue(new Error("no pending request"));
    draw();
    await act(async () => void fireEvent.click(screen.getByRole("button", { name: "A" })));
    expect(h.toastError).toHaveBeenCalled();
    for (const b of screen.getAllByRole("button")) expect((b as HTMLButtonElement).disabled).toBe(false);
  });
});
